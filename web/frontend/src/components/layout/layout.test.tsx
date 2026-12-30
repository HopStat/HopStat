import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import { Link, Route, Routes } from 'react-router-dom'
import { AdminLayout } from './admin-layout'
import { HopStatDocsLink } from './hopstat-docs-link'
import { PublicLayout } from './public-layout'
import { SiteFooter } from './site-footer'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const settle = () => act(async () => {})
const meta = (key: string) => document.head.querySelector(`meta[name="${key}"], meta[property="${key}"]`)?.getAttribute('content')
const jsonLd = () => JSON.parse(document.getElementById('hopstat-site-jsonld')?.textContent ?? 'null') as Record<string, unknown> | null

beforeEach(() => {
  document.head.innerHTML = '<title>Server title</title><link rel="icon" href="/favicon.svg">'
})

describe('PublicLayout', () => {
  async function setup(route: string, settings = {}) {
    mockApi({ 'GET /api/v1/communities': { data: [] }, 'GET /health': { version: '2.2.28' } })
    renderApp(
      <Routes>
        <Route element={<PublicLayout />}>
          <Route path="*" element={<nav><Link to="/">home</Link><Link to="/communities">list</Link><Link to="/ping/8.8.8.8">same</Link><Link to="/sofia/bgp/1.1.1.1">other</Link></nav>} />
        </Route>
      </Routes>,
      { route, settings: { site_name: 'Example LG', site_description: 'Diagnostics', ...settings } },
    )
    await settle()
  }
  const go = (name: string) => act(async () => { fireEvent.click(screen.getByRole('link', { name })) })

  it('describes the site on the home page', async () => {
    await setup('/', { logo_path: '/logo.png?v=2', header_color: '#112233' })
    const logo = 'http://localhost:3000/logo.png?v=2'
    expect(document.title).toBe('Example LG — Diagnostics')
    expect(meta('description')).toBe('Diagnostics')
    expect(meta('og:title')).toBe('Example LG')
    expect(meta('og:image')).toBe(logo)
    expect(meta('twitter:card')).toBe('summary')
    expect(meta('theme-color')).toBe('#112233')
    expect(document.querySelector<HTMLLinkElement>('link[rel="icon"]')!.href).toBe(logo)
    expect(document.querySelector<HTMLLinkElement>('link[rel="apple-touch-icon"]')!.href).toBe(logo)
    expect(jsonLd()).toMatchObject({ name: 'Example LG', description: 'Diagnostics', publisher: { logo: { url: logo } } })
  })

  it('falls back to a plain name and leaves the icons alone without a logo', async () => {
    await setup('/', { site_name: ' ', site_description: '', logo_path: '' })
    expect(document.title).toBe('Looking Glass')
    expect(meta('og:image')).toBeUndefined()
    expect(document.querySelector('link[rel="icon"]')!.getAttribute('href')).toBe('/favicon.svg')
    expect(jsonLd()).toMatchObject({ publisher: { name: 'Looking Glass' } })
    expect(jsonLd()).not.toHaveProperty('description')
  })

  it('does not use an SVG logo as the touch icon, which iOS ignores', async () => {
    await setup('/', { logo_path: '/logo.svg' })
    expect(document.querySelector('link[rel="apple-touch-icon"]')).toBeNull()
    expect(meta('og:image')).toBe('http://localhost:3000/logo.svg')
  })

  it('titles the communities page and drops the home page data', async () => {
    await setup('/')
    expect(jsonLd()).not.toBeNull()
    await go('list')
    expect(document.title).toBe('Communities | Example LG')
    expect(jsonLd()).toBeNull()
  })

  it('keeps the tags the server wrote for a query link while that query is shown', async () => {
    await setup('/sofia/ping/8.8.8.8')
    expect(document.title).toBe('Server title')
    expect(meta('og:title')).toBeUndefined()
    // The page rewrites the address to its short form once the query runs.
    await go('same')
    expect(document.title).toBe('Server title')
  })

  it('replaces them when another query is run from that page', async () => {
    await setup('/ping/8.8.8.8')
    await go('other')
    expect(document.title).toBe('Example LG — Diagnostics')
  })

  it('does not leave the communities title on a query run from there', async () => {
    await setup('/communities')
    await go('same')
    expect(document.title).toBe('Example LG — Diagnostics')
  })
})

