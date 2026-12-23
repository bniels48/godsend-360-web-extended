/*
 * Runs the plugin's real menu, file and Guide code on Linux against a small
 * fake console: files in memory, scripted message boxes and a fake Settings
 * tab. The plugin keeps pointers in 32-bit words, so the test is linked below
 * 4 GB and runs on a low stack (see test.sh).
 */
#define _GNU_SOURCE
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/mman.h>
#include "main.c"

static int g_fail, g_checks;
#define CHECK(c) do { g_checks++; if (!(c)) { g_fail++; printf("FAIL %d: %s\n", __LINE__, #c); } } while (0)

/* ---- files ---- */
static struct file { char name[96]; char data[0x10000]; size_t n; int used; } g_files[24];
static int g_break_write; /* fail the Nth write from now */
static int g_dir_pos, g_pool, g_locked;
static char g_pool_mem[3 * FILE_MAX];

static struct file *find(const char *n)
{
	for (int i = 0; i < 24; i++)
		if (g_files[i].used && !strcasecmp(g_files[i].name, n))
			return &g_files[i];
	return NULL;
}
static struct file *put_file(const char *n, const char *text)
{
	struct file *f = find(n);
	for (int i = 0; !f; i++)
		if (!g_files[i].used)
			f = &g_files[i];
	strcpy(f->name, n);
	f->n = strlen(text);
	memcpy(f->data, text, f->n);
	f->used = 1;
	return f;
}
static int is(const char *n, const char *text)
{
	struct file *f = find(n);
	const int ok = f && f->n == strlen(text) && !memcmp(f->data, text, f->n);
	if (!ok)
		printf("%s is: %.*s\n", n, f ? (int)f->n : 9, f ? f->data : "(missing)");
	return ok;
}

/* ---- message boxes ---- */
static int g_script[16], g_script_n, g_script_i, g_busy, g_reboots;
static char g_text[16][700], g_btn[16][3][90];
static int g_btns[16];
static void narrow(const wch *w, char *o)
{
	while ((*o++ = (char)*w++))
		;
}
static void script(int n, const int *v)
{
	memcpy(g_script, v, (size_t)n * sizeof *v);
	g_script_n = n;
	g_script_i = g_reboots = 0;
}
#define SCRIPT(...) script(sizeof((int[]){__VA_ARGS__}) / sizeof(int), (int[]){__VA_ARGS__})

/* ---- XUI: a column of buttons, each with a visual that holds a label ---- */
static struct obj { wch id[24]; int parent, shown, alive; float x, y; const wch *text; int pressed, made, dressed, wide, high; wch style[24]; } g_obj[300];
static int g_obj_n, g_keys_sent, g_scene_root, g_focus;
static int add(int parent, const wch *id, int visible, float y)
{
	struct obj *o = &g_obj[++g_obj_n];
	memset(o, 0, sizeof *o);
	for (int i = 0; id[i]; i++)
		o->id[i] = id[i];
	o->parent = parent, o->shown = visible, o->alive = 1, o->x = 12, o->y = y, o->wide = 420, o->high = 47;
	return g_obj_n;
}

/* 0 for a visual, whose id names its style. */
static int wcsncmp_id(const wch *id)
{
	return !(id[0] == 'X' && id[3] == 'B');
}

