import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import App from './App'
import { AuthContext } from '@/contexts/auth-context'
import { I18nProvider } from '@/contexts/i18n-provider'
import { SettingsContext, settingsDefaults } from '@/contexts/settings-context'
import { ThemeProvider } from '@/contexts/theme-provider'
import { mockApi } from '@/test/mock-api'

// Which page a path leads to is the subject here, not the pages.
const page = vi.hoisted(() => (name: string) => () => ({ [name]: () => <p data-testid="page">{name}</p> }))
vi.mock('@/pages/public/query-page', page('QueryPage'))
vi.mock('@/pages/admin/login-page', page('LoginPage'))
vi.mock('@/pages/admin/dashboard-page', page('DashboardPage'))
vi.mock('@/pages/admin/nodes-page', page('NodesPage'))
vi.mock('@/pages/admin/audit-page', page('AuditPage'))
vi.mock('@/pages/admin/community-rules-page', page('CommunityRulesPage'))
vi.mock('@/pages/admin/quick-queries-page', page('QuickQueriesPage'))
vi.mock('@/pages/admin/bgp-neighbors-page', page('BGPNeighborsPage'))
vi.mock('@/pages/admin/settings-page', page('SettingsPage'))
vi.mock('@/pages/admin/geoip-lookup-page', page('GeoIPLookupPage'))

function Providers({ children, auth }: { children: ReactNode; auth: { isAuthenticated: boolean; ready: boolean } }) {
  return (
    <SettingsContext.Provider value={{ settings: settingsDefaults, loading: false, reload: () => {} }}>
      <ThemeProvider>
        <I18nProvider>
          <AuthContext.Provider value={{ login: async () => {}, logout: async () => {}, ...auth }}>{children}</AuthContext.Provider>
        </I18nProvider>
      </ThemeProvider>
    </SettingsContext.Provider>
  )
}

async function open(path: string, auth = { isAuthenticated: true, ready: true }) {
  mockApi({ 'GET /api/v1/communities': { data: [] }, 'GET /health': { version: '1' } })
  const view = render(<Providers auth={auth}><App /></Providers>)
  // The router is created with the module, so it learns of the path as it does of the Back button.
  await act(async () => {
    window.history.pushState(null, '', path)
    window.dispatchEvent(new PopStateEvent('popstate'))
  })
  return view
}

const shown = () => screen.queryByTestId('page')?.textContent

afterEach(() => window.history.replaceState(null, '', '/'))

describe('App routes', () => {
  it.each([
    ['/', 'QueryPage'],
    ['/communities', 'QueryPage'],
    ['/bgp/1.1.1.0/24', 'QueryPage'],
    ['/sofia/ping/8.8.8.8', 'QueryPage'],
    ['/admin/login', 'LoginPage'],
    ['/admin', 'DashboardPage'],
    ['/admin/nodes', 'NodesPage'],
    ['/admin/audit', 'AuditPage'],
    ['/admin/community-rules', 'CommunityRulesPage'],
    ['/admin/quick-queries', 'QuickQueriesPage'],
    ['/admin/bgp-neighbors', 'BGPNeighborsPage'],
    ['/admin/geoip', 'GeoIPLookupPage'],
    ['/admin/settings', 'SettingsPage'],
  ])('%s opens %s', async (path, name) => {
    await open(path)
    // The admin pages are a separate bundle, so they appear a moment later.
    await waitFor(() => expect(shown()).toBe(name))
  })

  it('shows the not-found page for an unknown path', async () => {
    await open('/foo/bar')
    expect(shown()).toBeUndefined()
    expect(screen.getByText('Page not found')).toBeTruthy()
  })

  it('sends a visitor without a session to the login page', async () => {
    await open('/admin/nodes', { isAuthenticated: false, ready: true })
    expect(shown()).toBe('LoginPage')
    expect(window.location.pathname).toBe('/admin/login')
  })

  it('waits for the session check before deciding', async () => {
    const { container } = await open('/admin/nodes', { isAuthenticated: false, ready: false })
    expect(container.innerHTML).toBe('')
    expect(window.location.pathname).toBe('/admin/nodes')
  })
})
