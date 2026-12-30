import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CommunityRulesPage } from './community-rules-page'
import { choose, field, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const blackhole = {
  id: 1, community: '65000:666', severity: 'alert', message_i18n: 'Blackholed', scope: 'global', node_id: null,
  active: true, created_at: '', updated_at: '',
}
const local = { ...blackhole, id: 2, community: '65000:100', severity: 'success', message_i18n: 'Local', scope: 'node', node_id: 3, active: false }

const alertMock = vi.fn()
const confirmMock = vi.fn(() => true)

async function renderPage(extra: Parameters<typeof mockApi>[0] = {}) {
  const api = mockApi({
    'GET /api/v1/admin/community-rules': { data: [blackhole, local] },
    'GET /api/v1/admin/nodes': { data: [{ id: 3, name: 'Istanbul' }] },
    ...extra,
  })
  renderApp(<CommunityRulesPage />)
  await screen.findByText('65000:666')
  return api
}

const row = (community: string) => within(screen.getByText(community).closest('tr')!)
const save = () => fireEvent.click(screen.getByRole('button', { name: tr('admin.save') }))
const writes = (calls: MockCall[]) => calls.filter(c => c.method !== 'GET')

beforeEach(() => {
  alertMock.mockReset()
  confirmMock.mockReset().mockReturnValue(true)
  vi.stubGlobal('alert', alertMock)
  vi.stubGlobal('confirm', confirmMock)
})

describe('CommunityRulesPage', () => {
  it('lists rules with severity, message and state', async () => {
    await renderPage()
    expect(row('65000:666').getByText('ALERT')).toBeTruthy()
    expect(row('65000:666').getByText('Blackholed')).toBeTruthy()
    expect(row('65000:666').getByRole('switch', { name: tr('admin.active') })).toBeTruthy()
    expect(row('65000:100').getByRole('switch', { name: tr('admin.inactive') })).toBeTruthy()
  })

  it('says why the list cannot be loaded', async () => {
    const { calls } = mockApi({
      'GET /api/v1/admin/community-rules': jsonResponse({ error: 'boom' }, 500),
      'GET /api/v1/admin/nodes': jsonResponse({ error: 'boom' }, 500),
    })
    renderApp(<CommunityRulesPage />)
    await waitFor(() => expect(calls).toHaveLength(2))
    expect((await screen.findByRole('alert')).textContent).toBe('boom')
    expect(screen.getAllByRole('row')).toHaveLength(1)
  })

  it('creates a global rule, dropping spaces around the community', async () => {
    const { calls } = await renderPage({ 'POST /api/v1/admin/community-rules': jsonResponse({ data: blackhole }, 201) })
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_rule') }))
    type(field(tr('admin.community')), ' 65000:1 ')
    type(field(tr('admin.message')), 'Hello')
    choose(field(tr('admin.severity')), tr('admin.severity_warning'))
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('switch'))
    save()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(writes(calls)).toEqual([{
      method: 'POST', path: '/api/v1/admin/community-rules',
      body: { community: '65000:1', severity: 'warning', message_i18n: 'Hello', scope: 'global', node_id: null, active: false },
    }])
    expect(calls.filter(c => c.path === '/api/v1/admin/community-rules' && c.method === 'GET')).toHaveLength(2)
  })

  it('scopes a rule to a node, and back to all nodes', async () => {
    const { calls } = await renderPage({
      'PUT /api/v1/admin/community-rules/1': { data: blackhole },
      'PUT /api/v1/admin/community-rules/2': { data: local },
    })
    fireEvent.click(row('65000:666').getAllByRole('button')[0])
    choose(field(tr('query.node')), 'Istanbul')
    save()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    fireEvent.click(row('65000:100').getAllByRole('button')[0])
    expect(field(tr('query.node')).textContent).toBe('Istanbul')
    choose(field(tr('query.node')), tr('admin.bgp_lookup_all_nodes'))
    save()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(writes(calls)).toMatchObject([
      { method: 'PUT', path: '/api/v1/admin/community-rules/1', body: { community: '65000:666', severity: 'alert', scope: 'node', node_id: 3 } },
      { method: 'PUT', path: '/api/v1/admin/community-rules/2', body: { community: '65000:100', scope: 'global', node_id: null, active: false } },
    ])
  })

  it.each([
    ['the server message', () => jsonResponse({ error: 'community is required' }, 400), 'community is required'],
    ['a fallback', () => { throw 'offline' }, tr('admin.error')],
  ])('keeps the dialog open and shows %s when saving fails', async (_name, reply, message) => {
    await renderPage({ 'POST /api/v1/admin/community-rules': reply })
    fireEvent.click(screen.getByRole('button', { name: tr('admin.add_rule') }))
    type(field(tr('admin.message')), 'Kept')
    save()
    await waitFor(() => expect(alertMock).toHaveBeenCalledWith(message))
    expect(field(tr('admin.message')).value).toBe('Kept')
  })

  it('toggles a rule and shows the reloaded state', async () => {
    const { calls, routes } = await renderPage({ 'PATCH /api/v1/admin/community-rules/1/toggle': { data: 'toggled' } })
    routes['GET /api/v1/admin/community-rules'] = { data: [{ ...blackhole, active: false }, local] }
    fireEvent.click(row('65000:666').getByRole('switch'))
    await waitFor(() => expect(row('65000:666').getByRole('switch', { name: tr('admin.inactive') })).toBeTruthy())
    expect(writes(calls)).toHaveLength(1)
  })

  it('deletes a rule only after confirmation', async () => {
    const { calls, routes } = await renderPage({ 'DELETE /api/v1/admin/community-rules/2': { data: 'deleted' } })
    confirmMock.mockReturnValueOnce(false)
    fireEvent.click(row('65000:100').getAllByRole('button')[1])
    expect(writes(calls)).toHaveLength(0)
    routes['GET /api/v1/admin/community-rules'] = { data: [blackhole] }
    fireEvent.click(row('65000:100').getAllByRole('button')[1])
    await waitFor(() => expect(screen.queryByText('65000:100')).toBeNull())
    expect(writes(calls)).toHaveLength(1)
  })

  it.each([
    ['delete', 'DELETE /api/v1/admin/community-rules/2', () => row('65000:100').getAllByRole('button')[1]],
    ['toggle', 'PATCH /api/v1/admin/community-rules/2/toggle', () => row('65000:100').getByRole('switch')],
  ])('reports a failed %s', async (_name, route, control) => {
    const { routes } = await renderPage({ [route]: jsonResponse({ error: 'database is locked' }, 500) })
    fireEvent.click(control())
    await waitFor(() => expect(alertMock).toHaveBeenLastCalledWith('database is locked'))
    routes[route] = () => { throw 'offline' }
    fireEvent.click(control())
    await waitFor(() => expect(alertMock).toHaveBeenLastCalledWith(tr('admin.error')))
  })
})
