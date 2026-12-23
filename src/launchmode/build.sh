#!/bin/sh
# Builds LaunchMode.xex without Microsoft's SDK: clang and ld.lld (18 or
# newer) make an ELF, and Xenon Forge's xex-link packs it as a XEX.
#
#   XEX_LINK=/path/to/xex-link src/launchmode/build.sh [output folder]
#
# xex-link: https://github.com/landaire/xenon-forge (cargo build --release
# -p xex-link). Without XEX_LINK the script stops after the ELF.
set -e
cd "$(dirname "$0")"
OUT=${1:-build}
mkdir -p "$OUT"
T="--target=powerpc-unknown-none-eabi -mcpu=ppc"
C="$T -Os -ffreestanding -fno-builtin -fshort-wchar -ffunction-sections -fdata-sections -Iinclude -Wall -Wextra -Werror $CFLAGS"
for f in main ini passcode rt; do clang $C -c $f.c -o "$OUT/$f.o"; done
clang $T -c entry.S -o "$OUT/entry.o"
ld.lld "$OUT"/entry.o "$OUT"/main.o "$OUT"/ini.o "$OUT"/passcode.o "$OUT"/rt.o --gc-sections -z norelro -T link.x --no-rosegment -o "$OUT/LaunchMode.elf"
# See xex.toml: outside this range the kernel unmaps the plugin.
case $(grep -o '^load_address = 0x9[01]' xex.toml) in "") echo "bad load address"; exit 1 ;; esac
if [ -z "$XEX_LINK" ]; then
	echo "linked $OUT/LaunchMode.elf (set XEX_LINK to pack the .xex)"
	exit 0
fi
"$XEX_LINK" "$OUT/LaunchMode.elf" "$OUT/LaunchMode.xex" --manifest xex.toml
ls -l "$OUT/LaunchMode.xex"