static u32 fake(int f, const u32 *a)
{
#define PTR(i) ((void *)(uintptr_t)a[i])
	switch (f)
	{
	case K_KeDelay: return 0;
	case K_HalReturnToFirmware: CHECK(a[0] == 1); g_reboots++; return 0;
	case K_NtClose: return 0;
	case K_Alloc: CHECK(!g_pool && a[2] == 2); g_pool++; return (u32)(uintptr_t)memset(g_pool_mem, 0xAA, sizeof g_pool_mem);
	case K_Free: g_pool--; return 0;
	case K_NtCreateFile:
	{
		kattr *oa = PTR(2);
		const char *full = oa->name->buf;
		CHECK(!strncmp(full, "\\Device\\Harddisk0\\Partition1\\", 29) && strlen(full) == oa->name->len);
		const char *n = full + 29;
		if (a[8] & 1)
		{
			for (int i = 0; i < 24; i++)
				if (g_files[i].used && !strncasecmp(g_files[i].name, n, strlen(n)) && g_files[i].name[strlen(n)] == '\\')
				{
					g_dir_pos = 0;
					*(u32 *)PTR(0) = 100;
					return 0;
				}
			return 0xC0000034;
		}
		struct file *f = find(n);
		if (g_locked && strstr(n, "settings.db"))
			return 0xC0000043; /* Aurora is running */
		if (a[7] == 5)
		{
			f = put_file(n, "");
		}
		if (!f)
			return 0xC0000034;
		*(u32 *)PTR(0) = (u32)(f - g_files) + 1;
		return 0;
	}
	case K_NtRead:
	{
		struct file *f = &g_files[a[0] - 1];
		const u32 at = (u32)*(int64_t *)PTR(7);
		u32 n = a[6];
		if (at >= f->n)
			return 0xC0000011;
		if (n > f->n - at)
			n = (u32)f->n - at;
		if (n > 5000)
			n = 5000; /* short reads must work */
		memcpy(PTR(5), f->data + at, n);
		((u32 *)PTR(4))[1] = n;
		return 0;
	}
	case K_NtWrite:
	{
		struct file *f = &g_files[a[0] - 1];
		memcpy(f->data, PTR(5), a[6]);
		f->n = a[6];
		if (g_break_write && !--g_break_write)
			f->n /= 2;
		((u32 *)PTR(4))[1] = (u32)f->n;
		return 0;
	}
	case K_NtFlush: return 0;
	case K_NtQueryDir:
		if (a[8])
			g_dir_pos = 0;
		while (g_dir_pos < 24)
		{
			struct file *f = &g_files[g_dir_pos++];
			if (!f->used || strncasecmp(f->name, "launch_ini\\", 11))
				continue;
			u32 *o = PTR(5);
			o[14] = 0x80;
			o[15] = (u32)strlen(f->name + 11);
			memcpy(o + 16, f->name + 11, o[15]);
			return 0;
		}
		return 0x80000006;
	case X_MsgBox:
	{
		if (g_busy && g_busy--)
			return 5;
		CHECK(g_script_i < g_script_n && a[3] <= 3 && (a[3] ? !a[6] : a[6] == 0x10000 && !a[4]));
		if (g_script_i >= g_script_n)
			return 1;
		const int i = g_script_i++;
		u32 *res = PTR(7), *ov = PTR(8);
		narrow(PTR(2), g_text[i]);
		g_btns[i] = (int)a[3];
		for (u32 b = 0; b < a[3]; b++)
			narrow(((const wch **)PTR(4))[b], g_btn[i][b]);
		if (!a[3])
			memcpy(res, g_script[i] == 1 ? "\x02\x58\x07\x58\x10\x58\x13\x58" : "\x02\x58\x07\x58\x10\x58\x12\x58", 8);
		ov[0] = g_script[i] < 0 ? 1223 : 0;
		if (a[3])
			res[0] = g_script[i] < 0 ? 0 : (u32)g_script[i];
		return 997;
	}
	case X_IsValid: return (u32)g_obj[a[0]].alive;
	case X_GetId: *(const wch **)PTR(1) = g_obj[a[0]].id; return 0;
	case X_Parent: *(u32 *)PTR(1) = (u32)g_obj[a[0]].parent; return 0;
	case X_FirstChild:
	case X_Next:
	{
		const int parent = f == X_Next ? g_obj[a[0]].parent : (int)a[0];
		*(u32 *)PTR(1) = 0;
		for (int i = f == X_Next ? (int)a[0] + 1 : 1; i <= g_obj_n; i++)
			if (g_obj[i].parent == parent)
			{
				*(u32 *)PTR(1) = (u32)i;
				break;
			}
		return 0;
	}
	case X_GetPos: *(vec3 *)PTR(1) = (vec3){g_obj[a[0]].x, g_obj[a[0]].y, 0}; return 0;
	case X_SetPos: g_obj[a[0]].x = ((vec3 *)PTR(1))->x, g_obj[a[0]].y = ((vec3 *)PTR(1))->y; return 0;
	case X_SetText: /* only bare text takes this, as on the console */
		if (!wsame(g_obj[a[0]].id, L"text_Label"))
			return 0x80300016;
		g_obj[a[0]].text = PTR(1);
		return 0;
	case X_Input: g_keys_sent++; return 0;
	case X_Frame: return 0;
	case X_Nav: return 777;
	case X_Outer: return a[0];
	case X_Create: *(u32 *)PTR(1) = (u32)add(0, L"", 1, 0); g_obj[g_obj_n].made = 1; return 0;
	case X_Destroy: g_obj[a[0]].alive = 0; return 0;
	case X_AddChild: g_obj[a[1]].parent = (int)a[0]; return 0;
	case X_PropId: 
		*(u32 *)PTR(2) = wsame(PTR(1), L"Id") ? 7 : wsame(PTR(1), L"Visual") ? 8 : wsame(PTR(1), L"Width") ? 9 : wsame(PTR(1), L"Text") ? 11 : 10;
		CHECK(*(u32 *)PTR(2) != 10 || wsame(PTR(1), L"Height"));
		return 0;
	case X_GetProp:
		if (a[1] == 11)
		{
			((u32 *)PTR(3))[0] = 5;
			((u32 *)PTR(3))[1] = P(g_obj[a[0]].text);
			return 0;
		}
		CHECK((a[1] == 9 || a[1] == 10) && !a[2]);
		*(u32 *)PTR(3) = 4;
		((float *)PTR(3))[1] = (float)(a[1] == 9 ? g_obj[a[0]].wide : g_obj[a[0]].high);
		return 0;
	case X_SetFocus: CHECK(g_obj[a[0]].shown); g_focus = (int)a[0]; return 0;
	case X_HasFocus: /* it, or anything inside it */
		for (int i = g_focus; i; i = g_obj[i].parent)
			if (i == (int)a[0])
				return 1;
		return 0;
	case X_ValInit: case X_ValFree: return 0;
	case X_ValString: ((u32 *)PTR(0))[1] = a[1]; return 0;
	case X_SetProp:
	{
		const wch *v = (const wch *)(uintptr_t)((u32 *)PTR(3))[1];
		CHECK(a[1] == 7 || a[1] == 8);
		for (int i = 0; i == 0 || v[i - 1]; i++)
			(a[1] == 7 ? g_obj[a[0]].id : g_obj[a[0]].style)[i] = v[i];
		return 0;
	}
	case X_GetVisual:
		*(u32 *)PTR(1) = 0;
		for (int i = 1; i <= g_obj_n; i++)
			if (g_obj[i].parent == (int)a[0] && !wcsncmp_id(g_obj[i].id))
				*(u32 *)PTR(1) = (u32)i;
		return 0;
	case X_AttachVisual: g_obj[a[0]].dressed = 1; return 0;
	case X_Scene: *(u32 *)PTR(3) = (u32)g_scene_root; return 0;
	case X_Message:
	{
		xmsg *m = PTR(1);
		if (m->kind == XM_SHOWN) *(u32 *)m->data = (u32)g_obj[a[0]].shown;
		if (m->kind == XM_SHOW) g_obj[a[0]].shown = (int)*(u32 *)m->data;
		if (m->kind == XM_SET_TEXT) { CHECK(m->data_size == 40); g_obj[a[0]].text = (const wch *)(uintptr_t)((u32 *)m->data)[3]; }
		if (m->kind == XM_GET_TEXT) ((u32 *)m->data)[3] = P(g_obj[a[0]].text);
		if (m->kind == XM_PRESS) g_obj[a[0]].pressed++;
		return 0;
	}
	}
	printf("unexpected call %d\n", f);
	exit(1);
}

