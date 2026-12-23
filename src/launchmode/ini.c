#include "ini.h"
#include <string.h>

static int lower(int c) { return c >= 'A' && c <= 'Z' ? c + 32 : c; }
static int is_blank(int c) { return c == ' ' || c == '\t'; }

static int same_ci(const char *a, const char *b, size_t n)
{
	for (size_t i = 0; i < n; i++)
		if (lower((unsigned char)a[i]) != lower((unsigned char)b[i]))
			return 0;
	return 1;
}

int ini_valid_name(const char *s)
{
	const size_t n = strlen(s);
	if (n < 5 || n > 64 || !same_ci(s + n - 4, ".ini", 4))
		return 0;
	if (n == 10 && same_ci(s, "launch.ini", 10))
		return 0;
	for (size_t i = 0; i < n - 4; i++)
	{
		const int c = lower((unsigned char)s[i]);
		const int alnum = (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9');
		if (!alnum && (i == 0 || c == 0 || !strchr(" _().+-", c)))
			return 0;
	}
	return 1;
}

/* "; key: value" on one line. Returns the value's start and length. */
static const char *directive(const char *l, size_t n, const char *key, size_t *vlen)
{
	const size_t k = strlen(key);
	size_t i = 0;
	if (n >= 3 && !memcmp(l, "\xef\xbb\xbf", 3))
		i = 3;
	if (i >= n || l[i++] != ';')
		return NULL;
	while (i < n && is_blank(l[i]))
		i++;
	if (n - i < k || !same_ci(l + i, key, k))
		return NULL;
	i += k;
	while (i < n && is_blank(l[i]))
		i++;
	while (n > i && is_blank(l[n - 1]))
		n--;
	*vlen = n - i;
	return l + i;
}

/* The next line without its ending; *pos moves past it. */
static int next_line(const char *in, size_t n, size_t *pos, const char **l, size_t *len)
{
	if (*pos > n)
		return 0;
	size_t e = *pos;
	while (e < n && in[e] != '\r' && in[e] != '\n')
		e++;
	*l = in + *pos;
	*len = e - *pos;
	*pos = e >= n ? n + 1 : e + (in[e] == '\r' && e + 1 < n && in[e + 1] == '\n' ? 2 : 1);
	return 1;
}

static int utf8_ok(const char *s, size_t n)
{
	const unsigned char *p = (const unsigned char *)s, *e = p + n;
	while (p < e)
	{
		const unsigned c = *p++;
		if (c == 0)
			return 0;
		if (c < 0x80)
			continue;
		const int more = c >= 0xC2 && c < 0xE0 ? 1 : (c & 0xF0) == 0xE0 ? 2 : c >= 0xF0 && c < 0xF5 ? 3 : 0;
		if (!more || e - p < more)
			return 0;
		if ((c == 0xE0 && p[0] < 0xA0) || (c == 0xED && p[0] > 0x9F) || (c == 0xF0 && p[0] < 0x90) ||
			(c == 0xF4 && p[0] > 0x8F))
			return 0;
		for (int i = 0; i < more; i++)
			if ((*p++ & 0xC0) != 0x80)
				return 0;
	}
	return 1;
}

static int put(char *out, size_t cap, size_t *o, const char *s, size_t n)
{
	if (n > cap - *o)
		return 0;
	memcpy(out + *o, s, n);
	*o += n;
	return 1;
}

size_t ini_normalize(const char *in, size_t n, const char *profile, char *out, size_t cap)
{
	size_t o = 0, pos = 0, len, v;
	const char *l;
	int text = 0;
	if (!utf8_ok(in, n))
		return 0;
	if (n >= 3 && !memcmp(in, "\xef\xbb\xbf", 3))
		in += 3, n -= 3;
	if (!put(out, cap, &o, "\xef\xbb\xbf; godsend-profile: ", 22) || !put(out, cap, &o, profile, strlen(profile)) ||
		!put(out, cap, &o, "\r\n", 2))
		return 0;
	const size_t body = o;
	while (next_line(in, n, &pos, &l, &len))
	{
		if (directive(l, len, "godsend-profile:", &v))
			continue;
		for (size_t i = 0; i < len; i++)
			text |= !is_blank(l[i]) && l[i] != '\v' && l[i] != '\f';
		if (!put(out, cap, &o, l, len) || !put(out, cap, &o, "\r\n", 2))
			return 0;
	}
	while (o > body && (out[o - 1] == '\r' || out[o - 1] == '\n'))
		o--;
	if (!text || !put(out, cap, &o, "\r\n", 2))
		return 0;
	return o;
}

static void copy_out(char *out, size_t cap, const char *s, size_t n)
{
	if (n >= cap)
		n = cap - 1;
	memcpy(out, s, n);
	out[n] = 0;
}

void ini_applied(const char *in, size_t n, char *out, size_t cap)
{
	size_t pos = 0, len, v;
	const char *l;
	out[0] = 0;
	while (next_line(in, n, &pos, &l, &len))
	{
		const char *s = directive(l, len, "godsend-profile:", &v);
		if (s)
		{
			copy_out(out, cap, s, v);
			return;
		}
	}
}

void ini_theme(const char *in, size_t n, char *out, size_t cap)
{
	size_t pos = 0, len, v;
	const char *l;
	out[0] = 0;
	while (next_line(in, n, &pos, &l, &len))
	{
		const char *s = l[0] == ';' && len ? directive(l, len, "godsend-relive-theme:", &v) : NULL;
		if (!s || !v)
			continue;
		size_t i = 0;
		for (; i < v; i++)
		{
			const int c = lower((unsigned char)s[i]);
			if (!((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-'))
				break;
		}
		if (i == v)
		{
			copy_out(out, cap, s, v);
			return;
		}
	}
}

/* Replaces buf[at, at+old) with s. */
static int splice(char *buf, size_t *n, size_t cap, size_t at, size_t old, const char *s)
{
	const size_t len = strlen(s);
	if (*n - old + len > cap)
		return 0;
	memmove(buf + at + len, buf + at + old, *n - at - old);
	memcpy(buf + at, s, len);
	*n = *n - old + len;
	return 1;
}

/* "key = value": the offset of the value within the line, or -1. */
static int value_at(const char *l, size_t len, const char *key, size_t k)
{
	size_t i = k;
	if (len < k || !same_ci(l, key, k))
		return -1;
	while (i < len && is_blank(l[i]))
		i++;
	if (i >= len || l[i++] != '=')
		return -1;
	while (i < len && is_blank(l[i]))
		i++;
	return (int)i;
}

int ini_keep_plugin(char *buf, size_t *n, size_t cap)
{
	const size_t f = strlen(INI_PLUGIN_FILE);
	size_t pos = 0, len, at = 0;
	const char *l;
	int best = 0;
	while (next_line(buf, *n, &pos, &l, &len))
	{
		if (len < 7 || l[6] < '1' || l[6] > '5' || !same_ci(l, "plugin", 6))
			continue;
		const int v = value_at(l, len, l, 7);
		if (v < 0)
			continue;
		size_t e = len;
		while (e > (size_t)v && is_blank(l[e - 1]))
			e--;
		const size_t vl = e - (size_t)v;
		if (vl >= f && same_ci(l + e - f, INI_PLUGIN_FILE, f) && (vl == f || l[e - f - 1] == '\\'))
			return 0;
		if (vl == 0 && l[6] - '0' > best)
		{
			best = l[6] - '0';
			at = (size_t)(l - buf);
		}
	}
	if (!best)
		return -1;
	size_t end = at;
	while (end < *n && buf[end] != '\r' && buf[end] != '\n')
		end++;
	char line[] = "plugin0 = " INI_PLUGIN_PATH;
	line[6] = (char)('0' + best);
	return splice(buf, n, cap, at, end - at, line) ? 1 : -1;
}

int ini_is_kids(const char *profile)
{
	return strlen(profile) >= 4 && same_ci(profile, "kids", 4);
}

int ini_set_theme(char *buf, size_t *n, size_t cap, const char *theme)
{
	size_t pos = 0, len;
	const char *l;
	while (next_line(buf, *n, &pos, &l, &len))
	{
		const int v = value_at(l, len, "Default Theme", 13);
		if (v < 0)
			continue;
		size_t e = len;
		while (e > (size_t)v && is_blank(l[e - 1]))
			e--;
		if (e - (size_t)v == strlen(theme) && !memcmp(l + v, theme, e - (size_t)v))
			return 0;
		return splice(buf, n, cap, (size_t)(l - buf) + (size_t)v, len - (size_t)v, theme) ? 1 : -1;
	}
	return -1;
}
