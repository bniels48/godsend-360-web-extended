/*
 * LaunchMode: a DashLaunch plugin that adds "Launch Mode" to the Settings tab
 * of the Xbox Guide. It lists the launch.ini profiles in Hdd:\launch_ini (the
 * ones GODsend's launch.ini manager edits), applies the chosen one exactly as
 * GODsend does, and offers to restart the console.
 *
 * The Settings tab already contains a button retail consoles keep hidden,
 * btnXamShutdown. This plugin shows it one row below the last button, with its
 * own caption and action. Where another plugin already uses that button
 * (Proto's own menu) or there is none (Blades), it makes a new button instead.
 * Nothing the user can see is replaced.
 * Function ordinals and layouts were checked on dashboard 17559.
 */
#include <stdarg.h>
#include <stdint.h>
#include <string.h>
#include "ini.h"
#include "passcode.h"

typedef uint32_t u32;
typedef uint16_t u16;
typedef uint8_t u8;
typedef unsigned short wch;
typedef int32_t hr_t;
typedef u32 xobj; /* an XUI object handle */

#define ROOT "\\Device\\Harddisk0\\Partition1\\"
#define SPARE_ID L"btnXamShutdown"
#define MADE_ID L"btnLaunchMode"
#define NEIGHBOUR_ID L"btnShutdown"
#define BLADES_NEIGHBOUR_ID L"btnTurnOff"
#define LABEL_ID L"text_Label"
#define CAPTION L"Launch Mode"

extern u32 lm_call(void *fn, const u32 *args, int count);
extern u32 lm_call_size(void *fn, u32 obj, const float *size); /* fn(obj, width, height) */
extern int XexGetModuleHandle(const char *name, u32 *handle);
extern int XexGetProcedureAddress(u32 handle, u32 ordinal, void **address);
extern void lm_thread_entry(void);
extern void lm_hook_scene(void), lm_hook_message(void), lm_hook_text(void), lm_hook_input(void), lm_hook_frame(void),
	lm_hook_nav(void);
extern u32 lm_trampolines[6][32];

/* ---- console functions ----------------------------------------------------- */

enum
{
	/* xboxkrnl.exe */
	K_ExCreateThread, K_ExTerminateThread, K_HalReturnToFirmware, K_KeDelay, K_NtClose, K_NtCreateFile,
	K_NtFlush, K_NtQueryDir, K_NtRead, K_NtWrite, K_Alloc, K_Free, K_COUNT,
	/* xam.xex */
	X_FirstChild = K_COUNT, X_GetId, X_Next, X_Parent, X_Input, X_Scene, X_Message, X_SetText, X_Frame,
	X_IsValid, X_SetPos, X_GetPos, X_MsgBox, X_Nav, X_Outer,
	X_Create, X_Destroy, X_AddChild, X_SetBounds, X_PropId, X_SetProp, X_ValInit, X_ValFree, X_ValString,
	X_GetVisual, X_AttachVisual, X_GetProp, X_HasFocus, X_SetFocus, F_COUNT
};
static const u16 g_ordinals[F_COUNT] = {
	0x00D, 0x019, 0x028, 0x05A, 0x0CF, 0x0D2, 0x0DB, 0x0E4, 0x0F0, 0x0FF, 0x00B, 0x00F,
	0x32B, 0x32E, 0x330, 0x331, 0x349, 0x357, 0x35F, 0x363, 0x365, 0x368, 0x3B1, 0x3DF, 0x2CA, 0x396, 0x33F,
	0x325, 0x326, 0x328, 0x336, 0x348, 0x37C, 0x379, 0x37A, 0x37B, 0x395, 0x38A, 0x347, 0x3E2, 0x337,
};
static void *g_fn[F_COUNT];

#define ARGC_(a, b, c, d, e, f, g, h, i, n, ...) n
#define ARGC(...) ARGC_(__VA_ARGS__, 9, 8, 7, 6, 5, 4, 3, 2, 1)
#define CALLP(fn, ...) lm_call(fn, (const u32[10]){__VA_ARGS__}, ARGC(__VA_ARGS__))
#define CALL(id, ...) CALLP(g_fn[id], __VA_ARGS__)
#define P(p) ((u32)(uintptr_t)(p))

static int resolve(const char *module, int from, int to)
{
	u32 h = 0;
	if (XexGetModuleHandle(module, &h) < 0 || !h)
		return 0;
	for (int i = from; i < to; i++)
		if (XexGetProcedureAddress(h, g_ordinals[i], &g_fn[i]) < 0 || !g_fn[i])
			return 0;
	return 1;
}

static void sleep_ms(u32 ms)
{
	int64_t t = -(int64_t)ms * 10000;
	CALL(K_KeDelay, 0, 0, P(&t));
}

/* ---- small text helpers ---------------------------------------------------- */

static size_t wlen(const wch *s)
{
	size_t n = 0;
	while (s[n])
		n++;
	return n;
}

static int wsame(const wch *a, const wch *b)
{
	while (*a && *a == *b)
		a++, b++;
	return *a == *b;
}

/* Appends UTF-16 or ASCII text, always terminated. */
static void wadd(wch *d, size_t cap, const wch *s)
{
	size_t n = wlen(d);
	while (*s && n + 1 < cap)
		d[n++] = *s++;
	d[n] = 0;
}

static void wadda(wch *d, size_t cap, const char *s)
{
	size_t n = wlen(d);
	while (*s && n + 1 < cap)
		d[n++] = (u8)*s++;
	d[n] = 0;
}

static void waddn(wch *d, size_t cap, u32 v)
{
	char b[12];
	int i = 11;
	b[i] = 0;
	do
		b[--i] = (char)('0' + v % 10);
	while (v /= 10);
	wadda(d, cap, b + i);
}

static int same(const char *a, const char *b)
{
	while (*a && *a == *b)
		a++, b++;
	return *a == *b;
}

/* "Kids_Mode.ini" as people read it: "Kids Mode". */
static void add_mode_name(wch *d, size_t cap, const char *file)
{
	char t[72];
	size_t n = strlen(file);
	if (n > 4 && file[n - 4] == '.')
		n -= 4;
	if (n > 70)
		n = 70;
	for (size_t i = 0; i < n; i++)
		t[i] = file[i] == '_' ? ' ' : file[i];
	t[n] = 0;
	wadda(d, cap, t);
}

/* ---- log: Hdd:\LaunchMode.log, rewritten by the worker only --------------- */

static char g_log[2048];
static volatile u32 g_log_len, g_log_saved;

static void logs(const char *what, u32 v)
{
	char line[96];
	size_t n = strlen(what);
	if (n > 80)
		n = 80;
	memcpy(line, what, n);
	line[n++] = ' ';
	for (int i = 28; i >= 0; i -= 4)
		line[n++] = "0123456789ABCDEF"[(v >> i) & 15];
	line[n++] = '\r';
	line[n++] = '\n';
	const u32 at = g_log_len;
	if (at + n > sizeof g_log)
		return;
	memcpy(g_log + at, line, n);
	g_log_len = at + (u32)n;
}

/* ---- files, by device path so no drive letter is needed -------------------- */

typedef struct { u16 len, max; char *buf; } kstr;
typedef struct { u32 root; kstr *name; u32 attributes; } kattr;

enum { OPEN_READ, OPEN_DIR, OPEN_WRITE };

static u32 g_open_status;