#define INNER 1000
u32 lm_call(void *fn, const u32 *args, int count)
{
	u32 outer[10];
	const int id = (int)(uintptr_t)fn - 1;
	if (id >= K_COUNT && id != X_MsgBox && id != X_Scene && id != X_Input && id != X_Frame && id != X_Create && id != X_ValInit && id != X_ValFree && id != X_ValString)
	{
		memcpy(outer, args, sizeof outer);
		if (outer[0] > INNER && outer[0] < 2 * INNER)
			outer[0] -= INNER;
		args = outer;
	}
	static const u8 argc[F_COUNT] = {[K_NtCreateFile] = 9, [K_NtQueryDir] = 9, [K_NtRead] = 8, [K_NtWrite] = 8, [X_MsgBox] = 9, [X_GetId] = 2, [X_Scene] = 4};
	const int f = (int)(uintptr_t)fn - 1;
	if (argc[f])
		CHECK(count == argc[f]);
	return fake(f, args);
}
u32 lm_call_size(void *fn, u32 o, const float *s)
{
	CHECK(fn == g_fn[X_SetBounds]);
	g_obj[o].wide = (int)s[0], g_obj[o].high = (int)s[1];
	return 0;
}
int XexGetModuleHandle(const char *n, u32 *h) { (void)n; *h = 1; return 0; }
int XexGetProcedureAddress(u32 h, u32 o, void **a) { (void)h; (void)o; (void)a; return -1; }
void lm_thread_entry(void) {}
void lm_hook_scene(void) {}
void lm_hook_message(void) {}
void lm_hook_text(void) {}
void lm_hook_input(void) {}
void lm_hook_frame(void) {}
void lm_hook_nav(void) {}
u32 lm_trampolines[6][32];

#define B "\xef\xbb\xbf"
#define INI(d) B d "Default = \r\nplugin4 = Hdd:\\xbdm.xex\r\nplugin5 = \r\n"
#define LIVE(name, d) B "; godsend-profile: " name "\r\n" d "Default = \r\nplugin4 = Hdd:\\xbdm.xex\r\nplugin5 = Hdd:\\LaunchMode.xex\r\n"

static void test_menu(void)
{
	SCRIPT(0);
	run_menu(0);
	CHECK(strstr(g_text[0], "no launch modes") && g_reboots == 0);

	put_file("launch_ini\\Stock_Mode.ini", INI(""));
	put_file("launch_ini\\kids_mode.ini", INI(""));
	put_file("launch_ini\\Blades_Mode.ini", INI("; godsend-relive-theme: Blades\r\n"));
	put_file("launch_ini\\NXE_Mode.ini", INI("; godsend-relive-theme: NXE\r\n"));
	put_file("launch_ini\\Proto_Mode.ini", INI(""));
	put_file("launch_ini\\notes.txt", "x");
	put_file("launch.ini", LIVE("kids_mode.ini", ""));
	put_file("Themes\\NXE\\theme.ini", "x");
	put_file("ReLive.ini", "[User Interface]\r\nDefault Theme = Blades\r\nx = 1\r\n");

	/* More, then the first on page two, then Yes. */
	SCRIPT(2, 0, 0);
	g_busy = 3; /* the Guide is still closing */
	run_menu(1);
	CHECK(g_script_i == 3 && g_reboots == 1);
	CHECK(!strncmp(g_text[0], "Current mode: kids mode\n", 24) && strstr(g_text[0], "(1 of 3)"));
	CHECK(!strcmp(g_btn[0][0], "Blades Mode") && !strcmp(g_btn[0][1], "kids mode") && !strcmp(g_btn[0][2], "More..."));
	CHECK(!strcmp(g_btn[1][0], "NXE Mode") && !strcmp(g_btn[1][1], "Proto Mode"));
	CHECK(!strcmp(g_text[2], "NXE Mode is set.\n\nIt takes effect after a restart. Restart now?"));
	CHECK(g_btns[2] == 2 && !strcmp(g_btn[2][0], "Yes") && !strcmp(g_btn[2][1], "No"));
	CHECK(is("launch.ini", LIVE("NXE_Mode.ini", "; godsend-relive-theme: NXE\r\n")));
	CHECK(is("launch.ini.bak", LIVE("kids_mode.ini", "")));
	CHECK(is("LaunchMode.guard", "0"));
	CHECK(is("ReLive.ini", "[User Interface]\r\nDefault Theme = NXE\r\nx = 1\r\n"));

	/* The last page holds one mode and wraps; No does not restart. */
	SCRIPT(2, 2, 1, 1, 1);
	run_menu(0);
	CHECK(g_btns[2] == 2 && !strcmp(g_btn[2][0], "Stock Mode") && !strcmp(g_btn[3][1], "kids mode"));
	CHECK(g_reboots == 0 && is("launch.ini", LIVE("kids_mode.ini", "")));

	/* B leaves everything alone. */
	SCRIPT(-1);
	run_menu(0);
	CHECK(g_reboots == 0 && is("launch.ini", LIVE("kids_mode.ini", "")));

	/* A theme that is not installed is a warning. */
	SCRIPT(0, -1);
	run_menu(0);
	CHECK(strstr(g_text[1], "theme could not be changed") && g_reboots == 0);
	CHECK(is("ReLive.ini", "[User Interface]\r\nDefault Theme = NXE\r\nx = 1\r\n"));

	/* A damaged backup stops before launch.ini; a damaged launch.ini is put back. */
	const char *before = LIVE("Blades_Mode.ini", "; godsend-relive-theme: Blades\r\n");
	g_break_write = 1;
	SCRIPT(1, 0);
	run_menu(0);
	CHECK(strstr(g_text[1], "Nothing was changed") && is("launch.ini", before) && g_reboots == 0);
	g_break_write = 2;
	SCRIPT(1, 0);
	run_menu(0);
	CHECK(strstr(g_text[1], "old one was put back") && is("launch.ini", before) && g_reboots == 0);

	/* A mode made in GODsend while the console runs shows up at once. */
	put_file("launch_ini\\A New One.ini", "plugin5 = Hdd:\\x.xex\n");
	SCRIPT(0, 1);
	run_menu(0);
	CHECK(!strcmp(g_btn[0][0], "A New One") && strstr(g_text[1], "All five plugin slots"));
	CHECK(is("launch.ini", B "; godsend-profile: A New One.ini\r\nplugin5 = Hdd:\\x.xex\r\n"));

	/* Three modes or fewer fit in one box. */
	find("launch_ini\\A New One.ini")->used = find("launch_ini\\NXE_Mode.ini")->used = find("launch_ini\\Stock_Mode.ini")->used = 0;
	SCRIPT(-1);
	run_menu(0);
	CHECK(g_btns[0] == 3 && !strcmp(g_btn[0][2], "Proto Mode") && !strstr(g_text[0], " of "));
}

