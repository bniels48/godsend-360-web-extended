/* The few C library functions the plugin and the compiler need. */
#include <stddef.h>

void *memcpy(void *d, const void *s, size_t n)
{
	char *o = d;
	const char *i = s;
	while (n--)
		*o++ = *i++;
	return d;
}

void *memmove(void *d, const void *s, size_t n)
{
	char *o = d;
	const char *i = s;
	if (o <= i)
		return memcpy(d, s, n);
	while (n--)
		o[n] = i[n];
	return d;
}

void *memset(void *d, int c, size_t n)
{
	char *o = d;
	while (n--)
		*o++ = (char)c;
	return d;
}

int memcmp(const void *a, const void *b, size_t n)
{
	const unsigned char *x = a, *y = b;
	for (; n; n--, x++, y++)
		if (*x != *y)
			return *x - *y;
	return 0;
}

size_t strlen(const char *s)
{
	size_t n = 0;
	while (s[n])
		n++;
	return n;
}

char *strcpy(char *d, const char *s)
{
	char *o = d;
	while ((*o++ = *s++))
		;
	return d;
}

char *strchr(const char *s, int c)
{
	for (; *s != (char)c; s++)
		if (!*s)
			return NULL;
	return (char *)s;
}