static u32 file_open(const char *path, int how)
{
	char full[160];
	const size_t r = strlen(ROOT), n = strlen(path);
	if (r + n >= sizeof full)
		return 0;
	memcpy(full, ROOT, r);
	memcpy(full + r, path, n + 1);
	kstr name = {(u16)(r + n), (u16)(r + n + 1), full};
	kattr oa = {0, &name, 0x40}; /* case-insensitive */
	u32 iosb[2] = {0, 0}, h = 0;
	const u32 access = how == OPEN_WRITE ? 0x40100080 : how == OPEN_DIR ? 0x00100001 : 0x80100080;
	/* share read; overwrite-or-create for writing; synchronous I/O */
	const int st = (int)CALL(K_NtCreateFile, P(&h), access, P(&oa), P(iosb), 0, 0x80, how == OPEN_WRITE ? 0 : 3,
		how == OPEN_WRITE ? 5 : 1, how == OPEN_DIR ? 0x21 : 0x60);
	g_open_status = (u32)st;
	return st < 0 ? 0 : h;
}

static void file_close(u32 h) { CALL(K_NtClose, h); }

/* Reads a whole file. Returns 1, 0 if it is missing, -1 on error or if too big. */
static int file_read(const char *path, char *buf, size_t cap, size_t *len)
{
	const u32 h = file_open(path, OPEN_READ);
	size_t got = 0;
	int ok = 1;
	*len = 0;
	if (!h)
		return 0;
	for (;;)
	{
		u32 iosb[2] = {0, 0};
		int64_t at = (int64_t)got;
		if (got == cap)
		{
			ok = -1;
			break;
		}
		const u32 st = CALL(K_NtRead, h, 0, 0, 0, P(iosb), P(buf + got), (u32)(cap - got), P(&at));
		if (st == 0xC0000011) /* end of file */
			break;
		if ((int)st < 0)
		{
			ok = -1;
			break;
		}
		if (!iosb[1])
			break;
		got += iosb[1];
	}
	file_close(h);
	*len = got;
	return ok;
}

static int file_write(const char *path, const char *buf, size_t len)
{
	const u32 h = file_open(path, OPEN_WRITE);
	u32 iosb[2] = {0, 0};
	int64_t at = 0;
	if (!h)
		return 0;
	int st = (int)CALL(K_NtWrite, h, 0, 0, 0, P(iosb), P(buf), (u32)len, P(&at));
	const int ok = st >= 0 && iosb[1] == len;
	st = (int)CALL(K_NtFlush, h, P(iosb));
	file_close(h);
	return ok && st >= 0;
}

/* ---- modes ------------------------------------------------------------------- */

#define GUARD "LaunchMode.guard"
#define FILE_MAX 0x6000 /* a stock launch.ini is 13 KB */
#define MODES_MAX 32
static char g_modes[MODES_MAX][68];
static int g_mode_count;
/* Three file buffers, taken from the system pool only while the menu is open:
 * plugins share a small amount of memory with the dashboard. */
static char *g_old, *g_new, *g_check;

static int name_after(const char *a, const char *b)
{
	for (;; a++, b++)
	{
		const int x = *a >= 'A' && *a <= 'Z' ? *a + 32 : *a, y = *b >= 'A' && *b <= 'Z' ? *b + 32 : *b;
		if (x != y || !x)
			return x > y;
	}
}

static void list_modes(void)
{
	static u32 info[128];
	g_mode_count = 0;
	const u32 h = file_open("launch_ini", OPEN_DIR);
	if (!h)
		return;
	for (int first = 1; g_mode_count < MODES_MAX; first = 0)
	{
		u32 iosb[2] = {0, 0};
		if ((int)CALL(K_NtQueryDir, h, 0, 0, 0, P(iosb), P(info), sizeof info, 0, (u32)first) < 0)
			break;
		const u32 n = info[15]; /* FileNameLength; the name follows at 0x40 */
		if (info[14] & 0x10 || !n || n >= sizeof g_modes[0])
			continue;
		char name[68];
		memcpy(name, &info[16], n);
		name[n] = 0;
		if (!ini_valid_name(name))
			continue;
		int i = g_mode_count++;
		for (; i > 0 && name_after(g_modes[i - 1], name); i--)
			memcpy(g_modes[i], g_modes[i - 1], sizeof name);
		memcpy(g_modes[i], name, n + 1);
	}
	file_close(h);
}

static int write_checked(const char *path, const char *data, size_t n)
{
	size_t back = 0;
	return file_write(path, data, n) && file_read(path, g_check, FILE_MAX, &back) == 1 && back == n &&
		!memcmp(g_check, data, n);
}

/* Returns NULL when applied (notes may then hold a warning), else the reason. */
static const wch *apply_mode(const char *file, wch *notes, size_t cap)
{
	char path[96] = "launch_ini\\", theme[64];
	size_t raw = 0, n, old = 0;
	strcpy(path + 11, file);
	/* g_old holds the profile first, then the current launch.ini. */
	if (file_read(path, g_old, FILE_MAX, &raw) != 1)
		return L"That mode could not be read.";
	n = ini_normalize(g_old, raw, file, g_new, FILE_MAX);
	if (!n)
		return L"That mode is not a usable launch.ini.";
	ini_theme(g_new, n, theme, sizeof theme);
	if (ini_keep_plugin(g_new, &n, FILE_MAX) < 0)
		wadd(notes, cap, L"\n\nAll five plugin slots are in use, so this menu will be missing in that mode.");
	const int had = file_read("launch.ini", g_old, FILE_MAX, &old);
	if (had < 0)
		return L"The current launch.ini could not be read.";
	if (had && !write_checked("launch.ini.bak", g_old, old))
		return L"The current launch.ini could not be backed up. Nothing was changed.";
	if (!write_checked("launch.ini", g_new, n))
	{
		if (had && write_checked("launch.ini", g_old, old))
			return L"The new launch.ini could not be written. The old one was put back.";
		return L"launch.ini could not be written. Restore launch.ini.bak before restarting.";
	}
	if (theme[0])
	{
		char dir[80] = "Themes\\";
		strcpy(dir + 7, theme);
		const u32 h = file_open(dir, OPEN_DIR);
		int st = -1;
		if (h)
		{
			file_close(h);
			if (file_read("ReLive.ini", g_new, FILE_MAX, &n) == 1)
			{
				st = ini_set_theme(g_new, &n, FILE_MAX, theme);
				if (st == 1 && !write_checked("ReLive.ini", g_new, n))
					st = -1;
			}
		}
		if (st < 0)
			wadd(notes, cap, L"\n\nThe ReLive theme could not be changed.");
	}
	return NULL;
}

/* ---- message boxes -------------------------------------------------------------- */

static volatile u32 g_ready, g_request, g_back, g_two_deep;
/* g_request is the pad + 1, plus one of these. */
enum { TASK_MENU = 0, TASK_LOAD = 0x100, TASK_APPLY = 0x200, TASK_RESTART = 0x300 };
/* What the worker has ready for the Guide's page to show. */
enum { PAGE_NONE, PAGE_MODES, PAGE_RESTART, PAGE_CODE };
static volatile u32 g_page, g_pick, g_deep; /* g_deep: the page is not the Guide's first */
static u32 g_user; /* the pad that asked */
static u32 g_code; /* the passcode PAGE_CODE wants */
static char g_now[68]; /* the mode in launch.ini */
static u32 g_result[2]; /* the button, or the four 16-bit key codes of a passcode */

/* Shows a box and waits. Returns the button, or -1 if it was closed with B.
 * With no buttons it is the console's passcode screen, and 0 means entered. */
