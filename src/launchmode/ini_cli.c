/* Host test driver for ini.c, run by launchini's Go tests:
 *   ini_cli apply NAME [nomenu]   profile on stdin, launch.ini on stdout
 *   ini_cli applied | theme       value on stdout
 *   ini_cli passcode               settings.db on stdin, "result code" on stdout
 *   ini_cli settheme THEME        ReLive.ini on stdin and stdout
 * The exit code is 0, or 1 when the text is refused. */
#include <stdio.h>
#include <string.h>
#include "ini.h"
#include "passcode.h"

static char in[0x20000], out[0x20000];
static size_t n;

static int from_stdin(void *ctx, uint32_t at, void *buf, size_t want)
{
	(void)ctx;
	if (at > n || want > n - at)
		return 0;
	memcpy(buf, in + at, want);
	return 1;
}

int main(int argc, char **argv)
{
	n = fread(in, 1, sizeof in, stdin);
	char v[128];
	if (argc > 2 && !strcmp(argv[1], "apply"))
	{
		if (!ini_valid_name(argv[2]))
			return 1;
		n = ini_normalize(in, n, argv[2], out, sizeof out);
		if (!n)
			return 1;
		if (argc == 3)
			ini_keep_plugin(out, &n, sizeof out);
		fwrite(out, 1, n, stdout);
	}
	else if (argc > 2 && !strcmp(argv[1], "settheme"))
	{
		ini_set_theme(in, &n, sizeof in, argv[2]);
		fwrite(in, 1, n, stdout);
	}
	else if (argc == 2 && !strcmp(argv[1], "passcode"))
	{
		uint32_t code = 0;
		const int r = aurora_passcode(from_stdin, NULL, &code);
		printf("%d %lu", r, (unsigned long)code);
	}
	else if (argc == 2)
	{
		(!strcmp(argv[1], "theme") ? ini_theme : ini_applied)(in, n, v, sizeof v);
		fputs(v, stdout);
	}
	return 0;
}
