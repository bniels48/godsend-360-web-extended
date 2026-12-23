#include "passcode.h"
#include <string.h>

#define PAGE_MAX 4096

struct db
{
	db_read rd;
	void *ctx;
	uint32_t size, usable, budget;
	unsigned char page[PAGE_MAX];
};

struct col { const unsigned char *p; uint32_t n; int text; };

typedef int (*row_fn)(const struct col *c, uint32_t n, uint32_t *out); /* nonzero stops */

static uint32_t be(const unsigned char *p, uint32_t n)
{
	uint32_t v = 0;
	while (n--)
		v = v << 8 | *p++;
	return v;
}

/* A SQLite varint; values here fit 32 bits. Returns its length, 0 if cut off. */
static uint32_t varint(const unsigned char *p, const unsigned char *end, uint32_t *v)
{
	*v = 0;
	for (uint32_t i = 0; i < 9 && p + i < end; i++)
	{
		if (i == 8)
			return 9;
		*v = *v << 7 | (p[i] & 0x7F);
		if (!(p[i] & 0x80))
			return i + 1;
	}
	return 0;
}

static int load(struct db *d, uint32_t page)
{
	if (!page || page > 0xFFFFFFFFu / PAGE_MAX || !d->budget)
		return 0;
	d->budget--;
	return d->rd(d->ctx, (page - 1) * d->size, d->page, d->size);
}

/* Visits every live row of a table's b-tree. -1: damaged. */
static int walk(struct db *d, uint32_t page, int depth, row_fn fn, uint32_t *out)
{
	const uint32_t at = page == 1 ? 100 : 0;
	if (depth > 8 || !load(d, page))
		return -1;
	const int kind = d->page[at];
	const uint32_t cells = be(d->page + at + 3, 2);
	if (kind == 5)
	{
		if (at + 12 + cells * 2 > d->size)
			return -1;
		for (uint32_t i = 0; i <= cells; i++)
		{
			if (i && !load(d, page))
				return -1;
			uint32_t child;
			if (i == cells)
				child = be(d->page + at + 8, 4);
			else
			{
				const uint32_t c = be(d->page + at + 12 + i * 2, 2);
				if (c + 4 > d->size)
					return -1;
				child = be(d->page + c, 4);
			}
			const int r = walk(d, child, depth + 1, fn, out);
			if (r)
				return r;
		}
		return 0;
	}
	if (kind != 13 || at + 8 + cells * 2 > d->size)
		return -1;
	for (uint32_t i = 0; i < cells; i++)
	{
		const unsigned char *end = d->page + d->usable, *p = d->page + be(d->page + at + 8 + i * 2, 2);
		uint32_t len, id, head, k;
		if (p >= end || !(k = varint(p, end, &len)) || !(id = varint(p + k, end, &head)))
			return -1;
		p += k + id;
		/* A long row continues on other pages; only its start is needed. */
		const unsigned char *stop = len < (uint32_t)(end - p) ? p + len : end;
		if (!(k = varint(p, stop, &head)) || head > (uint32_t)(stop - p))
			return -1;
		const unsigned char *h = p + k, *hend = p + head, *body = hend;
		struct col c[8];
		uint32_t n = 0;
		while (h < hend && n < 8)
		{
			static const unsigned char width[12] = {0, 1, 2, 3, 4, 6, 8, 8, 0, 0, 0, 0};
			uint32_t t;
			if (!(k = varint(h, hend, &t)))
				return -1;
			h += k;
			const uint32_t w = t < 12 ? width[t] : (t - 12) / 2;
			if (w > (uint32_t)(stop - body))
				break;
			c[n].p = body;
			c[n].n = w;
			c[n].text = t >= 13 && (t & 1);
			n++;
			body += w;
		}
		const int r = fn(c, n, out);
		if (r)
			return r;
	}
	return 0;
}

static int text_is(const struct col *c, const char *s)
{
	uint32_t i = 0;
	for (; c->text && i < c->n && s[i]; i++)
	{
		const int a = c->p[i] >= 'A' && c->p[i] <= 'Z' ? c->p[i] + 32 : c->p[i];
		const int b = s[i] >= 'A' && s[i] <= 'Z' ? s[i] + 32 : s[i];
		if (a != b)
			return 0;
	}
	return c->text && i == c->n && !s[i];
}

/* sqlite_master: type, name, tbl_name, rootpage, sql */
static int find_table(const struct col *c, uint32_t n, uint32_t *out)
{
	if (n < 4 || !text_is(&c[0], "table") || !text_is(&c[1], "SystemSettings") || c[3].text || c[3].n > 4)
		return 0;
	*out = be(c[3].p, c[3].n);
	return 1;
}

/* SystemSettings: Id, Name, Value (decimal text) */
static int find_code(const struct col *c, uint32_t n, uint32_t *out)
{
	uint32_t v = 0;
	if (n < 3 || !text_is(&c[1], "PCPasscode"))
		return 0;
	if (!c[2].n)
		return 2;
	if (!c[2].text || c[2].n > 10)
		return -1;
	for (uint32_t i = 0; i < c[2].n; i++)
	{
		const uint32_t d = (uint32_t)c[2].p[i] - '0';
		if (d > 9 || v > (0xFFFFFFFFu - d) / 10)
			return -1;
		v = v * 10 + d;
	}
	*out = v;
	return v ? 1 : 2; /* 2: found, not set */
}

int aurora_passcode(db_read rd, void *ctx, uint32_t *code)
{
	static struct db d;
	uint32_t root = 0;
	d.rd = rd;
	d.ctx = ctx;
	d.budget = 2000;
	if (!rd(ctx, 0, d.page, 100) || memcmp(d.page, "SQLite format 3", 16))
		return -1;
	d.size = be(d.page + 16, 2);
	d.usable = d.size - d.page[20];
	if (d.size < 512 || d.size > PAGE_MAX || d.size & (d.size - 1))
		return -1;
	int r = walk(&d, 1, 0, find_table, &root);
	if (r <= 0)
		return r;
	r = walk(&d, root, 0, find_code, code);
	return r == 2 ? 0 : r;
}

int passcode_matches(uint32_t code, const uint16_t keys[4])
{
	/* Either byte order: which one Aurora uses has not been confirmed. */
	uint32_t a = 0, b = 0;
	for (int i = 0; i < 4; i++)
	{
		if (keys[i] >> 8 != 0x58)
			return 0;
		a = a << 8 | (keys[i] & 0xFF);
		b = b >> 8 | (uint32_t)(keys[i] & 0xFF) << 24;
	}
	return code == a || code == b;
}