static int ask(u32 user, const wch *title, const wch *text, const wch *const *buttons, u32 count)
{
	static u32 ov[7];
	for (int tries = 0; tries < 100; tries++)
	{
		g_back = 0;
		memset(ov, 0, sizeof ov);
		g_result[0] = g_result[1] = 0;
		/* The pad that asked, then any pad (nobody has to be signed in). */
		u32 st = CALL(X_MsgBox, tries & 1 ? 0xFF : user, P(title), P(text), count, P(buttons), 0,
			count ? 0 : 0x10000, P(g_result), P(ov));
		if (st == 997)
		{
			while (*(volatile u32 *)&ov[0] == 997)
				sleep_ms(30);
			st = *(volatile u32 *)&ov[0];
			sleep_ms(100); /* let it finish closing before the next one */
			if (st)
				return -1;
			if (!count)
				return 0;
			return g_result[0] < count ? (int)g_result[0] : -1;
		}
		if (tries == 99)
			logs("message box refused", st);
		/* The Guide is still closing, or still open a page further up. */
		if (g_two_deep || tries % 10 == 9)
			g_back = 1;
		g_two_deep = 0;
		sleep_ms(100);
	}
	return -1;
}

static int db_page(void *file, u32 at, void *buf, size_t n)
{
	u32 iosb[2] = {0, 0};
	int64_t where = at;
	return (int)CALL(K_NtRead, *(u32 *)file, 0, 0, 0, P(iosb), P(buf), (u32)n, P(&where)) >= 0 && iosb[1] == n;
}

/* Aurora's passcode: 1 found, 0 none set (or no Aurora), -1 unreadable. */
static int read_passcode(u32 *code)
{
	static const char *const paths[2] = {"Aurora_USB\\Data\\Databases\\settings.db", "Aurora\\Data\\Databases\\settings.db"};
	for (int i = 0; i < 2; i++)
	{
		u32 file = file_open(paths[i], OPEN_READ);
		if (file)
		{
			const int found = aurora_passcode(db_page, &file, code);
			file_close(file);
			return found;
		}
		/* No such file or folder is fine; anything else is not. */
		if (g_open_status != 0xC0000034 && g_open_status != 0xC000003A && g_open_status != 0xC000000F)
		{
			logs("Aurora's settings did not open", g_open_status);
			return -1;
		}
	}
	return 0;
}

/* Aurora keeps its settings locked while it runs, so the passcode is also read
 * once at boot, before Aurora starts. It stays in memory only. */
static u32 g_boot_code;
static int g_boot_found;

static int find_passcode(u32 *code)
{
	const int found = read_passcode(code);
	if (found >= 0)
		return found;
	*code = g_boot_code;
	return g_boot_found;
}

/* Leaving Kids Mode takes Aurora's passcode, if Aurora has one set. Returns 0
 * to stop. */
static int unlock(u32 user)
{
	const wch *ok = L"OK";
	u32 code = 0;
	const int found = find_passcode(&code);
	if (!found)
		return 1;
	if (found < 0)
	{
		ask(user, CAPTION, L"Aurora's passcode could not be read, so Kids Mode stays locked.\n\nUse GODsend's launch.ini manager instead.", &ok, 1);
		return 0;
	}
	if (ask(user, CAPTION, L"Kids Mode is locked. Enter your Aurora passcode.", NULL, 0) < 0)
		return 0;
	if (passcode_matches(code, (const u16 *)g_result))
		return 1;
	ask(user, CAPTION, L"That passcode is not right.", &ok, 1);
	return 0;
}

static void restart(void)
{
	file_write(GUARD, "0", 1); /* this start went fine */
	sleep_ms(500);
	CALL(K_HalReturnToFirmware, 1); /* a full hardware restart */
}

/* Says how applying a mode went, and offers to restart. */
static void finish(u32 user, int pick, const wch *error, const wch *notes)
{
	static wch text[640];
	const wch *buttons[2] = {L"Yes", L"No"}, *ok = L"OK";
	logs(error ? "apply failed, mode" : "applied mode", (u32)pick);
	if (error)
	{
		ask(user, CAPTION, error, &ok, 1);
		return;
	}
	text[0] = 0;
	add_mode_name(text, 640, g_modes[pick]);
	wadd(text, 640, L" is set.");
	wadd(text, 640, notes);
	wadd(text, 640, L"\n\nIt takes effect after a restart. Restart now?");
	if (ask(user, CAPTION, text, buttons, 2) == 0)
		restart();
}

static void show_menu(u32 user)
{
	static wch text[640], label[3][80];
	const wch *buttons[3];
	char now[68];
	size_t n = 0;

	list_modes();
	logs("menu opened, modes", (u32)g_mode_count);
	if (!g_mode_count)
	{
		buttons[0] = L"OK";
		ask(user, CAPTION, L"There are no launch modes in Hdd:\\launch_ini yet.\n\nAdd some with GODsend's launch.ini manager.", buttons, 1);
		return;
	}
	now[0] = 0;
	if (file_read("launch.ini", g_old, FILE_MAX, &n) == 1)
	{
		ini_applied(g_old, n, now, sizeof now);
		if (ini_is_kids(now) && !unlock(user))
			return;
	}

	/* A box has three buttons at most: up to three modes, or two and More. */
	const int per = g_mode_count <= 3 ? 3 : 2, pages = (g_mode_count + per - 1) / per;
	int page = 0, pick = -1;
	while (pick < 0)
	{
		text[0] = 0;
		wadd(text, 640, L"Current mode: ");
		if (now[0])
			add_mode_name(text, 640, now);
		else
			wadd(text, 640, L"custom");
		wadd(text, 640, L"\n\nPick a mode to switch to.");
		if (pages > 1)
		{
			wadd(text, 640, L"  (");
			waddn(text, 640, (u32)page + 1);
			wadd(text, 640, L" of ");
			waddn(text, 640, (u32)pages);
			wadd(text, 640, L")");
		}
		int count = 0;
		for (int i = page * per; i < g_mode_count && count < per; i++, count++)
		{
			label[count][0] = 0;
			add_mode_name(label[count], 80, g_modes[i]);
			buttons[count] = label[count];
		}
		const int modes = count;
		if (pages > 1)
			buttons[count++] = L"More...";
		const int b = ask(user, CAPTION, text, buttons, (u32)count);
		if (b < 0)
			return;
		if (b < modes)
			pick = page * per + b;
		else
			page = (page + 1) % pages;
	}

	static wch notes[320];
	notes[0] = 0;
	const wch *error = apply_mode(g_modes[pick], notes, 320);
	finish(user, pick, error, notes);
}

static int take_buffers(u32 user)
{
	const wch *ok = L"OK";
	g_old = (char *)(uintptr_t)CALL(K_Alloc, 3 * FILE_MAX, 0x4C4D6F64, 2);
	if (!g_old)
	{
		logs("no memory for the menu", 0);
		ask(user, CAPTION, L"There is not enough free memory to open the menu right now.", &ok, 1);
		return 0;
	}
	g_new = g_old + FILE_MAX;
	g_check = g_new + FILE_MAX;
	return 1;
}

static void run_menu(u32 user)
{
	if (!take_buffers(user))
		return;
	show_menu(user);
	CALL(K_Free, P(g_old));
}

/* Message boxes need the Guide closed: the page now, the rest from ask(). */
static void leave_page(void)
{
	g_back = 1;
	sleep_ms(200);
	g_two_deep = g_deep;
}

/* The Guide shows the modes as a list on the page the entry is on. Only an
 * error or a warning still takes a box. */