/* argv[1]: a settings.db whose passcode is X, RT, up, right. */
static const char *g_db;
static void test_lock(void)
{
	static char raw[0x10000];
	FILE *in = fopen(g_db, "rb");
	const size_t n = in ? fread(raw, 1, sizeof raw, in) : 0;
	CHECK(n > 0);
	put_file("launch.ini", LIVE("kids_mode.ini", ""));

	/* No Aurora, or no passcode in it: not locked. */
	SCRIPT(-1);
	run_menu(0);
	CHECK(!strncmp(g_text[0], "Current mode", 12));

	struct file *f = put_file("Aurora_USB\\Data\\Databases\\settings.db", "");
	memcpy(f->data, raw, f->n = n);
	SCRIPT(1, -1); /* right */
	run_menu(0);
	CHECK(strstr(g_text[0], "locked") && g_btns[0] == 0 && !strncmp(g_text[1], "Current mode", 12));
	SCRIPT(2, 0); /* wrong */
	run_menu(0);
	CHECK(g_script_i == 2 && strstr(g_text[1], "not right"));
	/* While Aurora runs the file is locked and the boot-time copy is used. */
	g_boot_found = read_passcode(&g_boot_code);
	g_locked = 1;
	SCRIPT(1, -1);
	run_menu(0);
	CHECK(g_script_i == 2 && !strncmp(g_text[1], "Current mode", 12));
	SCRIPT(2, 0);
	run_menu(0);
	CHECK(strstr(g_text[1], "not right"));
	g_boot_found = -1; /* and if that failed too, it stays locked */
	SCRIPT(0);
	run_menu(0);
	CHECK(g_script_i == 1 && strstr(g_text[0], "stays locked"));
	g_locked = 0;
	SCRIPT(-1); /* B */
	run_menu(0);
	CHECK(g_script_i == 1);
	put_file("Aurora_USB\\Data\\Databases\\settings.db", "damaged");
	SCRIPT(0);
	run_menu(0);
	CHECK(g_script_i == 1 && strstr(g_text[0], "stays locked"));

	/* Only Kids Mode is locked, not others that block Live. */
	put_file("launch.ini", LIVE("Stock_Mode.ini", "liveblock = true\r\n"));
	SCRIPT(-1);
	run_menu(0);
	CHECK(!strncmp(g_text[0], "Current mode", 12));
}

