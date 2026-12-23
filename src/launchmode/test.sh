#!/bin/sh
# Runs the plugin's own code against a fake console on x86-64 Linux.
set -e
cd "$(dirname "$0")"
OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
gcc -g -O1 -fsanitize=address,undefined -fno-sanitize-recover=all ini_cli.c ini.c passcode.c -o "$OUT/cli"
python3 test_passcode.py "$OUT/cli" "$OUT/settings.db"
clang -g -O1 -no-pie -fno-pie -fshort-wchar -w -pthread host_test.c ini.c passcode.c -o "$OUT/t"
"$OUT/t" "$OUT/settings.db"