static void run_task(u32 want)
{
	const u32 user = (want & 0xFF) - 1, task = want & 0xF00;
	static wch notes[320];
	size_t n = 0;
	if (task == TASK_MENU)
	{
		run_menu(user);
		return;
	}
	if (task == TASK_RESTART)
	{
		restart();
		return;
	}
	if (!take_buffers(user))
		return;
	if (task == TASK_LOAD)
	{
		list_modes();
		g_now[0] = 0;
		if (file_read("launch.ini", g_old, FILE_MAX, &n) == 1)
			ini_applied(g_old, n, g_now, sizeof g_now);
		CALL(K_Free, P(g_old));
		logs("list opened, modes", (u32)g_mode_count);
		const int locked = ini_is_kids(g_now) ? find_passcode(&g_code) : 0;
		if (g_mode_count && locked >= 0)
			g_page = locked ? PAGE_CODE : PAGE_MODES;
		else
		{
			leave_page();
			run_menu(user);
		}
		return;
	}
	const int pick = (int)g_pick;
	notes[0] = 0;
	const wch *error = apply_mode(g_modes[pick], notes, 320);
	CALL(K_Free, P(g_old));
	if (!error && !notes[0])
	{
		logs("applied mode", (u32)pick);
		g_page = PAGE_RESTART;
		return;
	}
	leave_page();
	finish(user, pick, error, notes);
}

/* ---- the Guide (all of this runs on its UI thread) --------------------------- */

typedef struct { u32 size, kind, handled, data_size; void *data; } xmsg;
typedef struct { float x, y, z; } vec3;
enum { XM_SHOWN = 17, XM_SHOW = 18, XM_GET_TEXT = 2015, XM_SET_TEXT = 2016, XM_PRESS = 2021 };

void *lm_real_message;
#ifdef LM_DEBUG
volatile u32 lm_diag[3]; /* idle beats, crumb, last status */
volatile u32 lm_cmd, lm_done, lm_failed, lm_beat, lm_calls[5], lm_out[5];
#define CRUMB(n) (lm_diag[1] = (n))
#define ENTER(i) lm_calls[i]++
#define LEAVE(i) lm_out[i]++
#else
#define ENTER(i) (void)0
#define LEAVE(i) (void)0
#define CRUMB(n) (void)0
#endif
static void *g_real_scene, *g_real_text, *g_real_input, *g_real_frame, *g_real_nav;
static xobj g_columns[4]; /* the button columns that hold our entry */

static int has_id(xobj o, const wch *id)
{
	const wch *s = NULL;
	return o && (hr_t)CALL(X_GetId, o, P(&s)) >= 0 && s && wsame(s, id);
}

static xobj parent_of(xobj o)
{
	xobj p = 0;
	return (hr_t)CALL(X_Parent, o, P(&p)) >= 0 ? p : 0;
}

static xobj first_child(xobj o)
{
	xobj c = 0;
	CALL(X_FirstChild, o, P(&c));
	return c;
}

static xobj next_of(xobj o)
{
	xobj n = 0;
	return (hr_t)CALL(X_Next, o, P(&n)) >= 0 ? n : 0;
}

static xobj find_child(xobj parent, const wch *id)
{
	int guard = 64;
	for (xobj c = first_child(parent); c && guard--; c = next_of(c))
		if (has_id(c, id))
			return c;
	return 0;
}

static xobj find_deep(xobj parent, const wch *id, int depth)
{
	int guard = 64;
	for (xobj c = first_child(parent); c && guard--; c = next_of(c))
	{
		const xobj hit = has_id(c, id) ? c : depth ? find_deep(c, id, depth - 1) : 0;
		if (hit)
			return hit;
	}
	return 0;
}

static u32 send(xobj o, u32 kind, void *data, u32 size)
{
	xmsg m = {sizeof m, kind, 0, size, data};
	return CALLP(lm_real_message, o, P(&m));
}

/* Buttons and headings take their text in a message; XuiTextElementSetText is
 * only for the bare text inside them. */
static void set_text(xobj o, const wch *text)
{
	u32 d[10] = {0, 0, 0, P(text)};
	send(o, XM_SET_TEXT, d, sizeof d);
}

static const wch *get_text(xobj o)
{
	u32 d[10] = {0};
	send(o, XM_GET_TEXT, d, sizeof d);
	return (const wch *)(uintptr_t)d[3];
}

static int shown(xobj o)
{
	u32 v = 0;
	send(o, XM_SHOWN, &v, 4);
	return v != 0;
}

static int in_our_column(xobj o)
{
	const xobj p = parent_of(o);
	for (int i = 0; p && i < 4; i++)
		if (g_columns[i] == p)
			return 1;
	return 0;
}

/* Our button in a column: the one made here, or else the spare one. */
static xobj our_button(xobj column)
{
	const xobj made = find_child(column, MADE_ID);
	return made ? made : find_child(column, SPARE_ID);
}

static int is_our_button(xobj o)
{
	if (has_id(o, MADE_ID))
		return in_our_column(o);
	return has_id(o, SPARE_ID) && in_our_column(o) && !find_child(parent_of(o), MADE_ID);
}

/* Our button, or the caption inside its visual. */
static int is_ours(xobj o)
{
	if (is_our_button(o))
		return 1;
	if (!has_id(o, LABEL_ID))
		return 0;
	for (int i = 0; i < 4 && (o = parent_of(o)); i++)
		if (is_our_button(o))
			return 1;
	return 0;
}

/* The rows are all named btn-something; btnA, btnB, btnX and btnY are the
 * hints at the bottom of the Blades guide. */
static int is_row(xobj o)
{
	const wch *s = NULL;
	return (hr_t)CALL(X_GetId, o, P(&s)) >= 0 && s && s[0] == 'b' && s[1] == 't' && s[2] == 'n' && s[3] && s[4];
}

/* Notes what a Settings tab holds: "id shown y", for the log. */
static void log_column(xobj column)
{
	int guard = 20;
	for (xobj c = first_child(column); c && guard--; c = next_of(c))
	{
		const wch *s = NULL;
		char name[32];
		size_t n = 0;
		vec3 pos = {0, 0, 0};
		CALL(X_GetId, c, P(&s));
		while (s && s[n] && n < 28)
		{
			name[n] = (char)s[n];
			n++;
		}
		name[n] = ' ';
		name[n + 1] = shown(c) ? '+' : '-';
		name[n + 2] = 0;
		CALL(X_GetPos, c, P(&pos));
		logs(name, (u32)(int)pos.y);
	}
}

/* Shows the entry one row below the lowest visible button. The Guide moves
 * its rows after building them, so this is repeated while it is open. */
