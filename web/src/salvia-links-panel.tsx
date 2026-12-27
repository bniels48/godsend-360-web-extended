import { useEffect, useState } from 'react'
import { getSalviaIa, getSalviaIaLinks, saveSalviaIaLinks } from './api'
import { useI18n } from './i18n'
import { salviaSystems } from './salvia'

function errorText(cause: unknown): string { return cause instanceof Error ? cause.message : String(cause) }
function linkCount(links: string): number { return links.split(/[\s,]+/).filter(Boolean).length }

/** Internet Archive links per Salvia system, separated by commas. */
export function SalviaLinksPanel() {
  const { t } = useI18n()
  const [saved, setSaved] = useState<Record<string, string>>({})
  const [folder, setFolder] = useState('snes')
  const [draft, setDraft] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [errors, setErrors] = useState<string[]>([])

  useEffect(() => {
    getSalviaIaLinks().then(links => {
      setSaved(links)
      const first = salviaSystems.find(item => links[item.folder])?.folder || 'snes'
      setFolder(first); setDraft(links[first] || '')
    }).catch(cause => setErrors([errorText(cause)]))
  }, [])

  function pick(next: string) { setFolder(next); setDraft(saved[next] || ''); setMessage(''); setErrors([]) }

  async function save() {
    setBusy(true); setMessage(''); setErrors([])
    try {
      const links = await saveSalviaIaLinks(folder, draft)
      setSaved(links); setDraft(links[folder] || '')
      if (!links[folder]) { setMessage(t('salviaLinksRemoved')); return }
      setMessage(t('salviaLinksReading'))
      // Reading an item takes seconds; stop watching after a minute.
      for (let attempt = 0; attempt < 30; attempt += 1) {
        const list = await getSalviaIa(folder)
        if (list.state === 'ready') { setMessage(t('salviaLinksFound', { count: list.games.length })); setErrors(list.errors || []); return }
        await new Promise(resolve => window.setTimeout(resolve, 2000))
      }
      setMessage(t('salviaLinksSlow'))
    } catch (cause) { setMessage(''); setErrors([errorText(cause)]) }
    finally { setBusy(false) }
  }

  const filled = salviaSystems.filter(item => saved[item.folder])
  return <section className="settings-panel salvia-links-panel">
    <div className="section-heading"><div><span className="eyebrow">SALVIA</span><h2>{t('salviaLinksTitle')}</h2></div></div>
    <p>{t('salviaLinksHint')}</p>
    <div className="salvia-links-form">
      <label className="field"><span>{t('salviaSystem')}</span><select value={folder} disabled={busy} onChange={event => pick(event.target.value)}>{salviaSystems.map(item => <option key={item.folder} value={item.folder}>{item.name}{saved[item.folder] ? ` (${linkCount(saved[item.folder])})` : ''}</option>)}</select></label>
      <label className="field"><span>{t('salviaLinksField')}</span><textarea rows={4} spellCheck={false} autoCapitalize="none" autoCorrect="off" value={draft} onChange={event => setDraft(event.target.value)} placeholder="https://archive.org/details/item-one, https://archive.org/details/item-two" /></label>
      <button className="button primary" disabled={busy || draft.trim() === (saved[folder] || '')} onClick={() => void save()}>{t('salviaLinksSave')}</button>
    </div>
    {errors.map(text => <p className="inline-error" role="alert" key={text}>{text}</p>)}
    {message && <p className="connection-message" role="status">{message}</p>}
    {filled.length > 0 && <p>{t('salviaLinksSaved')} {filled.map((item, position) => <span key={item.folder}>{position > 0 && ', '}<button className="text-button" onClick={() => pick(item.folder)}>{item.name} ({linkCount(saved[item.folder])})</button></span>)}</p>}
  </section>
}
