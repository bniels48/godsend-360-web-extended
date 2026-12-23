/* launch.ini editing shared by the plugin and its host test. This is the C
 * twin of src/server/services/launchini: both must produce the same bytes. */
#ifndef LM_INI_H
#define LM_INI_H
#include <stddef.h>

#define INI_PLUGIN_FILE "LaunchMode.xex"
#define INI_PLUGIN_PATH "Hdd:\\" INI_PLUGIN_FILE

/* A profile file name GODsend accepts. */
int ini_valid_name(const char *name);

/* Profile bytes to launch.ini bytes: BOM, tracking comment naming `profile`,
 * CRLF lines. Returns the length, or 0 if the text is unusable or too big. */
size_t ini_normalize(const char *in, size_t n, const char *profile, char *out, size_t cap);

/* The name in the tracking comment, or "" when there is none. */
void ini_applied(const char *in, size_t n, char *out, size_t cap);

/* The theme named by "; godsend-relive-theme:", or "". */
void ini_theme(const char *in, size_t n, char *out, size_t cap);

/* Keeps this plugin loaded in every mode: 0 already listed, 1 added to the
 * highest empty slot, -1 no empty slot (or no room). Updates *n. */
int ini_keep_plugin(char *buf, size_t *n, size_t cap);

/* Whether a profile is the kids' mode: its name starts with "Kids". */
int ini_is_kids(const char *profile);

/* Points ReLive.ini at `theme`: 0 already set, 1 changed, -1 no such line. */
int ini_set_theme(char *buf, size_t *n, size_t cap, const char *theme);
#endif