static void place(xobj column)
{
	const xobj entry = our_button(column);
	xobj lost[4];
	float y[32];
	vec3 low = {0, -1, 0}, pos;
	int n = 0, lost_n = 0, guard = 32;
	if (!entry)
		return;
	/* The Guide puts Turn Off Console where the Kinect row was, over and over.
	 * A theme without that row (ReLive's NXE) gets a random place instead, on
	 * top of another row or off screen, so there it is placed here. */
	const xobj stray = find_child(column, L"btnKinectTuner") ? 0 : find_child(column, NEIGHBOUR_ID);
	for (xobj c = first_child(column); c && guard--; c = next_of(c))
	{
		/* Only rows count: a theme may keep other things in the column. */
		if (c == entry || !is_row(c) || !shown(c) || (hr_t)CALL(X_GetPos, c, P(&pos)) < 0)
			continue;
		if (c == stray || !(pos.y >= 0 && pos.y < 2000))
		{
			if (lost_n < 4)
				lost[lost_n++] = c;
			continue;
		}
		y[n++] = pos.y;
		if (pos.y > low.y)
			low = pos;
	}
	if (n < 2)
		return;
	float pitch = 0;
	for (int i = 0; i < n; i++)
		for (int j = 0; j < n; j++)
		{
			const float gap = y[j] - y[i];
			if (gap > 4 && (pitch == 0 || gap < pitch))
				pitch = gap;
		}
	if (pitch == 0)
		return;
	for (int i = 0; i < lost_n; i++)
	{
		low.y += pitch;
		CALL(X_SetPos, lost[i], P(&low));
	}
	low.y += pitch;
	if (!shown(entry))
	{
		u32 on = 1;
		send(entry, XM_SHOW, &on, 4);
	}
	if ((hr_t)CALL(X_GetPos, entry, P(&pos)) < 0)
		return;
	const float dx = pos.x - low.x, dy = pos.y - low.y;
	if (dx > -0.5f && dx < 0.5f && dy > -0.5f && dy < 0.5f)
		return;
	CALL(X_SetPos, entry, P(&low));
	logs("entry placed at y", (u32)(int)low.y);
}

/* The visible row at the top or bottom of the column, not counting ours. */
static xobj end_row(xobj column, int bottom)
{
	const xobj ours = our_button(column);
	xobj best = 0;
	float y = 0;
	vec3 pos;
	int guard = 32;
	for (xobj c = first_child(column); c && guard--; c = next_of(c))
	{
		if (c == ours || !is_row(c) || !shown(c) || (hr_t)CALL(X_GetPos, c, P(&pos)) < 0)
			continue;
		if (!best || (bottom ? pos.y > y : pos.y < y))
			best = c, y = pos.y;
	}
	return best;
}

static xobj g_list; /* the page showing a list of modes, or 0 */
static int slot_of(xobj o);
static xobj list_nav(int i, u32 down);

/* Where the D-pad goes from a control: 0 is up, 1 is down. Not every theme
 * links the hidden button to its neighbours. */
u32 lm_on_nav(xobj o, u32 way, u32 skip_disabled, u32 skip_hidden)
{
	if (g_ready && way <= 1 && in_our_column(o))
	{
		const xobj column = parent_of(o), last = end_row(column, 1);
		if (g_list == column)
		{
			const xobj to = list_nav(slot_of(o), way);
			return to ? to : o;
		}
		/* A control has a handle for each class it derives from; the ones
		 * found through its parent are the outer ones. */
		const xobj self = CALL(X_Outer, o);
		if (is_our_button(o))
		{
			const xobj to = way ? end_row(column, 0) : last;
			if (to)
				return to;
		}
		else if (way && self == last)
		{
			const xobj entry = our_button(column);
			if (entry && shown(entry))
				return entry;
		}
	}
	return CALLP(g_real_nav, o, way, skip_disabled, skip_hidden);
}

/* Reads a number property of an element. */
static int get_float(xobj o, const wch *name, float *out)
{
	union { u32 w[12]; float f[12]; } v;
	u32 prop = 0;
	memset(&v, 0, sizeof v);
	CALL(X_ValInit, P(&v));
	if ((hr_t)CALL(X_PropId, o, P(name), P(&prop)) < 0 || (hr_t)CALL(X_GetProp, o, prop, 0, P(&v)) < 0 || v.w[0] != 4)
		return 0;
	*out = v.f[1];
	return 1;
}

static void set_string(xobj o, const wch *name, const wch *text)
{
	u32 prop = 0, value[12];
	memset(value, 0, sizeof value);
	CALL(X_ValInit, P(value));
	if ((hr_t)CALL(X_ValString, P(value), P(text)) >= 0 && (hr_t)CALL(X_PropId, o, P(name), P(&prop)) >= 0)
		CALL(X_SetProp, o, prop, 0, P(value));
	CALL(X_ValFree, P(value));
}

/* Makes a button that looks like the row `like`. A visual's Id is the name of
 * the style it came from. */
static xobj make_button(xobj column, xobj like, const wch *id)
{
	float size[2];
	xobj b = 0, visual = 0;
	const wch *style = NULL;
	if (!get_float(like, L"Width", &size[0]) || !get_float(like, L"Height", &size[1]))
		return 0;
	CALL(X_Create, P(L"XuiButton"), P(&b));
	if (!b)
		return 0;
	set_string(b, L"Id", id);
	if ((hr_t)CALL(X_GetVisual, like, P(&visual)) >= 0 && visual && (hr_t)CALL(X_GetId, visual, P(&style)) >= 0 &&
		style && style[0])
		set_string(b, L"Visual", style);
	lm_call_size(g_fn[X_SetBounds], b, size);
	if (!has_id(b, id) || (hr_t)CALL(X_AddChild, column, b) < 0)
	{
		CALL(X_Destroy, b);
		logs("could not add a button", column);
		return 0;
	}
	visual = 0;
	if ((hr_t)CALL(X_GetVisual, b, P(&visual)) < 0 || !visual)
		CALL(X_AttachVisual, b);
	logs("made a button", b);
	return b;
}

/* A column with more rows than fit follows the selected row. The Guide never
 * needs this itself; Proto's extra row and ours do when signed in. */
#define TAB_HEIGHT 200.0f /* of the Settings tab, in every guide that has one */
static float g_scroll[4], g_top[4];

static void scroll(int i)
{
	const xobj column = g_columns[i], last = end_row(column, 1), ours = our_button(column);
	const float height = TAB_HEIGHT;
	float row = 0, to = g_scroll[i];
	vec3 pos, at;
	int guard = 32;
	if (!last || !ours || find_child(column, BLADES_NEIGHBOUR_ID) || (hr_t)CALL(X_GetPos, ours, P(&pos)) < 0 ||
		(hr_t)CALL(X_GetPos, last, P(&at)) < 0)
		return;
	row = pos.y - at.y;
	if (!(row > 4 && row < 100) || (to == 0 && pos.y + row <= height))
		return;
	for (xobj c = first_child(column); c && guard--; c = next_of(c))
	{
		if (!is_row(c) || !shown(c) || !CALL(X_HasFocus, c) || (hr_t)CALL(X_GetPos, c, P(&pos)) < 0)
			continue;
		if (pos.y + row > to + height)
			to = pos.y + row - height;
		if (pos.y < to)
			to = pos.y;
		break;
	}
	if ((hr_t)CALL(X_GetPos, column, P(&at)) < 0)
		return;
	if (g_scroll[i] == 0)
		g_top[i] = at.y;
	const float want = g_top[i] - to, off = at.y - want;
	g_scroll[i] = to;
	if (off > 0.1f || off < -0.1f)
	{
		at.y = want;
		CALL(X_SetPos, column, P(&at));
	}
}

/* ---- the list of modes, on the page the entry is on ---- */

#define SLOTS 10 /* at most; the Settings tab has room for fewer */
static xobj g_hidden[16];
static int g_hidden_n, g_first, g_rows, g_fit, g_shows, g_settle, g_eat_b, g_away, g_keys;
static u16 g_typed[4];
static xobj g_from; /* the column whose entry was pressed */
static wch g_heading[64], g_row_text[SLOTS][96];

