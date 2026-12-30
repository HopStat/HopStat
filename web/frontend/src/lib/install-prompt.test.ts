import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { initInstallPrompt, installMode, isIOS, isStandalone, promptInstall } from '@/lib/install-prompt'

function fakeWindow(opts: { ua: string; touch?: number; standalone?: boolean; displayStandalone?: boolean }) {
  const target = new EventTarget()
  return Object.assign(target, {
    navigator: { userAgent: opts.ua, maxTouchPoints: opts.touch ?? 0, standalone: opts.standalone },
    matchMedia: () => ({ matches: opts.displayStandalone ?? false }),
  }) as unknown as Window
}

const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148'
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15'
const ANDROID = 'Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/140 Mobile Safari/537.36'

describe('install prompt detection', () => {
  it('recognises iPhone and touch iPads, not desktop Macs', () => {
    expect(isIOS(fakeWindow({ ua: IPHONE }).navigator)).toBe(true)
    expect(isIOS(fakeWindow({ ua: MAC, touch: 5 }).navigator)).toBe(true)
    expect(isIOS(fakeWindow({ ua: MAC }).navigator)).toBe(false)
  })

  it('treats both standalone signals as installed', () => {
    expect(isStandalone(fakeWindow({ ua: IPHONE, standalone: true }))).toBe(true)
    expect(isStandalone(fakeWindow({ ua: ANDROID, displayStandalone: true }))).toBe(true)
    expect(isStandalone(fakeWindow({ ua: ANDROID }))).toBe(false)
  })

  it('offers instructions on iOS and nothing once installed', () => {
    expect(installMode(fakeWindow({ ua: IPHONE }))).toBe('ios')
    expect(installMode(fakeWindow({ ua: IPHONE, standalone: true }))).toBe('none')
    expect(installMode(fakeWindow({ ua: ANDROID }))).toBe('none')
  })

  it('keeps the browser prompt and uses it once', async () => {
    const win = fakeWindow({ ua: ANDROID })
    initInstallPrompt(win)
    const prompt = vi.fn().mockResolvedValue(undefined)
    const event = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
      prompt,
      userChoice: Promise.resolve({ outcome: 'accepted' as const }),
    })
    win.dispatchEvent(event)

    expect(event.defaultPrevented).toBe(true)
    expect(installMode(win)).toBe('prompt')
    await expect(promptInstall()).resolves.toBe(true)
    expect(prompt).toHaveBeenCalledOnce()
    expect(installMode(win)).toBe('none')
  })
})

describe('install lifecycle', () => {
  // The prompt lives in module state, so each test starts from a fresh copy.
  let lib: typeof import('@/lib/install-prompt')
  beforeEach(async () => {
    vi.resetModules()
    lib = await import('@/lib/install-prompt')
  })
  afterEach(() => { vi.unstubAllEnvs() })

  it('has nothing to show before the browser offers it', async () => {
    await expect(lib.promptInstall()).resolves.toBe(false)
  })

  it('tells subscribers when the app gets installed', () => {
    const win = fakeWindow({ ua: IPHONE })
    lib.initInstallPrompt(win)
    const listener = vi.fn()
    const stop = lib.subscribeInstall(listener)
    win.dispatchEvent(new Event('appinstalled'))
    expect(listener).toHaveBeenCalledOnce()
    expect(lib.installMode(win)).toBe('none')

    stop()
    win.dispatchEvent(new Event('appinstalled'))
    expect(listener).toHaveBeenCalledOnce()
  })

  it('registers the service worker in production only, and survives a refusal', async () => {
    const register = vi.fn().mockRejectedValue(new Error('blocked'))
    const withWorker = () => {
      const win = fakeWindow({ ua: ANDROID })
      Object.assign(win.navigator, { serviceWorker: { register } })
      lib.initInstallPrompt(win)
      win.dispatchEvent(new Event('load'))
    }
    withWorker()
    expect(register).not.toHaveBeenCalled()

    vi.stubEnv('PROD', true)
    withWorker()
    await Promise.resolve()
    expect(register).toHaveBeenCalledWith('/sw.js')

    const plain = fakeWindow({ ua: ANDROID })
    lib.initInstallPrompt(plain)
    expect(() => plain.dispatchEvent(new Event('load'))).not.toThrow()
    expect(register).toHaveBeenCalledOnce()
  })
})
