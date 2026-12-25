import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { deleteFtp, ftpBatch, getDrives, getFtpJobs, listFtp, mkdirFtp, renameFtp, uploadBrowserFiles, type FtpEntry, type FtpJob } from './api'
import { useI18n } from './i18n'

// Salvia is a libretro frontend for the Xbox 360. It reads games from one
// folder per system under its "roms" folder. Folder names and extensions are
// the ones its README lists.
type SalviaSystem = { folder: string; name: string; extensions: string }
const amiga = 'adf adz dms fdi raw ipf hdf hdz lha slave info cue ccd nrg mds iso chd uae m3u zip 7z'
const atari8 = 'xfd atr dcm cas bin a52 zip atx car rom com xex m3u'
export const salviaSystems: SalviaSystem[] = [
  { folder: '3do', name: '3DO', extensions: 'iso bin cue chd' },
  { folder: 'amiga500', name: 'Amiga 500', extensions: amiga },
  { folder: 'amiga1200', name: 'Amiga 1200', extensions: amiga },
  { folder: 'amigacd32', name: 'Amiga CD32', extensions: amiga },
  { folder: 'fbneo', name: 'Arcade (FBNeo)', extensions: 'zip 7z cue ccd chd' },
  { folder: 'mame2003/roms', name: 'Arcade (MAME 2003 Plus)', extensions: 'zip chd' },
  { folder: 'atari2600', name: 'Atari 2600', extensions: 'a26 bin mvz zip' },
  { folder: 'atari5200', name: 'Atari 5200', extensions: atari8 },
  { folder: 'atari800', name: 'Atari 8-bit', extensions: atari8 },
  { folder: 'atarilynx', name: 'Atari Lynx', extensions: 'lnx lyx bll o zip' },
  { folder: 'c64', name: 'Commodore 64', extensions: 'd64 t64 x64 p00 lnx lyx zip prg m3u' },
  { folder: 'prboom', name: 'Doom', extensions: 'wad' },
  { folder: 'gb', name: 'Game Boy / Color', extensions: 'zip gb gbc dmg' },
  { folder: 'gba', name: 'Game Boy Advance', extensions: 'gba zip' },
  { folder: 'gg', name: 'Game Gear', extensions: 'gg zip' },
  { folder: 'genesis', name: 'Genesis / Mega Drive', extensions: 'm3u mdx md smd gen sgd 68k bin zip' },
  { folder: 'sms', name: 'Master System / SG-1000', extensions: 'sms bms sg zip' },
  { folder: 'dos', name: 'MS-DOS', extensions: 'zip dosz exe com bat iso chd cue ins img ima vhd jrc m3u m3u8 conf' },
  { folder: 'msx', name: 'MSX (FBNeo)', extensions: 'zip' },
  { folder: 'msx2', name: 'MSX / MSX2 (blueMSX)', extensions: 'zip rom ri mx1 mx2 dsk col sg sc sf cas m3u' },
  { folder: 'fbneo/neocd', name: 'Neo Geo CD', extensions: 'cue ccd chd bin iso' },
  { folder: 'ngp', name: 'Neo Geo Pocket (FBNeo)', extensions: 'zip' },
  { folder: 'ngp-beetle', name: 'Neo Geo Pocket (Beetle)', extensions: 'zip ngp ngc ngpc npc' },
  { folder: 'nes', name: 'NES / Famicom', extensions: 'nes fds unf unif zip' },
  { folder: 'n64', name: 'Nintendo 64', extensions: 'zip n64 z64' },
  { folder: 'cannonball', name: 'OutRun (Cannonball)', extensions: 'game' },
  { folder: 'pce', name: 'PC Engine / TurboGrafx-16', extensions: 'zip pce' },
  { folder: 'pcecd', name: 'PC Engine CD', extensions: 'zip pce chd cue ccd toc m3u bin iso' },
  { folder: 'pcfx', name: 'PC-FX / SuperGrafx', extensions: 'zip pce sgx' },
  { folder: 'psx', name: 'PlayStation', extensions: 'iso chd bin cue m3u img mdf pbp cbn' },
  { folder: 'quake', name: 'Quake', extensions: 'pak' },
  { folder: 'scummvm', name: 'ScummVM', extensions: 'scummvm svm' },
  { folder: 'sega32x', name: 'Sega 32X', extensions: '32x zip' },
  { folder: 'megacd', name: 'Sega CD', extensions: 'm3u bin cue iso chd zip' },
  { folder: 'x68000', name: 'Sharp X68000', extensions: 'dim img d88 88d hdm dup 2hd xdf hdf cmd m3u' },
  { folder: 'snes', name: 'SNES / Super Famicom', extensions: 'zip sfc smc fig gd3 gd7 dx2 bsx swc' },
  { folder: 'virtualboy', name: 'Virtual Boy', extensions: 'zip vb vboy bin' },
  { folder: 'wonderswan', name: 'WonderSwan', extensions: 'zip ws wsc' },
  { folder: 'spectrum', name: 'ZX Spectrum (FBNeo)', extensions: 'zip' },
]