/* Which row of the list an object is, or -1. */
static int slot_of(xobj o)
{
	const wch *s = NULL;
	static const wch name[] = L"btnMode";
	if (!g_list || (hr_t)CALL(X_GetId, o, P(&s)) < 0 || !s)
		return -1;
	for (int i = 0; i < 7; i++)
		if (s[i] != name[i])
			return -1;
	return s[7] >= '0' && s[7] < '0' + SLOTS && !s[8] ? s[7] - '0' : -1;
}

static xobj slot(int i)
{
	wch id[9] = L"btnMode0";
	id[7] = (wch)('0' + i);
	return find_child(g_list, id);
}

static void show(xobj o, u32 on)
{
	send(o, XM_SHOW, &on, 4);
}

static void set_heading(const wch *text)
{
	const xobj head = find_child(g_list, L"labelHeading");
	if (head && g_heading[0])
		set_text(head, text);
}

static void fill_rows(void)
{
	wch (*const text)[96] = g_row_text;
	for (int i = 0; i < SLOTS; i++)
	{
		const xobj o = slot(i);
		const int on = i < g_fit && g_first + i < g_rows;
		if (!o)
			continue;
		text[i][0] = 0;
		if (on && g_shows == PAGE_RESTART && g_heading[0])
			wadd(text[i], 96, i ? L"No" : L"Yes");
		else if (on && g_shows == PAGE_RESTART)
			wadd(text[i], 96, i ? L"No, later" : L"Yes, restart now");
		else if (on && g_shows == PAGE_CODE && i)
			wadd(text[i], 96, g_keys < 0 ? L"Not right. Try again." : L"B to cancel");
		else if (on && g_shows == PAGE_CODE)
		{
			wadd(text[i], 96, L"Passcode:");
			for (int k = 0; k < 4; k++)
				wadd(text[i], 96, k < g_keys ? L"  *" : L"  _");
		}
		else if (on)
		{
			add_mode_name(text[i], 96, g_modes[g_first + i]);
			if (same(g_modes[g_first + i], g_now))
				wadd(text[i], 96, L" (current)");
		}
		if (on)
		{
			const xobj label = find_deep(o, LABEL_ID, 4);
			set_text(o, text[i]);
			if (label)
				CALLP(g_real_text, label, P(text[i]));
		}
		if (shown(o) != on)
			show(o, (u32)on);
	}
}

/* Hides the page's own rows, and again if the Guide shows one. */
static void hide_rows(void)
{
	int guard = 40;
	for (xobj c = first_child(g_list); c && guard--; c = next_of(c))
	{
		if (!is_row(c) || slot_of(c) >= 0 || !shown(c))
			continue;
		int known = 0;
		for (int i = 0; i < g_hidden_n; i++)
			known |= g_hidden[i] == c;
		if (!known && g_hidden_n == 16)
			continue;
		if (!known)
			g_hidden[g_hidden_n++] = c;
		show(c, 0);
	}
}

static void close_list(int focus)
{
	const xobj ours = our_button(g_list);
	for (int i = 0; i < g_hidden_n; i++)
		show(g_hidden[i], 1);
	if (focus)
		CALL(X_SetFocus, ours);
	for (int i = 0; i < SLOTS; i++)
	{
		const xobj o = slot(i);
		if (o)
			show(o, 0);
	}
	set_heading(g_heading);
	g_list = 0;
}

static int make_slots(xobj column)
{
	const xobj blades = find_child(column, BLADES_NEIGHBOUR_ID),
		off = blades ? blades : find_child(column, NEIGHBOUR_ID), top = end_row(column, 0), last = end_row(column, 1),
		ours = our_button(column);
	wch heading[64];
	vec3 at, low, mine;
	if (!off || !top || !last || !ours || (hr_t)CALL(X_GetPos, top, P(&at)) < 0 ||
		(hr_t)CALL(X_GetPos, last, P(&low)) < 0 || (hr_t)CALL(X_GetPos, ours, P(&mine)) < 0)
		return 0;
	const float pitch = mine.y - low.y;
	if (!(pitch > 4 && pitch < 100 && at.y >= 0))
		return 0;
	g_fit = 0;
	for (float y = at.y + pitch; g_fit < SLOTS && (blades || y <= TAB_HEIGHT); y += pitch)
		g_fit++;
	if (g_fit < 2)
		return 0;
	/* A scrolled tab goes back to its top. */
	for (int i = 0; i < 4; i++)
		if (g_columns[i] == column && g_scroll[i] != 0 && (hr_t)CALL(X_GetPos, column, P(&mine)) >= 0)
		{
			mine.y = g_top[i];
			CALL(X_SetPos, column, P(&mine));
			g_scroll[i] = 0;
		}
	g_list = column;
	for (int i = 0; i < g_fit; i++, at.y += pitch)
	{
		wch id[9] = L"btnMode0";
		id[7] = (wch)('0' + i);
		xobj o = slot(i);
		if (!o)
			o = make_button(column, off, id);
		if (!o)
		{
			for (int j = 0; j < i; j++)
				show(slot(j), 0);
			g_list = 0;
			return 0;
		}
		CALL(X_SetPos, o, P(&at));
	}
	heading[0] = 0;
	const xobj head = find_child(column, L"labelHeading");
	const wch *text = head ? get_text(head) : NULL;
	if (text)
		wadd(heading, 64, text);
	logs("heading found", heading[0]);
	memcpy(g_heading, heading, sizeof heading);
	g_hidden_n = 0;
	return 1;
}

/* Shows one of the pages. Returns 0 if the column cannot hold it. */
static int open_list(xobj column, int page)
{
	int at = 0;
	if (!g_list && !make_slots(column))
		return 0;
	g_shows = page;
	g_rows = page == PAGE_MODES ? g_mode_count : 2;
	g_first = g_keys = g_away = 0;
	for (int i = 0; page == PAGE_MODES && i < g_mode_count; i++)
		if (same(g_modes[i], g_now))
			at = i;
	if (at >= g_fit)
		g_first = at - g_fit + 1;
	fill_rows();
	set_heading(page == PAGE_RESTART ? L"Restart now?" : CAPTION);
	CALL(X_SetFocus, slot(at - g_first));
	hide_rows();
	g_settle = 15; /* frames, so one press is not taken twice */
	return 1;
}

/* Takes the keys of the passcode page. The console's own passcode screen has
 * the same ones: X, Y, the bumpers, the triggers and the D-pad. */
static void type_key(const u16 *key)
{
	const u32 code = key[0];
	if (!(key[2] & 1) || key[2] & 4 || !((code >= 0x5802 && code <= 0x5807) || (code >= 0x5810 && code <= 0x5813)))
		return;
	if (g_keys < 0)
		g_keys = 0;
	g_typed[g_keys++] = (u16)code;
	if (g_keys == 4)
	{
		const int right = passcode_matches(g_code, g_typed);
		memset(g_typed, 0, sizeof g_typed);
		if (right)
		{
			open_list(g_list, PAGE_MODES);
			return;
		}
		g_keys = -1;
	}
	fill_rows();
}

/* Up and down in the list; it wraps, and moves on when there are more rows. */
static xobj list_nav(int i, u32 down)
{
	const int seen = g_rows < g_fit ? g_rows : g_fit;
	if (i < 0)
		return slot(0);
	int to = i + (down ? 1 : -1), first = g_first;
	if (to < 0)
	{
		to = first ? 0 : seen - 1;
		first = first ? first - 1 : g_rows - seen;
	}
	else if (to >= seen)
	{
		const int more = first + seen < g_rows;
		to = more ? seen - 1 : 0;
		first = more ? first + 1 : 0;
	}
	if (first != g_first)
	{
		g_first = first;
		fill_rows();
	}
	return slot(to);
}