describe('SiteFooter', () => {
  const links = () => screen.getAllByRole('link').map(l => l.textContent)

  it('links to what is configured', async () => {
    mockApi({ 'GET /api/v1/communities': { data: [{ id: 1 }] }, 'GET /health': { version: 'v2.0.0' } })
    renderApp(<SiteFooter />, { settings: { url_website: 'https://example.net', url_privacy: 'https://example.net/p', turnstile_site_key: 'k' } })
    await settle()
    expect(links()).toEqual(['Communities', 'Website', 'Privacy', 'Turnstile Privacy', 'HopStatv2.0.0'])
    expect(screen.getByRole('link', { name: 'Website' }).getAttribute('href')).toBe('https://example.net')
    expect(screen.getByRole('link', { name: 'Communities' }).getAttribute('href')).toBe('/communities')
  })

  it.each([
    ['there are none', { data: [] }],
    ['the list cannot be loaded', jsonResponse({ error: 'x' }, 500)],
  ])('offers no communities link when %s', async (_, reply) => {
    mockApi({ 'GET /api/v1/communities': reply, 'GET /health': { version: '' } })
    renderApp(<SiteFooter />)
    await settle()
    expect(links()).toEqual(['HopStat'])
  })
})

describe('HopStatDocsLink', () => {
  async function setup(reply: Parameters<typeof mockApi>[0][string], showLabel?: boolean) {
    mockApi({ 'GET /health': reply })
    renderApp(<HopStatDocsLink showLabel={showLabel} />)
    const busy = screen.getByRole('link').getAttribute('aria-busy')
    await settle()
    return { busy, link: screen.getByRole('link') }
  }

  it('shows the running version once it is known', async () => {
    const { busy, link } = await setup({ version: '2.2.28' }, true)
    expect(busy).toBe('true')
    expect(link.getAttribute('aria-busy')).toBe('false')
    expect(link.textContent).toBe('HopStatv2.2.28')
    expect(link.title).toBe('HopStat v2.2.28')
  })

  it.each([
    ['the server is unhealthy', jsonResponse({ version: '9' }, 503)],
    ['the version is not text', { version: 7 }],
    ['the request fails', () => { throw new Error('offline') }],
  ])('links to the documentation without a version when %s', async (_, reply) => {
    const { link } = await setup(reply, true)
    expect(link.textContent).toBe('HopStat')
    expect(link.title).toBe('HopStat Documentation')
    expect(link.getAttribute('aria-busy')).toBe('false')
  })
})

describe('AdminLayout', () => {
  async function setup(settings = {}) {
    mockApi({ 'GET /health': { version: '2.2.28' } })
    const logout = vi.fn(async () => {})
    const view = renderApp(
      <Routes><Route path="/admin" element={<AdminLayout />}><Route path="*" element={<p>page body</p>} /></Route></Routes>,
      { route: '/admin/nodes', settings, auth: { logout } },
    )
    await settle()
    const open = () => view.container.querySelector('.admin-sidebar--open') !== null
    const menu = () => fireEvent.click(view.container.querySelector('.admin-topbar button')!)
    return { ...view, logout, open, menu }
  }

  it('shows the page and marks its entry in the menu', async () => {
    const { container } = await setup({ site_name: 'Example LG', logo_path: '/logo.png' })
    expect(screen.getByText('page body')).toBeTruthy()
    expect([...container.querySelectorAll('.admin-nav-link--active')].map(a => a.getAttribute('href'))).toEqual(['/admin/nodes'])
    expect(screen.getByRole('img', { name: 'Example LG' }).getAttribute('src')).toBe('/logo.png')
  })

  it('has a name to show without settings', async () => {
    await setup({ site_name: '', logo_path: ' ' })
    expect(screen.getByText('Looking Glass')).toBeTruthy()
    expect(screen.queryByRole('img')).toBeNull()
  })

  it('opens the sidebar and closes it from the backdrop, the button and either kind of link', async () => {
    const { container, open, menu } = await setup()
    expect(open()).toBe(false)
    for (const selector of ['.fixed.inset-0', '.admin-sidebar__brand-close', '.admin-sidebar__brand-link', '.admin-nav-link']) {
      menu()
      expect(open()).toBe(true)
      fireEvent.click(container.querySelector(selector)!)
      expect(open()).toBe(false)
    }
    expect(container.querySelector('.fixed.inset-0')).toBeNull()
  })

  it('logs out and toggles the theme', async () => {
    const { container, logout } = await setup()
    fireEvent.click(screen.getByRole('button', { name: 'Logout' }))
    expect(logout).toHaveBeenCalledOnce()
    fireEvent.click(container.querySelector('.lucide-moon')!)
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    fireEvent.click(container.querySelector('.lucide-sun')!)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })
})
