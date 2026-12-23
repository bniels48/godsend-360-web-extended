/* Finds Aurora's parental-control passcode in its settings.db (SQLite), so
 * the menu can use the same one and never keeps a copy. */
#ifndef LM_PASSCODE_H
#define LM_PASSCODE_H
#include <stddef.h>
#include <stdint.h>

/* Reads exactly n bytes at `at`; returns 0 on failure. */
typedef int (*db_read)(void *ctx, uint32_t at, void *buf, size_t n);

/* 1 and *code when a passcode is set, 0 when there is none, -1 when the
 * database cannot be understood. */
int aurora_passcode(db_read rd, void *ctx, uint32_t *code);

/* Aurora packs four keys, one byte each: the low byte of each key code the
 * console's passcode screen returns. */
int passcode_matches(uint32_t code, const uint16_t keys[4]);
#endif