static void press_row(int i, u32 user)
{
	if (g_settle || g_request || g_page || g_shows == PAGE_CODE || g_first + i >= g_rows)
		return;
	if (g_shows == PAGE_RESTART && i)
	{
		close_list(1);
		return;
	}
	g_pick = (u32)(g_first + i);
	g_request = 1 + (user < 4 ? user : 0) + (g_shows == PAGE_RESTART ? TASK_RESTART : TASK_APPLY);
}

u32 lm_on_scene(const wch *base, const wch *path, void *init, xobj *scene)
{
	ENTER(4);
	const u32 r = CALLP(g_real_scene, P(base), P(path), P(init), P(scene));
	LEAVE(4);
	if (!g_ready || (hr_t)r < 0 || !scene || !*scene)
		return r;
	/* Settings tabs hold the spare button; the Blades guide has its Personal
	 * Settings page instead. Other guides have a page like that too, but only
	 * the Blades one has an artPanel. */
	const xobj spare = find_deep(*scene, SPARE_ID, 8), off = find_deep(*scene, BLADES_NEIGHBOUR_ID, 8);
	xobj column = spare ? parent_of(spare) : off ? parent_of(off) : 0, like = 0;
	if (column)
		like = spare ? find_child(column, NEIGHBOUR_ID) : find_child(column, L"artPanel") ? off : 0;
	if (!like)
	{
		if (find_deep(*scene, NEIGHBOUR_ID, 8))
			logs("a Settings tab has no spare button", *scene);
		return r;
	}
	int slot = 0, known = 0;
	for (int i = 3; i >= 0; i--)
		if (!g_columns[i] || !CALL(X_IsValid, g_columns[i]))
			slot = i;
	for (int i = 0; i < 4; i++)
		if (g_columns[i] == column)
			slot = i, known = 1;
	if (!known)
	{
		log_column(column);
		/* A spare button that already shows is someone else's: Proto's own
		 * menu is one. That stays as it is, and ours is a new one. */
		if ((!spare || shown(spare)) && !find_child(column, MADE_ID) && !make_button(column, like, MADE_ID))
			return r;
		g_scroll[slot] = 0;
	}
	g_columns[slot] = column;
	const xobj entry = our_button(column);
	const xobj label = find_deep(entry, LABEL_ID, 4);
	set_text(entry, CAPTION);
	if (label)
		CALLP(g_real_text, label, P(CAPTION));
	place(column);
	return r;
}

u32 lm_on_text(xobj o, const wch *text)
{
	if (g_ready && is_ours(o))
		text = CAPTION;
	ENTER(0);
	const u32 r = CALLP(g_real_text, o, P(text));
	LEAVE(0);
	return r;
}

u32 lm_on_message(xobj o, xmsg *m)
{
	if (g_ready && g_list && m->kind == XM_PRESS && m->data && slot_of(o) >= 0 && in_our_column(o))
	{
		press_row(slot_of(o), ((u8 *)m->data)[4]);
		m->handled = 1;
		return 0;
	}
	if (g_ready && g_list && m->kind == XM_GET_TEXT && m->data && slot_of(o) >= 0 && in_our_column(o))
	{
		const u32 r = CALLP(lm_real_message, o, P(m));
		if (!((u32 *)m->data)[2])
		{
			((u32 *)m->data)[3] = P(g_row_text[slot_of(o)]);
			m->handled = 1;
		}
		return r;
	}
	if (!g_ready || !m->data || !is_our_button(o))
	{
		ENTER(1);
		const u32 r = CALLP(lm_real_message, o, P(m));
		LEAVE(1);
		return r;
	}
	u32 *d = m->data;
	if (m->kind == XM_PRESS)
	{
		const u32 user = ((u8 *)m->data)[4];
		m->handled = 1;
		if (g_request || g_page || g_list)
			return 0; /* already on it */
		/* Personal Settings is a page below the Blades guide's first one. */
		g_from = parent_of(o);
		g_deep = find_child(g_from, BLADES_NEIGHBOUR_ID) != 0;
		g_user = user < 4 ? user : 0;
		g_request = 1 + g_user + TASK_LOAD;
		return 0; /* the hidden button's own action never runs */
	}
	if (m->kind == XM_SHOW && !g_list)
		d[0] = 1;
	if (m->kind == XM_SET_TEXT)
		d[3] = P(CAPTION);
	const u32 r = CALLP(lm_real_message, o, P(m));
	if (m->kind == XM_GET_TEXT && !d[2])
	{
		d[3] = P(CAPTION);
		m->handled = 1;
	}
	return r;
}

/* Goes back one page, or closes the Guide, as B would. */
static void press_back(u32 user)
{
	u16 b[4] = {0x5801, 0, 1, (u16)(user << 8)};
	CALLP(g_real_input, P(b));
	b[2] = 2;
	CALLP(g_real_input, P(b));
}

u32 lm_on_input(u16 *key)
{
	const int open = g_ready && key && g_list && CALL(X_IsValid, g_list);
	/* B in the list goes back to the page's own rows. */
	if (g_ready && key && key[0] == 0x5801 && (g_eat_b || open))
	{
		if (key[2] & 1 && !g_eat_b && !g_request)
			close_list(1);
		g_eat_b = !(key[2] & 2);
		return 0;
	}
	/* Letting go of A still counts: it was pressed on the entry. */
	if (open && g_shows == PAGE_CODE && !(key[0] == 0x5800 && key[2] & 2))
	{
		type_key(key);
		return 0;
	}
	ENTER(2);
	const u32 r = CALLP(g_real_input, P(key));
	LEAVE(2);
	return r;
}

/* The worker is done: show its page, if the Guide is still there. */
static void show_page(void)
{
	const int page = (int)g_page;
	g_page = PAGE_NONE;
	if (!g_from || !CALL(X_IsValid, g_from) || open_list(g_from, page))
		return;
	/* No room for a list here: message boxes, with the Guide closed. */
	logs("no list on this page", g_from);
	if (page == PAGE_RESTART)
		return;
	g_two_deep = g_deep;
	g_request = 1 + g_user;
	press_back(g_user);
}

/* Leaving for another tab puts the page back as it was. */
static void watch_focus(void)
{
	g_away = CALL(X_HasFocus, g_list) ? 0 : g_away + 1;
	if (g_away > 10 && !g_request && !g_page)
		close_list(0);
}

u32 lm_on_frame(void)
{
	ENTER(3);
	const u32 r = CALLP(g_real_frame, 0);
	LEAVE(3);
	/* Every frame: the Guide's timers have just moved its rows, and nothing
	 * is drawn until this returns. */
	if (!g_ready)
		return r;
	if (g_back)
	{
		const u32 want = g_request;
		g_back = 0;
		if (want)
			press_back((want & 0xFF) - 1);
	}
	if (g_list && !CALL(X_IsValid, g_list))
		g_list = 0;
	if (g_settle)
		g_settle--;
	if (g_page && !g_request)
		show_page();
	if (g_list)
		watch_focus();
	for (int i = 0; i < 4; i++)
	{
		if (!g_columns[i])
			continue;
		if (g_list && g_columns[i] == g_list)
			hide_rows();
		else if (CALL(X_IsValid, g_columns[i]))
		{
			place(g_columns[i]);
			scroll(i);
		}
		else
			g_columns[i] = 0;
	}
	return r;
}

/* ---- hooking --------------------------------------------------------------------- */

