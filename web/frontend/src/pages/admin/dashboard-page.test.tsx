import { act, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DashboardPage } from './dashboard-page'
import { tr } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const GB = 1024 ** 3
const system = {
  cpu: { percent: 12.34, level: 'ok' }, memory: { percent: 75, level: 'warning' }, memory_used_bytes: 6 * GB,
  memory_total_bytes: 8 * GB, cpu_cores: 4, cpu_load_1: 0.5, cpu_available: true, collected_at: '',
}
const geoip = {
  configured: true, enabled: true, account_id: '1', license_key_set: true, update_interval: '72h', asn_last_download: '',
  city_last_download: '', last_download: '2026-01-02T03:04:05Z', asn_build_date: '', city_build_date: '', asn_loaded: true, city_loaded: true,
}
const query = {
  id: 1, created_at: '2026-01-02T03:04:05Z', source_ip: '192.0.2.10', command: 'ping', params: '1.1.1.1 · count 5',
  duration_ms: 42, success: true, node_name: 'Istanbul',
}
const STATUS = 'GET /api/v1/admin/system/status'

async function renderPage(extra: Parameters<typeof mockApi>[0] = {}) {
  const api = mockApi({
    [STATUS]: { data: system },
    'GET /api/v1/admin/nodes': { data: [{ id: 1, active: true }, { id: 2, active: true }, { id: 3, active: false }] },
    'GET /api/v1/admin/audit': { data: [query], meta: { total: 40, today: 7 } },
    'GET /api/v1/admin/geoip/status': { data: geoip },
    'GET /api/v1/admin/bgp-neighbors': { data: [{ status: 'established', prefixes_received: 1000 }, { status: 'established' }, { status: 'idle' }] },
    'GET /api/v1/admin/update/status': { data: { current: '1.0.0', latest: '1.0.0', update_available: false, release_url: '', self_update_enabled: false } },
    ...extra,
  })
  const view = renderApp(<DashboardPage />)
  await act(async () => {})
  return { ...api, ...view }
}

/** The card that links to a page; waits for nothing, so it also proves the card is absent. */
const card = (href: string) => document.querySelector<HTMLElement>(`a[href="${href}"]`)
const statusCalls = (calls: MockCall[]) => calls.filter(c => c.path === '/api/v1/admin/system/status').length
const row = (text: string) => within(screen.getByText(text).closest<HTMLElement>('.admin-dashboard-recent__row')!)

describe('DashboardPage', () => {
  it('shows placeholders until the data arrives', () => {
    mockApi({
      [STATUS]: () => new Promise<object>(() => {}), 'GET /api/v1/admin/nodes': () => new Promise<object>(() => {}),
      'GET /api/v1/admin/audit': {}, 'GET /api/v1/admin/geoip/status': {}, 'GET /api/v1/admin/bgp-neighbors': {},
    })
    renderApp(<DashboardPage />)
    expect(screen.queryByText(tr('admin.recent_queries'))).toBeNull()
  })

  it('sums up nodes, queries, sessions and databases', async () => {
    const { calls } = await renderPage()
    expect(card('/admin/nodes')!.textContent).toContain('2/3')
    expect(card('/admin/audit')!.textContent).toContain('7/40')
    expect(card('/admin/audit')!.textContent).toContain('7 today · 40 total')
    const bgp = card('/admin/bgp-neighbors')!
    expect(bgp.textContent).toContain('2/3')
    expect(bgp.textContent).toContain(`${(1000).toLocaleString()} routes received`)
    expect(bgp.innerHTML).toContain('text-warning-on-surface')
    const geo = card('/admin/geoip')!
    expect(geo.textContent).toContain(tr('admin.maxmind_active'))
    expect(geo.textContent).toContain('ASN ✓ · City ✓· 72h')
    expect(geo.textContent).toContain('2026')
    expect(calls.map(c => c.path)).toContain('/api/v1/admin/audit?limit=10')
  })

  it.each([
    [[{ status: 'established', prefixes_received: 5 }], 'text-success-on-surface', true],
    [[{ status: 'idle' }], 'text-muted-foreground', false],
  ])('colours the BGP card by how many sessions are up', async (data, className, routes) => {
    await renderPage({ 'GET /api/v1/admin/bgp-neighbors': { data } })
    const bgp = card('/admin/bgp-neighbors')!
    expect(bgp.querySelector('.admin-stat-card__icon')!.className).toContain(className)
    expect(bgp.textContent!.includes('routes received')).toBe(routes)
  })

  it.each([
    [{ last_download: '' }, tr('admin.maxmind_never')],
    [{ last_download: 'soon' }, 'soon'],
  ])('shows databases that are still pending', async (change, text) => {
    await renderPage({
      'GET /api/v1/admin/geoip/status': { data: { ...geoip, enabled: false, asn_loaded: false, city_loaded: false, update_interval: '', ...change } },
    })
    const geo = card('/admin/geoip')!
    expect(geo.textContent).toContain(tr('admin.maxmind_inactive'))
    expect(geo.textContent).toContain('ASN · · City ·')
    expect(geo.textContent).toContain(`${tr('admin.maxmind_last_download')}: ${text}`)
  })

  it('hides the optional cards when they do not apply', async () => {
    await renderPage({ 'GET /api/v1/admin/geoip/status': { data: { ...geoip, configured: false } }, 'GET /api/v1/admin/bgp-neighbors': { data: [] } })
    expect(card('/admin/geoip')).toBeNull()
    expect(card('/admin/bgp-neighbors')).toBeNull()
  })

  it('lists recent queries', async () => {
    await renderPage({
      'GET /api/v1/admin/audit': {
        data: [query, { ...query, id: 2, created_at: '', source_ip: '', node_name: '', params: 'example.com', duration_ms: 0, success: false }],
        meta: { total: 2, today: 2 },
      },
    })
    const first = row('1.1.1.1 · count 5')
    expect(first.getByText('Istanbul')).toBeTruthy()
    expect(first.getByText('192.0.2.10')).toBeTruthy()
    expect(first.getByText('42ms')).toBeTruthy()
    expect(first.getByText(tr('admin.ok'))).toBeTruthy()
    const second = row('example.com')
    expect(second.getAllByText('—')).toHaveLength(4)
    expect(second.getByText(tr('admin.error'))).toBeTruthy()
  })

  it.each([
    ['nodes', { 'GET /api/v1/admin/nodes': () => { throw new Error('offline') } }, '0/0', '7/40'],
    ['audit', { 'GET /api/v1/admin/audit': () => { throw new Error('offline') } }, '2/3', '0/0'],
    ['both optional', {
      'GET /api/v1/admin/geoip/status': jsonResponse({ error: 'boom' }, 500), 'GET /api/v1/admin/bgp-neighbors': jsonResponse({ error: 'boom' }, 500),
    }, '2/3', '7/40'],
  ])('keeps the other cards when the %s request fails', async (_name, failing, nodes, queries) => {
    await renderPage(failing)
    expect(card('/admin/nodes')!.textContent).toContain(nodes)
    expect(card('/admin/audit')!.textContent).toContain(queries)
  })

  it('says so when there are no queries', async () => {
    await renderPage({ 'GET /api/v1/admin/audit': { data: [], meta: { total: 0, today: 0 } } })
    expect(screen.getByText(tr('admin.no_queries'))).toBeTruthy()
  })
})

