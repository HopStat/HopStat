import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { BGPNeighborsPage } from './bgp-neighbors-page'
import { choose, deferred, field, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const transit = {
  id: 1, node_id: 3, local_as: 65000, remote_as: 174, peering_ip: '10.0.0.2', neighbor_ip: '10.0.0.1',
  ipv6_peering_ip: '2001:db8::2', ipv6_neighbor_ip: '2001:db8::1', multihop: true, passive_mode: false,
  peer_type: 'external', default_route_as: 6453, status: 'established', prefixes_received: 950000, created_at: '', updated_at: '',
}
const reflector = {
  ...transit, id: 2, node_id: 9, remote_as: 65000, peering_ip: '', neighbor_ip: '', ipv6_peering_ip: '2001:db8::a',
  ipv6_neighbor_ip: '2001:db8::b', multihop: false, passive_mode: true, peer_type: 'internal', default_route_as: undefined,
  status: 'idle', prefixes_received: 0,
}
const config = { local_as: 65000, router_id: '10.0.0.2', listen_port: 179, add_path_receive: true, status: 'ready' }
const nodes = [{ id: 3, name: 'Istanbul' }, { id: 4, name: 'Berlin', is_default: true }]

const LIST = '/api/v1/admin/bgp-neighbors'
const alertText = () => screen.getByRole('alert').textContent
const confirmMock = vi.fn(() => true)

async function renderPage(extra: Parameters<typeof mockApi>[0] = {}, neighbors: object[] = [transit, reflector]) {
  const api = mockApi({
    [`GET ${LIST}`]: { data: neighbors },
    'GET /api/v1/admin/nodes': { data: nodes },
    'GET /api/v1/admin/bgp/config': { data: config },
    'GET /api/v1/admin/system/addresses': { data: { ipv4: [{ ip: '10.0.0.2', interface: 'eth0' }], ipv6: [{ ip: '2001:db8::2' }] } },
    [`GET ${LIST}/1/logs`]: { data: [] },
    [`GET ${LIST}/2/logs`]: { data: [] },
    ...extra,
  })
  const view = renderApp(<BGPNeighborsPage />)
  await act(async () => {})
  return { ...api, ...view }
}

const row = (as: string) => within(screen.getByRole('cell', { name: as }).closest('tr')!)
const act1 = async (button: HTMLElement) => { await act(async () => { fireEvent.click(button) }) }
const save = () => act1(screen.getByRole('button', { name: tr('admin.save') }))
const openAdd = () => act1(screen.getByRole('button', { name: tr('admin.bgp_add') }))
const writes = (calls: MockCall[]) => calls.filter(c => c.method !== 'GET')
const count = (calls: MockCall[], path: string) => calls.filter(c => c.method === 'GET' && c.path.split('?')[0] === path).length
const passiveSwitch = () => within(screen.getByRole('dialog')).getAllByRole('switch')[1]

beforeEach(() => {
  confirmMock.mockReset().mockReturnValue(true)
  vi.stubGlobal('confirm', confirmMock)
})

describe('BGPNeighborsPage list', () => {
  it('shows each neighbour with its session', async () => {
    await renderPage()
    expect(screen.getByText('65000', { selector: 'p span' })).toBeTruthy()
    expect(screen.getByText('10.0.0.2', { selector: 'p span' })).toBeTruthy()
    const external = row('174')
    expect(external.getByText('Istanbul')).toBeTruthy()
    expect(external.getByText('EBGP')).toBeTruthy()
    expect(external.getByText('EST').title).toBe(tr('admin.bgp_status_established'))
    expect(external.getByText((950000).toLocaleString())).toBeTruthy()
    expect(external.getByText('2001:db8::1')).toBeTruthy()
    expect(external.getByText(tr('admin.yes_short'))).toBeTruthy()
    expect(external.getByText('6453')).toBeTruthy()

    const internal = row('65000')
    expect(internal.getByText('9')).toBeTruthy()
    expect(internal.getByText('IBGP')).toBeTruthy()
    expect(internal.getByText('IDL')).toBeTruthy()
    expect(internal.getAllByText('—')).toHaveLength(2)
    expect(internal.getByText(tr('admin.no_short'))).toBeTruthy()
  })

  it('derives the peer type and shows unusual states as they are', async () => {
    await renderPage({}, [
      { ...transit, peer_type: undefined, status: 'clearing' },
      { ...reflector, peer_type: undefined, status: 'established', prefixes_received: undefined, peering_ip: '', ipv6_peering_ip: '' },
    ])
    expect(row('174').getByText('EBGP')).toBeTruthy()
    expect(row('174').getByText('CLE').title).toBe('clearing')
    expect(row('65000').getByText('IBGP')).toBeTruthy()
    expect(row('65000').getByText('0')).toBeTruthy()
    expect(row('65000').getAllByText('—')).toHaveLength(2)
  })

  it('shows a session the server has no state for exactly like an idle one', async () => {
    await renderPage({}, [{ ...transit, status: '' }, reflector])
    const unknown = row('174').getByText('IDL')
    expect(unknown.title).toBe(tr('admin.bgp_status_idle'))
    expect(unknown.className).toBe(row('65000').getByText('IDL').className)
  })

  it.each([
    [{ ...config, local_as: 0, router_id: '', status: 'not_configured' }, 'admin.bgp_local_as_missing'],
    [{ ...config, router_id: '', add_path_receive: false, status: 'restart_required' }, 'admin.bgp_local_as_restart'],
  ] as const)('warns when BGP is not running', async (data, key) => {
    await renderPage({ 'GET /api/v1/admin/bgp/config': { data } }, [])
    expect(screen.getByText(tr(key))).toBeTruthy()
    expect(screen.queryByText(/router-id/)).toBeNull()
    expect(screen.getByText(tr('admin.bgp_no_neighbors'))).toBeTruthy()
  })

  it('still renders when every request fails', async () => {
    const fail = jsonResponse({ error: 'boom' }, 500)
    await renderPage({
      [`GET ${LIST}`]: fail, 'GET /api/v1/admin/nodes': fail, 'GET /api/v1/admin/bgp/config': fail, 'GET /api/v1/admin/system/addresses': fail,
    })
    expect(screen.getByText(tr('admin.bgp_no_neighbors'))).toBeTruthy()
    expect(screen.getByRole('alert').textContent).toBe('boom')
    await openAdd()
    expect(field(tr('admin.bgp_node')).textContent).toBe(tr('admin.bgp_select_node'))
    await save()
    expect(alertText()).toBe(tr('admin.bgp_select_node'))
  })

  it('refreshes on demand and every 15s, and stops after leaving', async () => {
    vi.useFakeTimers()
    const { calls, unmount } = await renderPage()
    await act1(screen.getByRole('button', { name: tr('admin.bgp_refresh') }))
    expect(count(calls, LIST)).toBe(2)
    await act(async () => { vi.advanceTimersByTime(15000) })
    expect(count(calls, LIST)).toBe(3)
    unmount()
    vi.advanceTimersByTime(60000)
    expect(count(calls, LIST)).toBe(3)
  })

  it('deletes a neighbour only after confirmation', async () => {
    const { calls, routes } = await renderPage({ [`DELETE ${LIST}/1`]: { data: 'deleted' } })
    confirmMock.mockReturnValueOnce(false)
    await act1(row('174').getByTitle(tr('admin.delete')))
    expect(writes(calls)).toHaveLength(0)
    routes[`GET ${LIST}`] = { data: [reflector] }
    await act1(row('174').getByTitle(tr('admin.delete')))
    expect(writes(calls)).toMatchObject([{ method: 'DELETE', path: `${LIST}/1` }])
    expect(screen.queryByRole('cell', { name: '174' })).toBeNull()
  })

  it.each([
    ['admin.bgp_stop', `POST ${LIST}/1/stop`],
    ['admin.bgp_restart', `POST ${LIST}/1/restart`],
  ] as const)('%s asks first, then posts and reloads', async (title, route) => {
    const { calls } = await renderPage({ [route]: { data: { id: 1, action: 'x', status: 'idle' } } })
    confirmMock.mockReturnValueOnce(false)
    await act1(row('174').getByTitle(tr(title)))
    expect(writes(calls)).toHaveLength(0)
    await act1(row('174').getByTitle(tr(title)))
    expect(writes(calls).map(c => `${c.method} ${c.path}`)).toEqual([route])
    expect(count(calls, LIST)).toBe(2)
  })

  it.each([
    ['admin.delete', `DELETE ${LIST}/1`],
    ['admin.bgp_stop', `POST ${LIST}/1/stop`],
    ['admin.bgp_restart', `POST ${LIST}/1/restart`],
  ] as const)('shows why %s failed, and clears it on the next try', async (title, route) => {
    const { routes } = await renderPage({ [route]: jsonResponse({ error: 'neighbor 1 is not active' }, 400) })
    await act1(row('174').getByTitle(tr(title)))
    expect(alertText()).toBe('neighbor 1 is not active')
    routes[route] = () => { throw 'offline' }
    await act1(row('174').getByTitle(tr(title)))
    expect(alertText()).toBe(tr('admin.bgp_action_failed'))
    routes[route] = { data: 'ok' }
    await act1(row('174').getByTitle(tr(title)))
    expect(screen.queryByRole('alert')).toBeNull()
  })
})

describe('BGPNeighborsPage form', () => {
  it('validates before sending anything', async () => {
    const { calls } = await renderPage()
    await openAdd()
    expect(field(tr('admin.bgp_node')).textContent).toBe('Berlin')
    await save()
    expect(alertText()).toBe(tr('admin.bgp_as_required'))
    type(field(tr('admin.bgp_remote_as')), '174')
    await save()
    expect(alertText()).toBe(tr('admin.bgp_address_required'))
    expect(writes(calls)).toHaveLength(0)
  })

  it('creates a dual-stack neighbour', async () => {
    const { calls } = await renderPage({ [`POST ${LIST}`]: jsonResponse({ data: transit }, 201) })
    await openAdd()
    choose(field(tr('admin.bgp_node')), 'Istanbul')
    type(field(tr('admin.bgp_remote_as')), '174')
    type(field(tr('admin.default_route_as')), '6453')
    choose(field(tr('admin.bgp_peering_ip')), '10.0.0.2 · eth0')
    type(field(tr('admin.bgp_neighbor_ip')), ' 10.0.0.1 ')
    choose(field(tr('admin.bgp_peering_ip'), 1), '2001:db8::2')
    type(field(tr('admin.bgp_neighbor_ip'), 1), '2001:db8::1')
    fireEvent.click(within(screen.getByRole('dialog')).getAllByRole('switch')[0])
    await save()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(writes(calls)).toEqual([{
      method: 'POST', path: LIST, body: {
        node_id: 3, remote_as: 174, peering_ip: '10.0.0.2', neighbor_ip: '10.0.0.1', ipv6_peering_ip: '2001:db8::2',
        ipv6_neighbor_ip: '2001:db8::1', multihop: true, passive_mode: false, default_route_as: 6453,
      },
    }])
    expect(count(calls, LIST)).toBe(2)
  })

  it('suggests passive mode from the AS until the admin sets it', async () => {
    await renderPage()
    await openAdd()
    const state = () => passiveSwitch().getAttribute('aria-checked')
    expect(state()).toBe('true')
    type(field(tr('admin.bgp_remote_as')), '174')
    expect(state()).toBe('false')
    type(field(tr('admin.bgp_remote_as')), '65000')
    expect(state()).toBe('true')
    fireEvent.click(passiveSwitch())
    type(field(tr('admin.bgp_remote_as')), '650001')
    type(field(tr('admin.bgp_remote_as')), '65000')
    expect(state()).toBe('false')
  })

  it('uses the first node when none is the default', async () => {
    await renderPage({ 'GET /api/v1/admin/nodes': { data: [nodes[0]] } })
    await openAdd()
    expect(field(tr('admin.bgp_node')).textContent).toBe('Istanbul')
  })

  it.each([
    ['174', 1, { ...transit, node_id: 3 }],
    ['65000', 2, reflector],
  ])('edits AS%s from its stored values', async (as, id, neighbor) => {
    const { calls } = await renderPage({ [`PUT ${LIST}/${id}`]: { data: neighbor } })
    await act1(row(as).getByTitle(tr('admin.edit')))
    expect(screen.getByRole('dialog', { name: tr('admin.bgp_edit') })).toBeTruthy()
    await save()
    expect(writes(calls)).toEqual([{
      method: 'PUT', path: `${LIST}/${id}`, body: {
        node_id: neighbor.node_id, remote_as: neighbor.remote_as, peering_ip: neighbor.peering_ip, neighbor_ip: neighbor.neighbor_ip,
        ipv6_peering_ip: neighbor.ipv6_peering_ip, ipv6_neighbor_ip: neighbor.ipv6_neighbor_ip, multihop: neighbor.multihop,
        passive_mode: neighbor.passive_mode, default_route_as: neighbor.default_route_as ?? 0,
      },
    }])
  })

  it('keeps passive mode while editing, and fills in fields an older record lacks', async () => {
    await renderPage({}, [{ ...transit, passive_mode: undefined, ipv6_peering_ip: undefined, ipv6_neighbor_ip: undefined }])
    await act1(row('174').getByTitle(tr('admin.edit')))
    expect(passiveSwitch().getAttribute('aria-checked')).toBe('false')
    expect(field(tr('admin.bgp_neighbor_ip'), 1).value).toBe('')
    type(field(tr('admin.bgp_remote_as')), '65000')
    expect(passiveSwitch().getAttribute('aria-checked')).toBe('false')
  })

  it('keeps the form open with the reason when saving fails', async () => {
    const { routes } = await renderPage({ [`PUT ${LIST}/1`]: jsonResponse({ error: 'invalid neighbor_ip' }, 400) })
    await act1(row('174').getByTitle(tr('admin.edit')))
    type(field(tr('admin.bgp_neighbor_ip')), 'nonsense')
    await save()
    expect(alertText()).toBe('invalid neighbor_ip')
    expect(field(tr('admin.bgp_neighbor_ip')).value).toBe('nonsense')
    routes[`PUT ${LIST}/1`] = () => { throw 'offline' }
    await save()
    expect(alertText()).toBe(tr('admin.error'))
  })
})

describe('BGPNeighborsPage logs', () => {
  const logs = [
    { timestamp: '2026-01-02T03:04:05Z', level: 'error', message: 'hold timer expired', address: '10.0.0.1' },
    { timestamp: 'later', level: 'warn', message: 'retrying' },
    { timestamp: 'later', level: 'info', message: 'connected' },
  ]
  const openLogs = (as: string) => act1(row(as).getByTitle(tr('admin.bgp_logs')))
  const closeLogs = async () => { await act(async () => { fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' }) }) }

  it('shows the entries of a neighbour', async () => {
    const { calls } = await renderPage({ [`GET ${LIST}/1/logs`]: { data: logs } })
    await openLogs('174')
    const dialog = within(screen.getByRole('dialog'))
    expect(dialog.getByText('Istanbul · 10.0.0.1')).toBeTruthy()
    expect(dialog.getByText('ERROR').className).toContain('text-destructive')
    expect(dialog.getByText('WARN').className).toContain('text-warning')
    expect(dialog.getByText('INFO').className).toContain('text-muted')
    expect(dialog.getByText('(10.0.0.1)')).toBeTruthy()
    expect(dialog.getByText(new Date(logs[0].timestamp).toLocaleTimeString())).toBeTruthy()
    expect(dialog.getAllByText('later')).toHaveLength(2)
    expect(calls.at(-1)?.path).toBe(`${LIST}/1/logs?limit=200`)
  })

  it('polls every 2s while open only, without flashing the loading text', async () => {
    vi.useFakeTimers()
    const first = deferred<object>()
    const { calls, routes } = await renderPage({ [`GET ${LIST}/2/logs`]: () => first.promise })
    await openLogs('65000')
    expect(screen.getByText('9 · 2001:db8::b')).toBeTruthy()
    expect(screen.getByText(tr('admin.loading'))).toBeTruthy()
    await act(async () => { first.resolve({ data: [] }) })
    expect(screen.getByText(tr('admin.bgp_logs_empty'))).toBeTruthy()

    routes[`GET ${LIST}/2/logs`] = () => new Promise<object>(() => {})
    await act(async () => { vi.advanceTimersByTime(2000) })
    expect(count(calls, `${LIST}/2/logs`)).toBe(2)
    expect(screen.queryByText(tr('admin.loading'))).toBeNull()

    await closeLogs()
    await act(async () => { vi.advanceTimersByTime(10000) })
    expect(count(calls, `${LIST}/2/logs`)).toBe(2)
  })

  it('refreshes on demand and empties when the request fails', async () => {
    const { calls, routes } = await renderPage({ [`GET ${LIST}/1/logs`]: { data: logs } })
    await openLogs('174')
    routes[`GET ${LIST}/1/logs`] = jsonResponse({ error: 'bgp session manager is not available' }, 503)
    await act1(within(screen.getByRole('dialog')).getByRole('button', { name: tr('admin.bgp_refresh') }))
    expect(count(calls, `${LIST}/1/logs`)).toBe(2)
    expect(screen.getByText(tr('admin.bgp_logs_empty'))).toBeTruthy()
  })

  it('keeps showing the known entries when the same neighbour is reopened', async () => {
    const { routes } = await renderPage({ [`GET ${LIST}/1/logs`]: { data: logs } })
    await openLogs('174')
    await closeLogs()
    routes[`GET ${LIST}/1/logs`] = () => new Promise<object>(() => {})
    await openLogs('174')
    expect(screen.getByText('hold timer expired')).toBeTruthy()
  })

  it.each([
    ['a late answer', (d: ReturnType<typeof deferred<object>>) => d.resolve({ data: logs })],
    ['a late failure', (d: ReturnType<typeof deferred<object>>) => d.reject(new Error('gone'))],
  ])('ignores %s for the neighbour that was open before', async (_name, settle) => {
    const late = deferred<object>()
    await renderPage({
      [`GET ${LIST}/1/logs`]: () => late.promise,
      [`GET ${LIST}/2/logs`]: { data: [{ timestamp: 'now', level: 'info', message: 'second neighbour' }] },
    })
    await openLogs('174')
    await closeLogs()
    await openLogs('65000')
    await act(async () => { settle(late) })
    expect(screen.getByText('second neighbour')).toBeTruthy()
    expect(screen.queryByText('hold timer expired')).toBeNull()
  })

  it.each([
    ['admin.bgp_stop', 'stop'],
    ['admin.bgp_restart', 'restart'],
  ] as const)('%s from the dialog reloads the logs, or shows the error there', async (label, action) => {
    const route = `POST ${LIST}/1/${action}`
    const { calls, routes } = await renderPage({ [route]: { data: {} } })
    await openLogs('174')
    const button = () => within(screen.getByRole('dialog')).getByRole('button', { name: tr(label) })
    await act1(button())
    expect(count(calls, `${LIST}/1/logs`)).toBe(2)
    routes[route] = jsonResponse({ error: 'not active' }, 400)
    await act1(button())
    expect(within(screen.getByRole('dialog')).getByRole('alert').textContent).toBe('not active')
    expect(screen.getAllByText('not active')).toHaveLength(1)
  })

  it('does not reload logs of a neighbour left while its action was running', async () => {
    const pending = deferred<object>()
    const { calls } = await renderPage({ [`POST ${LIST}/1/stop`]: () => pending.promise })
    await openLogs('174')
    await act1(within(screen.getByRole('dialog')).getByRole('button', { name: tr('admin.bgp_stop') }))
    await closeLogs()
    await openLogs('65000')
    await act(async () => { pending.resolve({ data: {} }) })
    expect(count(calls, `${LIST}/1/logs`)).toBe(1)
  })
})

it('passes the nodes to the path lookup', async () => {
  await renderPage()
  await waitFor(() => expect(screen.getByLabelText(tr('admin.bgp_lookup_prefix'))).toBeTruthy())
  choose(field(tr('admin.bgp_lookup_node')), 'Istanbul')
  expect(field(tr('admin.bgp_lookup_node')).textContent).toBe('Istanbul')
})
