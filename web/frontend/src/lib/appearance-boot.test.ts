import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { runAppearanceBoot } from './appearance-boot'
import { saveAppearanceCache, THEME_STORAGE_KEY } from './appearance-cache'

beforeEach(() => {
  localStorage.clear()
  localStorage.setItem(THEME_STORAGE_KEY, 'light')
  document.title = 'Server title'
  window.__HOPSTAT_BOOTSTRAP__ = { header_color: '#1e293b', site_name: 'Example LG' }
})

afterEach(() => {
  delete window.__HOPSTAT_BOOTSTRAP__
  window.history.replaceState(null, '', '/')
})

describe('runAppearanceBoot', () => {
  it('sets the site name as the title on the home page', () => {
    runAppearanceBoot()
    expect(document.title).toBe('Example LG')
  })

  it('keeps the server title of a shared query link', () => {
    window.history.replaceState(null, '', '/bgp/1.1.1.0/24')
    runAppearanceBoot()
    expect(document.title).toBe('Server title')
  })

  it('keeps the shared query title when booting from the cache', () => {
    saveAppearanceCache({ header_color: '#1e293b', site_name: 'Example LG' }, 'light')
    window.history.replaceState(null, '', '/sofia/ping/8.8.8.8')
    runAppearanceBoot()
    expect(document.title).toBe('Server title')
  })
})