static void test_guide(void)
{
	const wch *cap = CAPTION;
	g_scene_root = add(0, L"SettingsTabSignedIn", 1, 0);
	add(g_scene_root, L"btnPersonalSettings", 1, 10);
	add(g_scene_root, L"btnFamilySettings", 1, 38);
	const int kinect = add(g_scene_root, L"btnKinectTuner", 1, 66);
	const int off = add(g_scene_root, L"btnShutdown", 1, 94);
	const int ours = add(g_scene_root, L"btnXamShutdown", 0, 300);
	add(g_scene_root, L"Backdrop", 1, 1e30f); /* not a row */
	const int visual = add(ours, L"XuiButtonGuide", 1, 0);
	const int label = add(visual, L"text_Label", 1, 0);
	const int other = add(add(off, L"XuiButtonGuide", 1, 0), L"text_Label", 1, 0);
	xobj scene = 0;
	u32 on = 0;

	lm_on_scene(NULL, L"x.xur", NULL, &scene);
	CHECK(scene == (u32)g_scene_root && g_obj[ours].shown && g_obj[ours].y == 122 && g_obj[ours].x == 12);
	CHECK(wsame(g_obj[ours].text, cap) && wsame(g_obj[label].text, cap) && !g_obj[other].text);

	/* The Guide hides a row, moves one and tries to hide ours. */
	g_obj[kinect].shown = 0;
	g_obj[off].y = 66;
	xmsg hide = {20, XM_SHOW, 0, 4, &on};
	lm_on_message((u32)ours, &hide);
	lm_on_frame();
	CHECK(g_obj[ours].shown && g_obj[ours].y == 94);
	on = 0;
	lm_on_message((u32)off, &hide);
	CHECK(!g_obj[off].shown);
	g_obj[off].shown = 1;

	/* Captions: ours stays, others pass through. */
	lm_on_text((u32)label, L"Shutdown XAM (DEBUG)");
	lm_on_text((u32)other, L"Turn Off Console");
	CHECK(wsame(g_obj[label].text, cap) && wsame(g_obj[other].text, L"Turn Off Console"));
	u32 src[10] = {0};
	xmsg get = {20, XM_GET_TEXT, 0, 40, src};
	lm_on_message((u32)ours, &get);
	CHECK(get.handled && wsame((const wch *)(uintptr_t)src[3], cap));

	/* Pressing ours never reaches the hidden button, and closes the Guide. */
	u8 press[12] = {0, 0, 0, 1, 2};
	xmsg p = {20, XM_PRESS, 0, 12, press};
	lm_on_message((u32)ours, &p);
	CHECK(p.handled && !g_obj[ours].pressed && g_request == TASK_LOAD + 3 && !g_deep && g_from == (u32)g_scene_root);
	g_request = 0;
	p.handled = 0;
	lm_on_message((u32)off, &p);
	CHECK(!p.handled && g_obj[off].pressed == 1);
	u16 key[4] = {0x5800, 0, 2, 0};
	lm_on_input(key);
	CHECK(g_keys_sent == 1);
	lm_on_input(key);
	CHECK(g_keys_sent == 2);

	/* A row the Guide threw off screen comes back, with ours below it. */
	g_obj[off].y = 1.7e35f;
	lm_on_frame();
	CHECK(g_obj[off].y == 66 && g_obj[ours].y == 94);

	/* Without a Kinect row, Turn Off Console is never where the Guide says. */
	g_obj[kinect].id[3] = 'X';
	for (float junk = -40; junk < 300; junk += 34)
	{
		g_obj[off].y = junk;
		lm_on_frame();
		CHECK(g_obj[off].y == 66 && g_obj[ours].y == 94);
	}

	/* The D-pad reaches ours and comes back; the rest is the Guide's. */
	CHECK(lm_on_nav((u32)off, 1, 0, 1) == (u32)ours && lm_on_nav((u32)ours, 0, 0, 1) == (u32)off);
	CHECK(lm_on_nav(INNER + (u32)off, 1, 0, 1) == (u32)ours && lm_on_nav(INNER + (u32)ours, 0, 0, 1) == (u32)off);
	CHECK(g_obj[lm_on_nav((u32)ours, 1, 0, 1)].y == 10);
	CHECK(lm_on_nav((u32)off, 0, 0, 1) == 777 && lm_on_nav((u32)ours, 2, 0, 1) == 777);

	/* A closed Guide is forgotten. */
	for (int i = 1; i <= g_obj_n; i++)
		g_obj[i].alive = 0;
	lm_on_frame();
	CHECK(!g_columns[0] && !g_columns[1] && !g_columns[2] && !g_columns[3]);

	/* Blades: a new button under Shut Down, which the D-pad reaches. */
	g_scene_root = add(0, L"scnOptions", 1, 0);
	add(g_scene_root, L"artPanel", 1, 0);
	add(g_scene_root, L"btnB", 1, 612);
	add(g_scene_root, L"btnA", 1, 639);
	const int down = add(g_scene_root, L"btnTurnOff", 1, 420);
	add(g_scene_root, L"btnPlayTimer", 1, 375);
	const int top = add(g_scene_root, L"btnOnlineStatus", 1, 330);
	lm_on_scene(NULL, L"Options.xur", NULL, &scene);
	const int made = g_obj_n;
	CHECK(g_obj[made].made && g_obj[made].dressed && g_obj[made].wide == 420 && g_obj[made].parent == g_scene_root);
	CHECK(g_obj[made].y == 465 && wsame(g_obj[made].text, cap));
	CHECK(lm_on_nav((u32)down, 1, 0, 1) == (u32)made && lm_on_nav((u32)made, 0, 0, 1) == (u32)down);
	CHECK(lm_on_nav((u32)made, 1, 0, 1) == (u32)top);
	/* Its modes are a list on the same page. */
	const int head = add(g_scene_root, L"labelHeading", 1, 40);
	g_obj[head].text = L"Personal Settings";
#define PRESS(o) do { const int it = (o); p.handled = 0; lm_on_message((u32)it, &p); CHECK(p.handled && !g_obj[it].pressed); } while (0)
#define SETTLE() for (int i = 0; i < 16; i++) lm_on_frame()
#define WORK() (run_task(g_request), g_request = 0)
#define ROW(i) ((int)slot(i))
	char row_text[96];
#define SAYS(i, s) (narrow(g_obj[ROW(i)].text, row_text), !strcmp(row_text, s))
	put_file("launch.ini", LIVE("Blades_Mode.ini", "; godsend-relive-theme: Blades\r\n"));
	put_file("launch_ini\\NXE_Mode.ini", INI("; godsend-relive-theme: NXE\r\n"));
	put_file("launch_ini\\Stock_Mode.ini", INI(""));
	put_file("ReLive.ini", "[User Interface]\r\nDefault Theme = Blades\r\n");
	g_request = g_two_deep = 0;
	g_keys_sent = 0;
	put_file("Themes\\Blades\\theme.ini", "x");
	PRESS(made);
	CHECK(g_request == TASK_LOAD + 3 && g_deep);
	lm_on_frame();
	CHECK(!g_list);
	WORK();
	lm_on_frame();
	CHECK(g_list == (u32)g_scene_root && g_rows == 5 && SAYS(0, "Blades Mode (current)") && SAYS(1, "kids mode") && SAYS(4, "Stock Mode"));
	CHECK(g_focus == ROW(0) && wsame(g_obj[head].text, cap) && !g_obj[made].shown && !g_obj[down].shown && !g_obj[top].shown);
	CHECK(g_obj[ROW(0)].y == 330 && g_obj[ROW(4)].y == 510 && g_obj[ROW(4)].shown && !g_obj[ROW(5)].shown);
	CHECK(lm_on_nav((u32)ROW(0), 0, 0, 1) == (u32)ROW(4) && lm_on_nav((u32)ROW(4), 1, 0, 1) == (u32)ROW(0) && lm_on_nav((u32)ROW(1), 1, 0, 1) == (u32)ROW(2));
	const int first_row = ROW(0);
	get.handled = src[3] = 0;
	lm_on_message((u32)ROW(1), &get);
	narrow((const wch *)(uintptr_t)src[3], row_text);
	CHECK(get.handled && !strcmp(row_text, "kids mode"));
	PRESS(ROW(0)); /* the same press still going */
	CHECK(!g_request);
	/* The page showing a row again does not last. */
	g_obj[down].shown = 1;
	SETTLE();
	CHECK(!g_obj[down].shown);
	/* B brings the page back, and only that. */
	u16 bkey[4] = {0x5801, 0, 1, 0};
	lm_on_input(bkey);
	bkey[2] = 2;
	lm_on_input(bkey);
	CHECK(!g_list && !g_keys_sent && g_focus == made && g_obj[made].shown && g_obj[down].shown && g_obj[top].shown && !g_obj[first_row].shown);
	CHECK(wsame(g_obj[head].text, L"Personal Settings"));
	lm_on_frame();
	CHECK(g_obj[made].y == 465);
	bkey[2] = 1;
	lm_on_input(bkey); /* the next B is the Guide's */
	CHECK(g_keys_sent == 1);
	/* Pick one, then No, then again with Yes. */
	const int objects = g_obj_n;
	for (int yes = 0; yes < 2; yes++)
	{
		g_reboots = 0;
		PRESS(made);
		WORK();
		SETTLE();
		CHECK(g_obj_n == objects);
		PRESS(ROW(yes ? 0 : 2));
		CHECK(g_request == TASK_APPLY + 3);
		WORK();
		CHECK(yes ? is("launch.ini", LIVE("Blades_Mode.ini", "; godsend-relive-theme: Blades\r\n")) : is("launch.ini", LIVE("NXE_Mode.ini", "; godsend-relive-theme: NXE\r\n")));
		lm_on_frame();
		CHECK(g_shows == PAGE_RESTART && SAYS(0, "Yes") && SAYS(1, "No") && !g_obj[ROW(2)].shown && g_focus == ROW(0));
		CHECK(wsame(g_obj[head].text, L"Restart now?"));
		SETTLE();
		PRESS(ROW(!yes));
		if (yes)
			WORK();
		CHECK(g_reboots == yes && !!g_list == yes);
	}
	lm_on_input((u16[4]){0x5801, 0, 1, 0});
	lm_on_input((u16[4]){0x5801, 0, 2, 0});
	CHECK(!g_list && wsame(g_obj[head].text, L"Personal Settings"));
	/* More modes than rows: the list moves. */
	char extra[40];
	for (int i = 0; i < 8; i++)
	{
		sprintf(extra, "launch_ini\\z%d.ini", i);
		put_file(extra, INI(""));
	}
	PRESS(made);
	WORK();
	SETTLE();
	int o = g_focus;
	for (int i = 0; i < 12; i++)
		o = (int)lm_on_nav((u32)o, 1, 0, 1);
	CHECK(g_rows == 13 && o == ROW(9) && SAYS(9, "z7") && g_first == 3);
	PRESS(o);
	CHECK(g_pick == 12);
	g_request = 0;
	o = (int)lm_on_nav((u32)o, 1, 0, 1);
	CHECK(o == ROW(0) && g_first == 0 && SAYS(0, "Blades Mode (current)"));
	o = (int)lm_on_nav((u32)o, 0, 0, 1);
	CHECK(o == ROW(9) && g_first == 3);
	for (int i = 0; i < 12; i++)
		o = (int)lm_on_nav((u32)o, 0, 0, 1);
	CHECK(o == ROW(0) && g_first == 0);
	for (int i = 0; i < 8; i++)
	{
		sprintf(extra, "launch_ini\\z%d.ini", i);
		find(extra)->used = 0;
	}
	/* An error leaves the page for a box; so does Kids Mode being set. */
	g_break_write = 1;
	SCRIPT(0);
	g_pick = 1;
	g_request = TASK_APPLY + 3;
	WORK();
	CHECK(g_script_i == 1 && strstr(g_text[0], "Nothing was changed"));
	put_file("launch.ini", LIVE("kids_mode.ini", ""));
	lm_on_input((u16[4]){0x5801, 0, 1, 0});
	lm_on_input((u16[4]){0x5801, 0, 2, 0});
	SCRIPT(0);
	PRESS(made);
	WORK();
	CHECK(g_script_i == 1 && strstr(g_text[0], "stays locked") && !g_page);
	g_request = 3;
	g_two_deep = 0;
	/* It backs out of a page when the picker cannot open yet. */
	g_keys_sent = 0;
	g_back = 1;
	lm_on_frame();
	CHECK(g_keys_sent == 2 && !g_back);
	lm_on_frame();
	CHECK(g_keys_sent == 2);
	for (int i = 1; i <= g_obj_n; i++)
		g_obj[i].alive = 0;
	lm_on_frame();

	/* Proto, signed in: it shows the spare button itself, as its own menu at
	 * the top, and eight rows are already more than fit. */
	static const wch *const rows[7] = {L"btnProfile", L"btnPersonalSettings", L"btnFamilySettings", L"btnSystemSettings",
		L"btnAccountManagement", L"btnKinectTuner", L"btnShutdown"};
	int row[7];
	g_scene_root = add(0, L"SettingsTabSignedIn", 1, 1);
	for (int i = 0; i < 7; i++)
	{
		row[i] = add(g_scene_root, rows[i], 1, 28.0f * (float)(i + 1));
		g_obj[row[i]].wide = 323, g_obj[row[i]].high = 28;
	}
	add(row[6], L"XuiButtonGuide", 1, 0);
	const int proto = add(g_scene_root, L"btnXamShutdown", 1, 0);
	const int proto_label = add(add(proto, L"XuiButtonGuide", 1, 0), L"text_Label", 1, 0);
	g_obj[proto].text = L"Proto";
	lm_on_scene(NULL, L"SettingsTabSignedIn.xur", NULL, &scene);
	const int mine = g_obj_n;
	CHECK(g_obj[mine].made && wsame(g_obj[mine].id, L"btnLaunchMode") && wsame(g_obj[mine].style, L"XuiButtonGuide"));
	CHECK(g_obj[mine].wide == 323 && g_obj[mine].high == 28 && g_obj[mine].y == 224 && wsame(g_obj[mine].text, cap));
	lm_on_scene(NULL, L"again.xur", NULL, &scene);
	CHECK(g_obj_n == mine); /* one is enough */
	lm_on_text((u32)proto_label, L"Proto 2");
	CHECK(g_obj[proto].y == 0 && wsame(g_obj[proto].text, L"Proto") && wsame(g_obj[proto_label].text, L"Proto 2"));
	p.handled = 0, g_request = 0;
	lm_on_message((u32)proto, &p);
	CHECK(!p.handled && g_obj[proto].pressed == 1 && !g_request);
	lm_on_message((u32)mine, &p);
	CHECK(p.handled && g_request == TASK_LOAD + 3 && !g_deep);
	g_request = 0;
	CHECK(lm_on_nav((u32)row[6], 1, 0, 1) == (u32)mine && lm_on_nav((u32)mine, 0, 0, 1) == (u32)row[6]);
	CHECK(lm_on_nav((u32)mine, 1, 0, 1) == (u32)proto);
	/* The column follows the selection, and comes back. */
	static const int walk[][2] = {{0, 1}, {5, 1}, {6, -23}, {7, -51}, {6, -51}, {1, -51}, {0, -27}, {-1, 1}, {7, -51}};
	for (int i = 0; i < 9; i++)
	{
		g_focus = walk[i][0] < 0 ? proto : walk[i][0] == 7 ? mine : row[walk[i][0]];
		lm_on_frame();
		lm_on_frame();
		CHECK(g_obj[g_scene_root].y == (float)walk[i][1]);
		if (g_obj[g_scene_root].y != (float)walk[i][1])
			printf("  step %d at %g\n", i, g_obj[g_scene_root].y);
	}
	/* The list on a Settings tab: seven rows fit, and the tab is at its top. */
	put_file("launch.ini", LIVE("Proto_Mode.ini", ""));
	PRESS(mine);
	WORK();
	SETTLE();
	CHECK(g_list && g_fit == 7 && g_rows == 5 && g_obj[g_scene_root].y == 1 && SAYS(3, "Proto Mode (current)") && g_focus == ROW(3));
	CHECK(g_obj[ROW(0)].y == 0 && g_obj[ROW(4)].y == 112 && !g_obj[proto].shown && !g_obj[mine].shown && !g_obj[row[0]].shown);
	PRESS(ROW(4));
	WORK();
	SETTLE();
	CHECK(SAYS(0, "Yes, restart now") && SAYS(1, "No, later") && is("launch.ini", LIVE("Stock_Mode.ini", "")));
	PRESS(ROW(1));
	SETTLE();
	CHECK(!g_list && g_obj[proto].shown && g_obj[mine].shown && g_focus == mine && g_obj[g_scene_root].y == -51);
	/* Moving to another tab puts the rows back and leaves the focus alone. */
	PRESS(mine);
	WORK();
	SETTLE();
	g_focus = 1;
	SETTLE();
	CHECK(!g_list && g_obj[proto].shown && g_focus == 1);
	/* Kids Mode: the passcode is typed on the page. */
	struct file *db = put_file("Aurora_USB\\Data\\Databases\\settings.db", "");
	FILE *in = fopen(g_db, "rb");
	db->n = fread(db->data, 1, sizeof db->data, in);
	fclose(in);
	put_file("launch.ini", LIVE("kids_mode.ini", ""));
	g_focus = mine;
#define KEY(k) lm_on_input((u16[4]){k, 0, 1, 0}), lm_on_input((u16[4]){k, 0, 2, 0})
	PRESS(mine);
	WORK();
	SETTLE();
	g_keys_sent = 0;
	CHECK(g_shows == PAGE_CODE && SAYS(0, "Passcode:  _  _  _  _") && SAYS(1, "B to cancel") && !g_obj[ROW(2)].shown);
	PRESS(ROW(0));
	CHECK(!g_request);
	KEY(0x5802);
	lm_on_input((u16[4]){0x5802, 0, 5, 0}); /* held down */
	KEY(0x5820); /* the stick */
	CHECK(SAYS(0, "Passcode:  *  _  _  _"));
	KEY(0x5807), KEY(0x5810), KEY(0x5812);
	CHECK(g_shows == PAGE_CODE && SAYS(1, "Not right. Try again.") && SAYS(0, "Passcode:  _  _  _  _"));
	KEY(0x5802), KEY(0x5807), KEY(0x5810);
	CHECK(g_shows == PAGE_CODE && SAYS(0, "Passcode:  *  *  *  _"));
	KEY(0x5813);
	CHECK(g_shows == PAGE_MODES && SAYS(1, "kids mode (current)") && g_keys_sent == 1); /* the last release */
	g_keys_sent = 0;
	KEY(0x5801);
	CHECK(!g_list && !g_keys_sent);
	/* It asks again every time, and B leaves it locked. */
	PRESS(mine);
	WORK();
	SETTLE();
	CHECK(g_shows == PAGE_CODE);
	KEY(0x5801);
	CHECK(!g_list && g_focus == mine && is("launch.ini", LIVE("kids_mode.ini", "")));
	/* No room for a list: boxes, after closing the Guide. */
	for (int i = 0; i < 7; i++)
		g_obj[row[i]].shown = i == 6;
	g_obj[proto].shown = 0;
	PRESS(mine);
	run_task(g_request);
	lm_on_frame();
	CHECK(g_page && !g_list); /* not before the worker is done */
	g_request = 0;
	g_obj[row[6]].y = 190;
	g_obj[mine].y = 218;
	show_page();
	CHECK(!g_list && g_request == TASK_MENU + 3 && g_keys_sent == 2);
	g_request = g_two_deep = 0;
	for (int i = 1; i <= g_obj_n; i++)
		g_obj[i].alive = 0;
	lm_on_frame();

	/* The same page in another guide is left alone. */
	g_scene_root = add(0, L"scnOptions", 1, 0);
	add(g_scene_root, L"btnTurnOff", 1, 420);
	const int before = g_obj_n;
	lm_on_scene(NULL, L"Options.xur", NULL, &scene);
	CHECK(g_obj_n == before && !g_columns[0]);

	/* A tab without the spare button is left alone. */
	g_scene_root = add(0, L"Other", 1, 0);
	add(g_scene_root, L"btnShutdown", 1, 10);
	lm_on_scene(NULL, L"y.xur", NULL, &scene);
	CHECK(!g_columns[0]);
}