const rootKey = 'godsend-salvia-roms'
const pageSize = 200

function storedRoot(ip: string): string { try { return localStorage.getItem(`${rootKey}:${ip}`) || '' } catch { return '' } }
function rememberRoot(ip: string, path: string) { try { localStorage.setItem(`${rootKey}:${ip}`, path) } catch { /* Private window: asked for again next time. */ } }
function errorText(error: unknown): string { return error instanceof Error ? error.message : 'Unknown error' }
function joinPath(path: string, name: string): string { return `${path.replace(/\/+$/, '')}/${name}`.replace(/\/+/g, '/') }
function extensionOf(name: string): string { const dot = name.lastIndexOf('.'); return dot > 0 ? name.slice(dot + 1).toLowerCase() : '' }
function accepts(system: SalviaSystem, name: string): boolean { return system.extensions.split(' ').includes(extensionOf(name)) }
function bytes(value?: number): string {
  if (!value) return '—'
  const units = ['B', 'KB', 'MB', 'GB']; let n = value; let unit = 0
  while (n >= 1024 && unit < units.length - 1) { n /= 1024; unit += 1 }
  return `${n.toFixed(unit ? 1 : 0)} ${units[unit]}`
}
function validRoot(path: string): boolean { return /^\/[A-Za-z0-9]+(\/[^/\\]+)+$/.test(path) && path.split('/').every(part => part !== '.' && part !== '..') }
/** Names of other systems' folders that sit inside this one, e.g. neocd in fbneo. */
function nestedFolders(system: SalviaSystem): string[] {
  return system.folder === 'fbneo' ? ['neocd', 'megadrive'] : []
}

/** Look for <Salvia>/roms at the top of each drive and one level inside the usual app folders. */
async function findRoot(ip: string): Promise<string> {
  const list = async (path: string) => { try { return (await listFtp(ip, path)).entries.filter(entry => entry.type === 'dir') } catch { return [] } }
  for (const drive of await getDrives(ip)) {
    const base = `/${drive.replace(/:$/, '')}`
    const top = await list(base)
    const places = [{ path: base, entries: top }]
    for (const entry of top.filter(item => /^(apps?|emulators?|emus?|homebrew|games)$/i.test(item.name))) {
      const path = joinPath(base, entry.name)
      places.push({ path, entries: await list(path) })
    }
    for (const place of places) for (const entry of place.entries.filter(item => /salvia/i.test(item.name))) {
      const app = joinPath(place.path, entry.name)
      const roms = (await list(app)).find(item => item.name.toLowerCase() === 'roms')
      if (roms) return joinPath(app, roms.name)
    }
  }
  return ''
}

