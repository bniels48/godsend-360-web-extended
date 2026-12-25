import { useEffect, useRef, useState } from 'react'
import { useI18n } from './i18n'

// Pull down from the top of any page to reload it. Installed as an iPhone web
// app there is no browser reload button, so this is the way to refresh.
const trigger = 64 // px the indicator travels before a release reloads
const maxPull = 110

/** True when the touch started inside something that can still scroll up. */
function insideScrolled(target: EventTarget | null): boolean {
  for (let node = target as HTMLElement | null; node && node !== document.body; node = node.parentElement) {
    if (node.scrollTop > 0) return true
    if (node instanceof HTMLInputElement || node instanceof HTMLTextAreaElement || node instanceof HTMLSelectElement) return true
  }
  return false
}

export function PullToRefresh() {
  const { t } = useI18n()
  const [pull, setPull] = useState(0)
  const [reloading, setReloading] = useState(false)
  const start = useRef<{ x: number; y: number } | null>(null)
  const distance = useRef(0)

  useEffect(() => {
    // The GODsend iOS app has its own native pull-to-reload.
    if (!('ontouchstart' in window) || /GODsendiOS\//.test(navigator.userAgent)) return
    const down = (event: TouchEvent) => {
      if (event.touches.length !== 1 || window.scrollY > 0 || insideScrolled(event.target) || document.querySelector('[role="dialog"]')) { start.current = null; return }
      start.current = { x: event.touches[0].clientX, y: event.touches[0].clientY }
      distance.current = 0
    }
    const move = (event: TouchEvent) => {
      if (!start.current) return
      const dy = event.touches[0].clientY - start.current.y
      const dx = Math.abs(event.touches[0].clientX - start.current.x)
      if (dy <= 0 || dx > dy || window.scrollY > 0) { if (distance.current) { distance.current = 0; setPull(0) } return }
      // Resist the further it goes, like iOS.
      distance.current = Math.min(maxPull, dy * 0.5)
      setPull(distance.current)
      if (event.cancelable) event.preventDefault()
    }
    const up = () => {
      if (start.current && distance.current >= trigger) { setReloading(true); window.location.reload() }
      else setPull(0)
      start.current = null; distance.current = 0
    }
    window.addEventListener('touchstart', down, { passive: true })
    window.addEventListener('touchmove', move, { passive: false })
    window.addEventListener('touchend', up)
    window.addEventListener('touchcancel', up)
    return () => {
      window.removeEventListener('touchstart', down)
      window.removeEventListener('touchmove', move)
      window.removeEventListener('touchend', up)
      window.removeEventListener('touchcancel', up)
    }
  }, [])

  if (!pull && !reloading) return null
  const ready = reloading || pull >= trigger
  return <div className="pull-refresh" style={{ transform: `translate(-50%, ${reloading ? 56 : pull * 0.7}px)` }} role="status" aria-live="polite">
    <span className={reloading ? 'pull-refresh-icon spinning' : 'pull-refresh-icon'} style={{ transform: reloading ? undefined : `rotate(${pull * 3}deg)` }} aria-hidden="true">↻</span>
    <span>{reloading ? t('pullReloading') : ready ? t('pullRelease') : t('pullToReload')}</span>
  </div>
}
