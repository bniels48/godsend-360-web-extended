// The name a game gets on the Xbox's FATX drive, which refuses some characters
// and anything over 42 long. Same rules as salviaFileName in
// src/server/services/pipeline/salvia_names.go, which has the test cases.
const maxName = 42
const letters: Record<string, string> = { 'ß': 'ss', 'æ': 'ae', 'ø': 'o', '’': "'", '–': '-', '—': '-' }

function fatxChars(text: string): string {
  return text.replace(/: /g, ' - ').replace(/\//g, '-').replace(/ \+ /g, ' & ')
    .replace(/[ßæø’–—]/g, letter => letters[letter]).normalize('NFD')
    .replace(/[^\x20-\x7e]/g, '').replace(/["*+,/:;<=>?\\|`]/g, '')
}

export function salviaFileName(name: string): string {
  let ext = name.match(/\.[^.]*$/)?.[0] ?? ''
  if (ext.length > 6 || /[ ()[\]]/.test(ext)) ext = ''
  let stem = fatxChars(name.slice(0, name.length - ext.length)).trim()
  ext = fatxChars(ext)
  let limit = maxName - ext.length
  if (stem.length > limit) {
    let parts = ''
    const tags: string[] = []
    for (;;) {
      const tag = stem.match(/\s*(\([^()]*\)|\[[^[\]]*\])\s*$/)?.[0]
      if (!tag || tag === stem) break
      stem = stem.slice(0, stem.length - tag.length)
      if (/^\s*[([](disc|disk|track|side|tape|part)\b/i.test(tag)) parts = ` ${tag.trim()}${parts}`
      else tags.unshift(` ${tag.trim()}`)
    }
    limit -= parts.length
    if (stem.length > limit) stem = stem.replace(/\bVolume\b/g, 'Vol')
    if (limit > 0) stem = stem.slice(0, limit)
    for (const tag of tags) { if (stem.length + tag.length > limit) break; stem += tag }
    stem = stem.replace(/[ -]+$/, '') + parts
  }
  return (stem.replace(/[ .]+$/, '') || 'game') + ext
}