describe('system resources', () => {
  it('shows usage and level', async () => {
    await renderPage()
    expect(row(tr('admin.resource_cpu')).getByText('12.3%')).toBeTruthy()
    expect(row(tr('admin.resource_cpu')).getByText('4 cores · load 0.50')).toBeTruthy()
    expect(row(tr('admin.resource_cpu')).getByText(tr('admin.resource_level_ok'))).toBeTruthy()
    expect(row(tr('admin.resource_memory')).getByText('6.0/8.0 GB')).toBeTruthy()
    expect(row(tr('admin.resource_memory')).getByText(tr('admin.resource_level_warning'))).toBeTruthy()
  })

  it('marks an unavailable CPU reading and critical memory', async () => {
    await renderPage({ [STATUS]: { data: { ...system, cpu_available: false, memory: { percent: 95, level: 'critical' } } } })
    expect(row(tr('admin.resource_cpu')).getByText(tr('admin.resource_unavailable'))).toBeTruthy()
    expect(row(tr('admin.resource_memory')).getByText(tr('admin.resource_level_critical'))).toBeTruthy()
  })

  it('shows placeholders while the first reading is pending', async () => {
    await renderPage({ [STATUS]: () => new Promise<object>(() => {}) })
    expect(screen.getByText(tr('admin.system_resources'))).toBeTruthy()
    expect(screen.queryByText(tr('admin.resource_unavailable'))).toBeNull()
    expect(screen.queryByText(tr('admin.resource_cpu'))).toBeNull()
  })

  it('polls every 15s, recovers from a failure and stops after leaving', async () => {
    vi.useFakeTimers()
    const { calls, routes, unmount } = await renderPage({ [STATUS]: jsonResponse({ error: 'boom' }, 500) })
    expect(screen.getByText(tr('admin.resource_unavailable'))).toBeTruthy()
    routes[STATUS] = { data: system }
    await act(async () => { vi.advanceTimersByTime(15000) })
    expect(screen.getByText('12.3%')).toBeTruthy()

    // One answer and one failure still outstanding when the page goes away.
    let settle: Array<() => void> = []
    routes[STATUS] = () => new Promise<object>((resolve, reject) => { settle.push(settle.length ? () => reject(new Error('gone')) : () => resolve({ data: system })) })
    await act(async () => { vi.advanceTimersByTime(30000) })
    expect(settle).toHaveLength(2)
    unmount()
    await act(async () => { settle.forEach(fn => fn()); settle = [] })
    vi.advanceTimersByTime(60000)
    expect(statusCalls(calls)).toBe(4)
  })
})
