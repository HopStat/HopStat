import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { runAppearanceBoot } from './appearance-boot'
import { cachedSiteSettings, saveAppearanceCache, THEME_STORAGE_KEY } from './appearance-cache'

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

describe('booting without a cache', () => {
  const brand = () => document.documentElement.style.getPropertyValue('--brand')
  const open = vi.fn()

  function serve(status: number, body: string) {
    vi.stubGlobal('XMLHttpRequest', class {
      status = status
      responseText = body
      open = open
      send() {}
    })
  }

  beforeEach(() => {
    open.mockClear()
    document.documentElement.removeAttribute('style')
    delete window.__HOPSTAT_BOOTSTRAP__
  })

  it('names an unnamed site in the cache but leaves the title alone', () => {
    window.__HOPSTAT_BOOTSTRAP__ = { header_color: '#112233' }
    runAppearanceBoot()
    expect(document.title).toBe('Server title')
    expect(cachedSiteSettings()).toMatchObject({ header_color: '#112233', site_name: 'Looking Glass' })
  })

  it.each([
    ['/', ['/api/v1/settings', '/api/v1/nodes']],
    ['/admin/nodes', []],
  ])('asks early for the data %s opens with', (path, expected) => {
    window.history.replaceState(null, '', path)
    document.head.replaceChildren()
    runAppearanceBoot()
    const links = [...document.head.querySelectorAll<HTMLLinkElement>('link[rel=preload]')]
    expect(links.map(link => link.getAttribute('href'))).toEqual(expected)
    window.history.replaceState(null, '', '/')
  })

  it('asks the server when the page carries no settings', () => {
    serve(200, JSON.stringify({ data: { header_color: '#445566', site_name: 'Remote LG', site_description: 'Text', logo_path: '/l.svg' } }))
    runAppearanceBoot()
    expect(open).toHaveBeenCalledWith('GET', '/api/v1/settings', false)
    expect(brand()).toBe('#445566')
    expect(document.title).toBe('Remote LG')
    expect(cachedSiteSettings()).toEqual({ header_color: '#445566', site_name: 'Remote LG', site_description: 'Text', logo_path: '/l.svg' })
  })

  it('uses the default name when the server has none', () => {
    serve(200, JSON.stringify({ data: { header_color: '#445566' } }))
    runAppearanceBoot()
    expect(cachedSiteSettings().site_name).toBe('Looking Glass')
  })

  it.each([
    ['an error', 500, '{}'],
    ['no connection', 0, ''],
    ['a page that is not JSON', 200, '<html>'],
    ['no data', 200, '{}'],
    ['no colour', 200, '{"data":{}}'],
  ])('keeps the stylesheet defaults on %s', (_case, status, body) => {
    serve(status, body)
    expect(() => runAppearanceBoot()).not.toThrow()
    expect(brand()).toBe('')
    expect(cachedSiteSettings()).toEqual({})
  })
})
