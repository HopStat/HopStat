/** Chrome/Edge/Samsung Internet only; not in the DOM typings. */
export interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

export type InstallMode = 'prompt' | 'ios' | 'none'

let deferred: BeforeInstallPromptEvent | null = null
let installed = false
const listeners = new Set<() => void>()

function notify() {
  listeners.forEach(fn => fn())
}

export function isStandalone(win: Window = window): boolean {
  const nav = win.navigator as Navigator & { standalone?: boolean }
  return nav.standalone === true || win.matchMedia?.('(display-mode: standalone)').matches === true
}

/**
 * iOS has no install API, so the button explains Share → Add to Home Screen instead.
 * iPadOS reports itself as a Mac; touch points tell it apart.
 */
export function isIOS(nav: Navigator = navigator): boolean {
  if (/iPad|iPhone|iPod/.test(nav.userAgent)) return true
  return /Macintosh/.test(nav.userAgent) && nav.maxTouchPoints > 1
}

export function installMode(win: Window = window): InstallMode {
  if (installed || isStandalone(win)) return 'none'
  if (deferred) return 'prompt'
  if (isIOS(win.navigator)) return 'ios'
  return 'none'
}

export function subscribeInstall(fn: () => void): () => void {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

/** Shows the browser's own install dialog; resolves true when the user accepted. */
export async function promptInstall(): Promise<boolean> {
  const event = deferred
  if (!event) return false
  deferred = null
  notify()
  await event.prompt()
  const { outcome } = await event.userChoice
  return outcome === 'accepted'
}

/**
 * Must run before React mounts: the browser fires beforeinstallprompt once, early, and a
 * button mounted later would never see it.
 */
export function initInstallPrompt(win: Window = window) {
  win.addEventListener('beforeinstallprompt', event => {
    event.preventDefault()
    deferred = event as BeforeInstallPromptEvent
    notify()
  })
  win.addEventListener('appinstalled', () => {
    installed = true
    deferred = null
    notify()
  })

  if (import.meta.env.PROD && 'serviceWorker' in win.navigator) {
    win.addEventListener('load', () => {
      win.navigator.serviceWorker.register('/sw.js').catch(() => {})
    })
  }
}