/* Function starts as they are on dashboard 17559. */
static void test_hook(void)
{
	static u32 frame[4] = {0x7d8802a6, 0x4bf5302d, 0x9421ff60, 0x3d6081ad};
	static u32 chained[4] = {0x3d609091, 0x396bfc10, 0x7d6903a6, 0x4e800420};
	static u32 cond[4] = {0x2f030000, 0x419a0040, 0x7d8802a6, 0x9421ff60};
	static u32 ret[4] = {0x38600000, 0x4e800421, 0, 0};
	static u32 nav[4] = {0x7cc73378, 0x2b030000, 0x409a0008, 0x4e800020};
	const u32 back = P(frame + 4), bl = P(&frame[1]) + 0xfff5302c, dest = P(&cond[1]) + 0x40;
	u32 *t = hook(frame, lm_hook_frame, 0);
	CHECK(t[0] == 0x7d8802a6 && t[1] == (0x3c000000 | bl >> 16) && t[2] == (0x60000000 | (bl & 0xffff)) && t[3] == 0x7c0903a6 && t[4] == 0x4e800421);
	CHECK(t[5] == 0x9421ff60 && t[6] == 0x3d6081ad && t[7] == (0x3c000000 | back >> 16) && t[10] == 0x4e800420);
	CHECK(existing_jump(frame) == P(lm_hook_frame));
	CHECK(existing_jump(chained) == 0x9090fc10);
	t = hook(chained, lm_hook_scene, 1);
	CHECK(existing_jump(t) == 0x9090fc10 && existing_jump(chained) == P(lm_hook_scene));
	t = hook(cond, lm_hook_text, 2);
	CHECK(t && t[1] == 0x419a0008 && t[2] == 0x48000014 && t[3] == (0x3c000000 | dest >> 16) && t[7] == 0x7d8802a6);
	t = hook(nav, lm_hook_nav, 4);
	CHECK(t && t[2] == 0x409a0008 && t[3] == 0x48000014 && t[4] == (0x3c000000 | P(nav + 4) >> 16) && t[8] == 0x4e800020);
	CHECK(!hook(ret, lm_hook_text, 3) && ret[0] == 0x38600000);
}

static void *all(void *x)
{
	for (int i = 0; i < F_COUNT; i++)
		g_fn[i] = (void *)(uintptr_t)(i + 1);
	lm_real_message = g_fn[X_Message], g_real_scene = g_fn[X_Scene], g_real_text = g_fn[X_SetText];
	g_real_input = g_fn[X_Input], g_real_frame = g_fn[X_Frame], g_real_nav = g_fn[X_Nav];
	g_ready = 1;
	test_menu();
	test_lock();
	test_guide();
	test_hook();
	return x;
}

int main(int argc, char **argv)
{
	if (argc > 1)
		g_db = argv[1];
	pthread_attr_t a;
	pthread_t t;
	void *stack = mmap(NULL, 1 << 20, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_32BIT, -1, 0);
	pthread_attr_init(&a);
	if (stack == MAP_FAILED || pthread_attr_setstack(&a, stack, 1 << 20) || pthread_create(&t, &a, all, NULL))
		return 2;
	pthread_join(t, NULL);
	CHECK(!g_pool);
	printf("%d checks, %d failed\n", g_checks, g_fail);
	return g_fail != 0;
}