export function SalviaLibrary({ xboxIp }: { xboxIp: string }) {
  const { t } = useI18n()
  const [root, setRoot] = useState(() => storedRoot(xboxIp))
  const [rootDraft, setRootDraft] = useState(root)
  const [searching, setSearching] = useState(false)
  // Folder names as they are on the console, keyed by lower-case system folder.
  const [counts, setCounts] = useState<Record<string, number | null> | null>(null)
  const [selectedFolder, setSelectedFolder] = useState('')
  const [entries, setEntries] = useState<FtpEntry[]>([])
  const [filter, setFilter] = useState('')
  const [limit, setLimit] = useState(pageSize)
  const [selected, setSelected] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [jobs, setJobs] = useState<FtpJob[]>([])
  const fileInput = useRef<HTMLInputElement>(null)
  // Ignore answers for a system the user has already left.
  const loadId = useRef(0)

  const system = salviaSystems.find(item => item.folder === selectedFolder)
  const folderPath = system ? joinPath(root, system.folder) : ''

  const isGame = useCallback((item: SalviaSystem, entry: FtpEntry) => entry.type === 'dir' ? !nestedFolders(item).includes(entry.name.toLowerCase()) : accepts(item, entry.name), [])

  const loadCounts = useCallback(async (path: string) => {
    if (!xboxIp || !path) return
    setError('')
    try {
      const results = await ftpBatch(xboxIp, salviaSystems.map(item => ({ op: 'list', path: joinPath(path, item.folder) })))
      if (results.length && results.every(result => !result.ok)) await listFtp(xboxIp, path) // Tells "no folders yet" from "cannot reach it".
      setCounts(Object.fromEntries(salviaSystems.map((item, index) => {
        const result = results[index]
        if (!result?.ok) return [item.folder, null]
        const list = Array.isArray(result.data) ? result.data as FtpEntry[] : []
        return [item.folder, list.filter(entry => isGame(item, entry)).length]
      })))
    } catch (cause) { setCounts(null); setError(errorText(cause)) }
  }, [isGame, xboxIp])

  const detect = useCallback(async () => {
    setSearching(true); setError(''); setNotice('')
    try {
      const found = await findRoot(xboxIp)
      if (!found) { setError(t('salviaNotFound')); return }
      rememberRoot(xboxIp, found); setRoot(found); setRootDraft(found)
    } catch (cause) { setError(errorText(cause)) }
    finally { setSearching(false) }
  }, [t, xboxIp])

  const detected = useRef('')
  useEffect(() => {
    if (!xboxIp) return
    if (root) void loadCounts(root)
    else if (detected.current !== xboxIp) { detected.current = xboxIp; void detect() }
  }, [detect, loadCounts, root, xboxIp])

  const loadSystem = useCallback(async (folder: string) => {
    const id = ++loadId.current
    const item = salviaSystems.find(candidate => candidate.folder === folder)
    if (!item) return
    setBusy(true); setError(''); setSelected([])
    try {
      const list = (await listFtp(xboxIp, joinPath(root, folder))).entries.filter(entry => isGame(item, entry))
      if (id !== loadId.current) return
      setEntries(list.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })))
      setCounts(current => current && { ...current, [folder]: list.length })
    } catch (cause) { if (id === loadId.current) { setEntries([]); setError(errorText(cause)) } }
    finally { if (id === loadId.current) setBusy(false) }
  }, [isGame, root, xboxIp])

  function open(folder: string) {
    setSelectedFolder(folder); setEntries([]); setFilter(''); setLimit(pageSize); setNotice(''); setSelected([])
    if (counts?.[folder] === null) { loadId.current += 1; setBusy(false) } else void loadSystem(folder)
  }

  // Refresh the list when a transfer finishes, so new games appear by themselves.
  const running = useRef(0)
  useEffect(() => {
    if (!xboxIp) return
    const poll = async () => {
      try {
        const list = await getFtpJobs()
        const active = list.filter(job => !['Ready', 'Error'].includes(job.state)).length
        setJobs(list)
        if (running.current > active && selectedFolder) void loadSystem(selectedFolder)
        running.current = active
      } catch { /* The main panel shows server errors. */ }
    }
    void poll()
    const timer = window.setInterval(() => void poll(), 3000)
    return () => window.clearInterval(timer)
  }, [loadSystem, selectedFolder, xboxIp])

  function saveRoot() {
    const path = `/${rootDraft.trim().replace(/\\/g, '/').replace(/^\/+|\/+$/g, '').replace(/^([A-Za-z0-9]+):/, '$1')}`
    if (!validRoot(path)) { setError(t('salviaBadPath')); return }
    rememberRoot(xboxIp, path); setRootDraft(path); setSelectedFolder(''); setEntries([]); setCounts(null)
    if (path === root) void loadCounts(path); else setRoot(path)
  }

  async function perform(action: () => Promise<void>) {
    setBusy(true); setError(''); setNotice('')
    try { await action() } catch (cause) { setError(errorText(cause)) } finally { setBusy(false) }
  }

  function upload(input: HTMLInputElement) {
    if (!system) return
    const all = Array.from(input.files || [])
    input.value = ''
    const files = all.filter(file => accepts(system, file.name))
    const skipped = all.length - files.length
    if (!files.length) { if (all.length) setError(t('salviaWrongType', { system: system.name, extensions: system.extensions.split(' ').join(', ') })); return }
    const existing = new Set(entries.map(entry => entry.name.toLowerCase()))
    const replacing = files.filter(file => existing.has(file.name.toLowerCase())).length
    if (replacing && !window.confirm(t('salviaReplace', { count: replacing }))) return
    void perform(async () => {
      setNotice(t('uploadingFiles', { count: files.length }))
      if (counts?.[system.folder] === null) {
        let path = root
        for (const part of system.folder.split('/')) { path = joinPath(path, part); await mkdirFtp(xboxIp, path).catch(() => undefined) }
        setCounts(current => current && { ...current, [system.folder]: 0 })
      }
      await uploadBrowserFiles(xboxIp, folderPath, files)
      setNotice(`${t('localUploadComplete', { count: files.length })}${skipped ? ` ${t('salviaSkipped', { count: skipped })}` : ''}`)
    })
  }

  function remove(names: string[]) {
    if (!names.length || !window.confirm(names.length === 1 ? t('salviaConfirmDelete', { name: names[0] }) : t('salviaConfirmDeleteMany', { count: names.length }))) return
    void perform(async () => {
      let done = 0
      try { for (const name of names) { await deleteFtp(xboxIp, joinPath(folderPath, name)); done += 1 } }
      finally {
        const gone = new Set(names.slice(0, done))
        setEntries(current => current.filter(entry => !gone.has(entry.name))); setSelected([])
        setCounts(current => current && { ...current, [selectedFolder]: Math.max(0, (current[selectedFolder] || 0) - done) })
      }
      setNotice(t('salviaDeleted', { count: done }))
    })
  }

  function rename(entry: FtpEntry) {
    const name = window.prompt(t('rename'), entry.name)?.trim()
    if (!name || name === entry.name) return
    if (/[\\/:*?"<>|]/.test(name) || name === '.' || name === '..') { setError(t('salviaBadName')); return }
    if (entries.some(other => other !== entry && other.name.toLowerCase() === name.toLowerCase())) { setError(t('salviaNameTaken')); return }
    void perform(async () => {
      await renameFtp(xboxIp, joinPath(folderPath, entry.name), joinPath(folderPath, name))
      await loadSystem(selectedFolder)
    })
  }

  const matches = useMemo(() => { const words = filter.toLowerCase().split(/\s+/).filter(Boolean); return entries.filter(entry => words.every(word => entry.name.toLowerCase().includes(word))) }, [entries, filter])
  const visible = matches.slice(0, limit)
  const orderedSystems = counts ? [...salviaSystems].sort((a, b) => Number((counts[b.folder] || 0) > 0) - Number((counts[a.folder] || 0) > 0)) : salviaSystems
  const total = counts ? Object.values(counts).reduce<number>((sum, value) => sum + (value || 0), 0) : 0
  const activeJobs = jobs.filter(job => job.state !== 'Ready')

  return <div className="page-content tool-page">
    <div className="page-intro"><span className="eyebrow">XBOX / SALVIA</span><h1>{t('salviaLibrary')}</h1><p>{t('salviaDescription')}</p></div>
    {!xboxIp ? <div className="empty-state panel-message"><p>{t('xboxRequired')}</p></div> : <>
      <section className="tool-panel">
        <div className="tool-actions"><label className="compact-field grow"><span>{t('salviaRomsFolder')}</span><input value={rootDraft} onChange={event => setRootDraft(event.target.value)} onKeyDown={event => { if (event.key === 'Enter') saveRoot() }} placeholder="/Hdd1/Salvia/roms" /></label><button className="button secondary" disabled={searching || !rootDraft.trim()} onClick={saveRoot}>{t('salviaUseFolder')}</button><button className="button secondary" disabled={searching} onClick={() => void detect()}>{searching ? t('salviaSearching') : t('salviaFind')}</button></div>
        {error && <p className="inline-error" role="alert">{error}</p>}
        {notice && <p className="connection-message success" role="status">{notice}</p>}
      </section>
      {counts && <div className="salvia-layout">
        <section className="tool-panel salvia-systems"><p className="tool-hint">{t('salviaTotal', { count: total })}</p>
          <label className="salvia-picker"><span className="visually-hidden">{t('salviaSystem')}</span><select value={selectedFolder} onChange={event => open(event.target.value)}><option value="" disabled>{t('salviaPick')}</option>{orderedSystems.map(item => <option key={item.folder} value={item.folder}>{item.name} ({counts[item.folder] ?? 0})</option>)}</select></label>
          <div className="salvia-list">{orderedSystems.map(item => <button key={item.folder} className={item.folder === selectedFolder ? 'current' : ''} aria-current={item.folder === selectedFolder} onClick={() => open(item.folder)}><span>{item.name}</span><small>{counts[item.folder] ?? 0}</small></button>)}</div>
        </section>
        <section className="tool-panel">{!system ? <div className="empty-table">{t('salviaPick')}</div> : <>
          <div className="tool-toolbar"><h2>{system.name}</h2><div className="salvia-buttons"><button className="button secondary" disabled={busy || counts[system.folder] === null} onClick={() => void loadSystem(system.folder)}>{t('refresh')}</button><button className="button primary" disabled={busy} onClick={() => fileInput.current?.click()}>{t('salviaAdd')}</button><input ref={fileInput} type="file" multiple hidden onChange={event => upload(event.currentTarget)} /></div></div>
          <p className="tool-hint">{t('salviaAccepts', { extensions: system.extensions.split(' ').join(', ') })}</p>
          {entries.length > 0 && <div className="tool-actions"><label className="compact-field grow"><span>{t('salviaFilter')}</span><input type="search" value={filter} onChange={event => { setFilter(event.target.value); setLimit(pageSize); setSelected([]) }} /></label></div>}
          {selected.length > 0 && <div className="selection-bar"><span>{t('selectedItems', { count: selected.length })}</span><button className="text-button destructive" disabled={busy} onClick={() => remove(selected)}>{t('delete')}</button></div>}
          {!matches.length ? <div className="empty-table">{busy ? t('salviaLoading') : filter ? t('salviaNoMatch') : t('salviaEmpty')}</div> : <div className="file-table salvia-files" role="table">
            <div className="file-row file-head" role="row"><input type="checkbox" aria-label={t('selectAll')} checked={selected.length === matches.length} onChange={event => setSelected(event.target.checked ? matches.map(entry => entry.name) : [])} /><span>{t('name')} ({matches.length})</span><span>{t('size')}</span><span /></div>
            {visible.map(entry => <div className="file-row" role="row" key={entry.name}><input type="checkbox" checked={selected.includes(entry.name)} aria-label={entry.name} onChange={() => setSelected(current => current.includes(entry.name) ? current.filter(name => name !== entry.name) : [...current, entry.name])} /><span className="salvia-name" title={entry.name}>{entry.type === 'dir' ? '▸ ' : ''}{entry.name}</span><span>{entry.type === 'dir' ? t('folder') : bytes(entry.size)}</span><span className="salvia-buttons"><button className="text-button" disabled={busy} onClick={() => rename(entry)}>{t('rename')}</button><button className="text-button destructive" disabled={busy} onClick={() => remove([entry.name])}>{t('delete')}</button></span></div>)}
          </div>}
          {matches.length > limit && <div className="empty-table"><button className="button secondary" onClick={() => setLimit(value => value + pageSize)}>{t('salviaMore', { count: matches.length - limit })}</button></div>}
        </>}</section>
      </div>}
      {activeJobs.length > 0 && <section className="tool-panel transfer-panel"><div className="section-heading"><h2>{t('ftpTransfers')}</h2></div>{activeJobs.map(job => <div className="transfer-row" key={job.id}><span className={`status-dot ${job.state === 'Error' ? 'error' : 'processing'}`} /><strong>{job.name}</strong><span>{job.error || job.state}{job.progress !== undefined ? ` · ${job.progress}%` : ''}</span></div>)}</section>}
    </>}
  </div>
}
