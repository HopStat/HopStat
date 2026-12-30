import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { NodesPage } from './nodes-page'
import { choose, field, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { Node } from '@/types/domain'

const istanbul: Node = {
  id: 1, name: 'Istanbul', description: 'Main router', type: 'standalone', city: 'Istanbul', country: 'TR',
  lat: 41.01, lon: 28.97, active: true, is_default: true, enabled_cmds: ['ping', 'ping', 'ssh'], address_family: 'ipv4',
  agent_url: '', agent_token: 'secret', bgp_config: null, created_at: '', updated_at: '',
}
// The server leaves out agent_token when none is set.
const berlin = {
  ...istanbul, id: 2, name: 'Berlin', description: '', type: 'lg_node', city: '', country: '', lat: null, lon: null,
  active: false, is_default: false, enabled_cmds: [], address_family: undefined, agent_url: 'http://b:9090', agent_token: undefined,
}

const alertMock = vi.fn()
const confirmMock = vi.fn(() => true)

async function renderPage(extra: Parameters<typeof mockApi>[0] = {}) {
  const api = mockApi({ 'GET /api/v1/admin/nodes': { data: [istanbul, berlin] }, ...extra })
  renderApp(<NodesPage />)
  await screen.findByText('Istanbul')
  return api
}

function rowButtons(name: string) {
  const [test, edit, remove, star] = within(screen.getByText(name).closest('tr')!).getAllByRole('button')
  return { test, edit, remove, star }
}

const save = () => fireEvent.click(screen.getByRole('button', { name: tr('admin.save') }))
const writes = (calls: MockCall[]) => calls.filter(c => c.method !== 'GET')

beforeEach(() => {
  alertMock.mockReset()
  confirmMock.mockReset().mockReturnValue(true)
  vi.stubGlobal('alert', alertMock)
  vi.stubGlobal('confirm', confirmMock)
})

describe('NodesPage', () => {
  it('lists nodes with their location, state and supported commands', async () => {
    await renderPage()
    const first = within(screen.getByText('Istanbul').closest('tr')!)
    expect(first.getByText('Istanbul, TR')).toBeTruthy()
    expect(first.getByText(tr('family.ipv4_only'))).toBeTruthy()
    expect(first.getByText(tr('admin.active'))).toBeTruthy()
    expect(first.getAllByText('ping')).toHaveLength(1)
    expect(first.queryByText('ssh')).toBeNull()
    expect(rowButtons('Istanbul').star).toHaveProperty('disabled', true)

    // No stored list means every command.
    const second = within(screen.getByText('Berlin').closest('tr')!)
    expect(second.getByText('bgp_route')).toBeTruthy()
    expect(second.getByText(tr('admin.inactive'))).toBeTruthy()
  })

  it('says why the list cannot be loaded', async () => {
    const { calls } = mockApi({ 'GET /api/v1/admin/nodes': jsonResponse({ error: 'boom' }, 500) })
    renderApp(<NodesPage />)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect((await screen.findByRole('alert')).textContent).toBe('boom')
    expect(screen.getAllByRole('row')).toHaveLength(1)
  })

  it('creates a standalone node with every field and reloads the list', async () => {
    const { calls } = await renderPage({ 'POST /api/v1/admin/nodes': jsonResponse({ data: berlin }, 201) })
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_node') }))

    type(field(tr('admin.name')), 'Paris')
    type(field(tr('admin.description')), 'Edge')
    type(field(tr('admin.city')), 'Paris')
    type(field(tr('admin.country')), 'FR')
    type(field(tr('admin.latitude')), '48,8566')
    type(field(tr('admin.longitude')), '2.3522')
    type(field(tr('admin.agent_token')), 'tok')
    fireEvent.click(screen.getByRole('switch'))
    choose(screen.getByLabelText(tr('admin.address_family')), tr('family.ipv6_only'))
    fireEvent.click(screen.getByLabelText(tr('cmd.ping')))
    fireEvent.click(screen.getByLabelText(tr('cmd.traceroute')))
    fireEvent.click(screen.getByLabelText(tr('cmd.ping')))
    save()

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(writes(calls)).toEqual([{
      method: 'POST', path: '/api/v1/admin/nodes', body: {
        name: 'Paris', description: 'Edge', type: 'standalone', city: 'Paris', country: 'FR', lat: 48.8566, lon: 2.3522,
        agent_url: '', agent_token: 'tok', active: false, enabled_cmds: ['bgp_route', 'ping'], address_family: 'ipv6',
      },
    }])
    expect(calls.filter(c => c.method === 'GET')).toHaveLength(2)
  })

  it.each(['admin.latitude', 'admin.longitude'] as const)('refuses text in %s instead of silently dropping it', async key => {
    const { calls } = await renderPage()
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_node') }))
    type(field(tr('admin.name')), 'Paris')
    type(field(tr(key)), '12abc')
    save()
    await waitFor(() => expect(alertMock).toHaveBeenCalledWith(tr('admin.invalid_coordinates')))
    expect(writes(calls)).toEqual([])
    expect(screen.getByRole('dialog')).toBeTruthy()
  })

  it('does not allow a node without commands', async () => {
    await renderPage()
    fireEvent.click(rowButtons('Istanbul').edit)
    fireEvent.click(screen.getByLabelText(tr('cmd.ping')))
    expect(screen.getByRole('button', { name: tr('admin.save') })).toHaveProperty('disabled', true)
  })

  it('edits a node, starting from its stored values', async () => {
    const { calls } = await renderPage({ 'PUT /api/v1/admin/nodes/1': { data: istanbul } })
    fireEvent.click(rowButtons('Istanbul').edit)
    expect(screen.getByRole('dialog', { name: tr('admin.edit_node') })).toBeTruthy()
    expect(field(tr('admin.latitude')).value).toBe('41.01')
    expect(field(tr('admin.agent_token')).value).toBe('secret')
    type(field(tr('admin.latitude')), '')
    type(field(tr('admin.longitude')), '')
    save()
    await waitFor(() => expect(writes(calls)).toHaveLength(1))
    expect(writes(calls)[0]).toMatchObject({
      method: 'PUT', path: '/api/v1/admin/nodes/1',
      body: { name: 'Istanbul', lat: null, lon: null, enabled_cmds: ['ping'], address_family: 'ipv4' },
    })
  })

  it('edits the agent URL and token of an LG node', async () => {
    const { calls } = await renderPage({ 'PUT /api/v1/admin/nodes/2': { data: berlin } })
    fireEvent.click(rowButtons('Berlin').edit)
    expect(field(tr('admin.latitude')).value).toBe('')
    expect(field(tr('admin.agent_token')).placeholder).toBe(tr('admin.agent_token_placeholder'))
    type(field(tr('admin.agent_url')), 'https://b')
    type(field(tr('admin.agent_token')), 'new')
    save()
    await waitFor(() => expect(writes(calls)).toHaveLength(1))
    expect(writes(calls)[0].body).toMatchObject({
      type: 'lg_node', agent_url: 'https://b', agent_token: 'new', address_family: 'dual',
      enabled_cmds: ['ping', 'traceroute', 'bgp_route'],
    })
  })

  it('switches the form when the type changes', async () => {
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_node') }))
    expect(screen.queryByText(tr('admin.agent_url'))).toBeNull()
    choose(field(tr('admin.type')), tr('admin.lg_node'))
    expect(screen.getByText(tr('admin.agent_url'))).toBeTruthy()
    expect(field(tr('admin.agent_token')).placeholder).toBe('')
  })

  it.each([
    ['the server message', () => jsonResponse({ error: 'invalid coordinates' }, 400), 'invalid coordinates'],
    ['a fallback', () => { throw 'offline' }, tr('admin.error')],
  ])('keeps the dialog open and shows %s when saving fails', async (_name, reply, message) => {
    await renderPage({ 'POST /api/v1/admin/nodes': reply })
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_node') }))
    type(field(tr('admin.name')), 'Paris')
    save()
    await waitFor(() => expect(alertMock).toHaveBeenCalledWith(message))
    expect(field(tr('admin.name')).value).toBe('Paris')
    await waitFor(() => expect(screen.getByRole('button', { name: tr('admin.save') })).toHaveProperty('disabled', false))
  })

  it.each(['Istanbul', 'Berlin'])('generates and copies a token for %s, clearing the notice after 2s', async name => {
    await renderPage()
    vi.useFakeTimers()
    const writeText = vi.fn(async () => {})
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } })
    fireEvent.click(rowButtons(name).edit)
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: tr('admin.agent_token_generate') })) })
    const token = field(tr('admin.agent_token')).value
    expect(token).toMatch(/^[0-9a-f]{32}$/)
    expect(writeText).toHaveBeenCalledWith(token)
    expect(screen.getByText(tr('admin.agent_token_copied'))).toBeTruthy()
    act(() => { vi.advanceTimersByTime(2000) })
    expect(screen.queryByText(tr('admin.agent_token_copied'))).toBeNull()
  })

  it('does not claim the token was copied when copying fails', async () => {
    await renderPage()
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async () => { throw new Error('denied') } } })
    document.execCommand = () => false
    fireEvent.click(rowButtons('Istanbul').edit)
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: tr('admin.agent_token_generate') })) })
    expect(field(tr('admin.agent_token')).value).toMatch(/^[0-9a-f]{32}$/)
    expect(screen.queryByText(tr('admin.agent_token_copied'))).toBeNull()
  })

  it('makes a node the default and reloads', async () => {
    const { calls } = await renderPage({ 'PATCH /api/v1/admin/nodes/2/default': { data: berlin } })
    fireEvent.click(rowButtons('Berlin').star)
    await waitFor(() => expect(calls.filter(c => c.method === 'GET')).toHaveLength(2))
    expect(writes(calls)).toEqual([{ method: 'PATCH', path: '/api/v1/admin/nodes/2/default', body: undefined }])
  })

  it('deletes a node only after confirmation', async () => {
    const { calls, routes } = await renderPage({ 'DELETE /api/v1/admin/nodes/2': { data: 'deleted' } })
    confirmMock.mockReturnValueOnce(false)
    fireEvent.click(rowButtons('Berlin').remove)
    expect(writes(calls)).toHaveLength(0)

    routes['GET /api/v1/admin/nodes'] = { data: [istanbul] }
    fireEvent.click(rowButtons('Berlin').remove)
    await waitFor(() => expect(screen.queryByText('Berlin')).toBeNull())
    expect(confirmMock).toHaveBeenLastCalledWith(tr('admin.delete_node_confirm'))
    expect(writes(calls)[0]).toMatchObject({ method: 'DELETE', path: '/api/v1/admin/nodes/2' })
  })

  it.each([
    ['remove', 'DELETE /api/v1/admin/nodes/2'],
    ['star', 'PATCH /api/v1/admin/nodes/2/default'],
  ] as const)('reports a failed %s action', async (button, route) => {
    const { routes } = await renderPage({ [route]: jsonResponse({ error: 'database is locked' }, 500) })
    fireEvent.click(rowButtons('Berlin')[button])
    await waitFor(() => expect(alertMock).toHaveBeenLastCalledWith('database is locked'))
    routes[route] = () => { throw 'offline' }
    fireEvent.click(rowButtons('Berlin')[button])
    await waitFor(() => expect(alertMock).toHaveBeenLastCalledWith(tr('admin.error')))
    expect(screen.getByText('Berlin')).toBeTruthy()
  })

  it.each([
    ['success', { data: { status: 'ok', message: 'connection successful', node_id: 1 } }, tr('admin.connection_ok')],
    ['an unreachable agent', { data: { status: 'error', message: 'timed out', node_id: 1 } }, `${tr('admin.connection_error')}: timed out`],
    ['a server error', jsonResponse({ error: 'failed to create driver' }, 500), 'failed to create driver'],
    ['an unknown failure', () => { throw 'offline' }, tr('admin.connection_error')],
  ])('reports %s from a connection test', async (_name, reply, message) => {
    await renderPage({ 'POST /api/v1/admin/nodes/1/test': reply })
    fireEvent.click(rowButtons('Istanbul').test)
    await waitFor(() => expect(alertMock).toHaveBeenCalledWith(message))
  })
})
