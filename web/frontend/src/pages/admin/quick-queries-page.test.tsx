import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { QuickQueriesPage } from './quick-queries-page'
import { choose, field, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const nodes = [{ id: 3, name: 'Istanbul', address_family: 'ipv4' }, { id: 4, name: 'Berlin', address_family: 'dual' }]
const cloudflare = { id: 1, command: 'ping', name: 'Cloudflare', target: '1.1.1.1', sort_order: 1, active: true }
const google = { id: 2, command: 'bgp_route', name: 'Google', target: '8.8.8.0/24', node_id: 3, sort_order: 2, active: false }

const alertMock = vi.fn()
const confirmMock = vi.fn(() => true)

async function renderPage(extra: Parameters<typeof mockApi>[0] = {}) {
  const api = mockApi({
    'GET /api/v1/admin/quick-queries': { data: [cloudflare, google] },
    'GET /api/v1/admin/nodes': { data: nodes },
    ...extra,
  })
  renderApp(<QuickQueriesPage />)
  await screen.findByText('Cloudflare')
  return api
}

const row = (name: string) => within(screen.getByText(name).closest('tr')!)
const saveButton = () => screen.getByRole('button', { name: tr('admin.save') })
const writes = (calls: MockCall[]) => calls.filter(c => c.method !== 'GET')

beforeEach(() => {
  alertMock.mockReset()
  confirmMock.mockReset().mockReturnValue(true)
  vi.stubGlobal('alert', alertMock)
  vi.stubGlobal('confirm', confirmMock)
})

describe('QuickQueriesPage', () => {
  it('lists queries with their type, node and target', async () => {
    await renderPage()
    expect(row('Cloudflare').getByText(tr('cmd.ping'))).toBeTruthy()
    expect(row('Cloudflare').getByText(tr('admin.quick_query_node_default'))).toBeTruthy()
    expect(row('Google').getByText('8.8.8.0/24')).toBeTruthy()
    expect(await row('Google').findByText('Istanbul')).toBeTruthy()
  })

  it('falls back to raw values for an unknown command or node', async () => {
    await renderPage({
      'GET /api/v1/admin/quick-queries': { data: [cloudflare, { ...google, command: 'whois' }] },
      'GET /api/v1/admin/nodes': jsonResponse({ error: 'boom' }, 500),
    })
    expect(row('Google').getByText('whois')).toBeTruthy()
    expect(row('Google').getByText('3')).toBeTruthy()
  })

  it('says why the list cannot be loaded', async () => {
    const { calls } = mockApi({
      'GET /api/v1/admin/quick-queries': jsonResponse({ error: 'boom' }, 500),
      'GET /api/v1/admin/nodes': { data: nodes },
    })
    renderApp(<QuickQueriesPage />)
    await waitFor(() => expect(calls).toHaveLength(2))
    expect((await screen.findByRole('alert')).textContent).toBe('boom')
    expect(screen.getAllByRole('row')).toHaveLength(1)
  })

  it('creates a query and reloads the list', async () => {
    const { calls } = await renderPage({ 'POST /api/v1/admin/quick-queries': jsonResponse({ data: google }, 201) })
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_quick_query') }))
    expect(saveButton()).toHaveProperty('disabled', true)
    type(field(tr('admin.quick_query_name')), 'Quad9')
    type(field(tr('admin.quick_query_target')), '  ')
    expect(saveButton()).toHaveProperty('disabled', true)
    type(field(tr('admin.quick_query_target')), '9.9.9.9')
    choose(field(tr('admin.quick_query_type')), tr('cmd.traceroute'))
    choose(field(tr('admin.quick_query_node')), 'Istanbul')
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('switch'))
    fireEvent.click(saveButton())
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(writes(calls)).toEqual([{
      method: 'POST', path: '/api/v1/admin/quick-queries',
      body: { command: 'traceroute', name: 'Quad9', target: '9.9.9.9', active: false, node_id: 3 },
    }])
    expect(calls.filter(c => c.path === '/api/v1/admin/quick-queries' && c.method === 'GET')).toHaveLength(2)
  })

  it.each([
    ['Cloudflare', 1, { command: 'ping', name: 'Renamed', target: '1.1.1.1', active: true, node_id: null }],
    ['Google', 2, { command: 'bgp_route', name: 'Renamed', target: '8.8.8.0/24', active: false, node_id: 3 }],
  ])('edits %s, keeping its other values', async (name, id, body) => {
    const { calls } = await renderPage({ [`PUT /api/v1/admin/quick-queries/${id}`]: { data: cloudflare } })
    fireEvent.click(row(name).getAllByRole('button')[0])
    expect(screen.getByRole('dialog', { name: tr('admin.edit_quick_query') })).toBeTruthy()
    type(field(tr('admin.quick_query_name')), 'Renamed')
    fireEvent.click(saveButton())
    await waitFor(() => expect(writes(calls)).toEqual([{ method: 'PUT', path: `/api/v1/admin/quick-queries/${id}`, body }]))
  })

  it('refuses a target the chosen node cannot reach, without a request', async () => {
    const { calls } = await renderPage()
    await row('Google').findByText('Istanbul')
    fireEvent.click(row('Google').getAllByRole('button')[0])
    type(field(tr('admin.quick_query_target')), '2001:db8::1')
    fireEvent.click(saveButton())
    expect(alertMock).toHaveBeenCalledWith(tr('error.ipv4_only'))
    expect(writes(calls)).toHaveLength(0)
    expect(screen.getByRole('dialog')).toBeTruthy()
  })

  it.each([
    ['the server message', () => jsonResponse({ error: 'invalid target' }, 400), 'invalid target'],
    ['a fallback', () => { throw 'offline' }, tr('admin.error')],
  ])('keeps the dialog open and shows %s when saving fails', async (_name, reply, message) => {
    await renderPage({ 'PUT /api/v1/admin/quick-queries/1': reply })
    fireEvent.click(row('Cloudflare').getAllByRole('button')[0])
    type(field(tr('admin.quick_query_target')), 'bad')
    fireEvent.click(saveButton())
    await waitFor(() => expect(alertMock).toHaveBeenCalledWith(message))
    expect(field(tr('admin.quick_query_target')).value).toBe('bad')
  })

  it('toggles a query and shows the reloaded state', async () => {
    const { calls, routes } = await renderPage({ 'PATCH /api/v1/admin/quick-queries/1/toggle': new Response(null, { status: 204 }) })
    routes['GET /api/v1/admin/quick-queries'] = { data: [{ ...cloudflare, active: false }, google] }
    fireEvent.click(row('Cloudflare').getByRole('switch', { name: tr('admin.active') }))
    await waitFor(() => expect(row('Cloudflare').getByRole('switch', { name: tr('admin.inactive') })).toBeTruthy())
    expect(writes(calls)).toHaveLength(1)
  })

  it('deletes a query only after confirmation', async () => {
    const { calls, routes } = await renderPage({ 'DELETE /api/v1/admin/quick-queries/2': { data: 'deleted' } })
    confirmMock.mockReturnValueOnce(false)
    fireEvent.click(row('Google').getAllByRole('button')[1])
    expect(writes(calls)).toHaveLength(0)
    routes['GET /api/v1/admin/quick-queries'] = { data: [cloudflare] }
    fireEvent.click(row('Google').getAllByRole('button')[1])
    await waitFor(() => expect(screen.queryByText('Google')).toBeNull())
    expect(writes(calls)).toHaveLength(1)
  })

  it.each([
    ['delete', 'DELETE /api/v1/admin/quick-queries/2', () => row('Google').getAllByRole('button')[1]],
    ['toggle', 'PATCH /api/v1/admin/quick-queries/2/toggle', () => row('Google').getByRole('switch')],
  ])('reports a failed %s', async (_name, route, control) => {
    const { routes } = await renderPage({ [route]: jsonResponse({ error: 'database is locked' }, 500) })
    fireEvent.click(control())
    await waitFor(() => expect(alertMock).toHaveBeenLastCalledWith('database is locked'))
    routes[route] = () => { throw 'offline' }
    fireEvent.click(control())
    await waitFor(() => expect(alertMock).toHaveBeenLastCalledWith(tr('admin.error')))
  })
})