static void flush_code(void *p, u32 size)
{
#ifdef __powerpc__
	const u32 end = P(p) + size;
	for (u32 a = P(p) & ~31u; a < end; a += 32)
		__asm__ volatile("dcbst 0, %0" : : "r"(a) : "memory");
	__asm__ volatile("sync" : : : "memory");
	for (u32 a = P(p) & ~31u; a < end; a += 32)
		__asm__ volatile("icbi 0, %0" : : "r"(a) : "memory");
	__asm__ volatile("sync; isync" : : : "memory");
#else
	(void)p; /* the host test */
	(void)size;
#endif
}

/* A jump through `reg`: r11 at a function's start, r0 in the middle of one,
 * where r11 may already hold something. */
static int put_jump(u32 *at, u32 to, u32 reg, u32 link)
{
	at[0] = 0x3C000000 | reg << 21 | to >> 16;                   /* lis reg, hi */
	at[1] = 0x60000000 | reg << 21 | reg << 16 | (to & 0xFFFF);  /* ori reg, reg, lo */
	at[2] = 0x7C0903A6 | reg << 21;                              /* mtctr reg */
	at[3] = 0x4E800420 | link;                                   /* bctr or bctrl */
	return 4;
}

/* Where another plugin's jump at the start of a function goes, or 0. */
static u32 existing_jump(const u32 *c)
{
	const u32 r = (c[0] >> 21) & 31;
	if (c[0] >> 26 != 15 || (c[0] >> 16 & 31) || c[2] != (0x7C0903A6 | r << 21) || c[3] != 0x4E800420)
		return 0;
	if (c[1] >> 16 == (0x6000 | r << 5 | r))
		return c[0] << 16 | (c[1] & 0xFFFF);
	if (c[1] >> 16 == (0x3800 | r << 5 | r))
		return (c[0] << 16) + (u32)(int32_t)(int16_t)c[1];
	return 0;
}

static void *hook(void *target, void (*to)(void), int slot)
{
	u32 *code = target, *t = lm_trampolines[slot], jump[4];
	int n = 0;
	const u32 chained = existing_jump(code);
	if (chained)
		n = put_jump(t, chained, 11, 0);
	for (int i = 0; !chained && i < 4; i++)
	{
		const u32 w = code[i], op = w >> 26, pc = P(&code[i]);
		if (op == 18) /* b, bl */
		{
			const u32 off = (u32)((int32_t)(w << 6) >> 6) & ~3u;
			n += put_jump(t + n, w & 2 ? off : pc + off, 0, w & 1);
		}
		else if (op == 16) /* bc: skip a long jump unless the condition holds */
		{
			const u32 off = (u32)(int32_t)(int16_t)(w & 0xFFFC), dest = w & 2 ? off : pc + off;
			if (w & 1 || !(w & 0x00800000) || (dest > P(code) && dest < P(code + 4)))
				return NULL; /* counts CTR, links, or lands in the moved part */
			t[n++] = (w & 0xFFFF0000) | 8;
			t[n++] = 0x48000014;
			n += put_jump(t + n, dest, 0, 0);
		}
		else if (op == 19 && w & 1) /* a call through a register */
			return NULL;
		else
			t[n++] = w;
	}
	if (!chained)
		n += put_jump(t + n, P(code + 4), 0, 0);
	flush_code(t, (u32)n * 4);

	/* Hold anyone arriving at the first word while the rest is written. */
	put_jump(jump, P(to), 11, 0);
	*(volatile u32 *)&code[0] = 0x48000000;
	flush_code(code, 4);
	for (int i = 1; i < 4; i++)
		*(volatile u32 *)&code[i] = jump[i];
	flush_code(code, 16);
	*(volatile u32 *)&code[0] = jump[0];
	flush_code(code, 4);
	return t;
}

/* A hook that cannot be made is left out; without the first four there is no
 * entry, and the ones already in place just pass calls through. */
static int install(u32 which)
{
	static void **const real[6] = {&g_real_text, &lm_real_message, &g_real_input, &g_real_frame, &g_real_nav, &g_real_scene};
	static const u8 id[6] = {X_SetText, X_Message, X_Input, X_Frame, X_Nav, X_Scene};
	void (*const to[6])(void) = {lm_hook_text, lm_hook_message, lm_hook_input, lm_hook_frame, lm_hook_nav, lm_hook_scene};
	for (int i = 0; i < 6; i++)
	{
		if (!(which >> i & 1))
			continue;
		const u32 *c = g_fn[id[i]];
		logs(existing_jump(c) ? "hooking (chained)" : "hooking", P(c));
		/* The trampoline address is known before the hook goes live. */
		*real[i] = lm_trampolines[i];
		if (!hook(g_fn[id[i]], to[i], i))
		{
			logs("cannot hook, first word", c[0]);
			return 0;
		}
	}
	return 1;
}

/* ---- start --------------------------------------------------------------------------- */

void lm_thread(void)
{
	/* Let the other plugins and the dashboard settle first. */
	CRUMB(1);
	g_boot_found = read_passcode(&g_boot_code);
	logs("passcode at boot (1 set, 0 none)", (u32)g_boot_found);
	sleep_ms(6000);
#ifdef LM_DEBUG
	CRUMB(2);
	while (!(lm_cmd >> 16 & 1))
	{
		lm_diag[0]++;
		sleep_ms(100);
	}
#endif
	CRUMB(3);
	while (!resolve("xam.xex", K_COUNT, F_COUNT))
		sleep_ms(1000);
	/* If the last start never got past its first seconds, assume this
	 * plugin froze the console and sit this one out, so it can be removed. */
	CRUMB(4);
	char state = 0;
	size_t n = 0;
	const int skip = file_read(GUARD, &state, 1, &n) != 0 && state == '1';
	CRUMB(5);
	file_write(GUARD, skip ? "0" : "1", 1);
	CRUMB(6);
	if (skip)
		logs("the last start did not finish, so staying idle", 0);
	else
		#ifdef LM_DEBUG
		;
#else
		g_ready = (u32)install(63);
#endif
	logs("ready", g_ready);
	for (u32 loops = 0;; loops++)
	{
		if (loops == 100 && !skip)
			file_write(GUARD, "0", 1);
#ifdef LM_DEBUG
		lm_beat++;
		for (int i = 0; i < 6; i++)
			if (lm_cmd >> i & 1 & ~(lm_done >> i))
			{
				if (!install(1u << i))
					lm_failed |= 1u << i;
				lm_done |= 1u << i;
			}
		g_ready = lm_cmd >> 8 & 1;
#endif
		const u32 want = g_request;
		if (want)
		{
			run_task(want);
			g_request = 0;
		}
		if (g_log_saved != g_log_len)
		{
			const u32 n = g_log_len;
			file_write("LaunchMode.log", g_log, n);
			g_log_saved = n;
		}
		sleep_ms(100);
	}
}

int lm_dllmain(u32 module, u32 reason, void *reserved)
{
	(void)module;
	(void)reserved;
	if (reason != 1)
		return 1;
	if (!resolve("xboxkrnl.exe", 0, K_COUNT))
		return 0;
	u32 thread = 0, id = 0;
	/* 2: a system thread, which outlives games. 0x20: high priority, or the
	 * dashboard starves it; it sleeps nearly all the time. */
	if ((int)CALL(K_ExCreateThread, P(&thread), 0x8000, P(&id), 0, P(lm_thread_entry), 0, 0x22) < 0)
		return 0;
	CALL(K_NtClose, thread);
	return 1;
}
