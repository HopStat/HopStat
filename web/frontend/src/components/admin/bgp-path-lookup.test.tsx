import { act, fireEvent, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BGPPathLookup } from './bgp-path-lookup'
import { choose, deferred, field, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { Node } from '@/types/domain'

const PATHS = 'GET /api/v1/admin/bgp/paths'
const best = {
  prefix: '8.8.8.0/24', neighbor_ip: '10.0.0.1', node_name: 'Istanbul', identifier: 7, source_asn: 174, best: true, age: '1h',
  next_hop: '10.0.0.9', as_path: '174 15169', origin: 'IGP', local_pref: '200', med: '10', attributes: ['origin: igp', 'med: 10'],
}
const bare = {
  ...best, node_name: undefined, identifier: 0, best: false, next_hop: '', as_path: '', origin: '', local_pref: '', med: '', attributes: [],
}

const setup = () => renderApp(<BGPPathLookup nodes={[{ id: 3, name: 'Istanbul' } as Node]} />)
const submitButton = () => screen.getByRole('button', { name: tr('admin.bgp_lookup_run') })
async function lookup(prefix: string) {
  type(screen.getByLabelText(tr('admin.bgp_lookup_prefix')), prefix)
  await act(async () => { fireEvent.click(submitButton()) })
}

describe('BGPPathLookup', () => {
  it('shows every attribute of the paths across all nodes', async () => {
    const { calls } = mockApi({ [PATHS]: { data: [best, bare] } })
    const { container } = setup()
    await lookup(' 8.8.8.0/24 ')
    expect(calls.map(c => c.path)).toEqual(['/api/v1/admin/bgp/paths?prefix=8.8.8.0%2F24'])
    const [first, second] = [...container.querySelectorAll('.rounded-lg.border.p-3')].map(el => el.textContent)
    for (const text of ['path-id: 7', 'from: Istanbul', tr('result.best'), 'AS path: 174 15169', 'next hop: 10.0.0.9', 'local pref: 200', 'MED: 10', 'origin: igp\nmed: 10']) {
      expect(first).toContain(text)
    }
    expect(second).toContain('from: 10.0.0.1')
    expect(second).toContain('AS path: —next hop: —origin: —local pref: —MED: —')
    expect(second).not.toContain(tr('result.best'))
  })

  it('limits the lookup to one node', async () => {
    const { calls } = mockApi({ [PATHS]: { data: [{ ...best, neighbor_ip: '' }] } })
    setup()
    choose(field(tr('admin.bgp_lookup_node')), 'Istanbul')
    await lookup('8.8.8.8')
    expect(calls[0].path).toBe('/api/v1/admin/bgp/paths?prefix=8.8.8.8&node_id=3')
    expect(screen.getByText('neighbor: —')).toBeTruthy()
  })

  it('says so when there is no path', async () => {
    mockApi({ [PATHS]: { data: [] } })
    setup()
    await lookup('192.0.2.0/24')
    expect(screen.getByText(tr('admin.bgp_lookup_empty'))).toBeTruthy()
  })

  it('replaces the old paths with the error of a failed lookup', async () => {
    const { routes } = mockApi({ [PATHS]: { data: [best] } })
    setup()
    await lookup('8.8.8.0/24')
    routes[PATHS] = jsonResponse({ error: 'bgp is not configured' }, 503)
    await lookup('8.8.8.0/24')
    expect(screen.getByRole('alert').textContent).toBe('bgp is not configured')
    expect(screen.queryByText('path-id: 7')).toBeNull()
    routes[PATHS] = () => { throw new TypeError('Failed to fetch') }
    await lookup('8.8.8.0/24')
    expect(screen.getByRole('alert').textContent).toBe('Failed to fetch')
    routes[PATHS] = () => { throw 'offline' }
    await lookup('8.8.8.0/24')
    expect(screen.getByRole('alert').textContent).toBe('offline')
    routes[PATHS] = { data: [best] }
    await lookup('8.8.8.0/24')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('sends nothing for an empty prefix or while a lookup runs', async () => {
    const pending = deferred<object>()
    const { calls } = mockApi({ [PATHS]: () => pending.promise })
    const { container } = setup()
    expect(submitButton()).toHaveProperty('disabled', true)
    fireEvent.submit(container.querySelector('form')!)
    expect(calls).toHaveLength(0)
    await lookup('8.8.8.8')
    expect(submitButton()).toHaveProperty('disabled', true)
    fireEvent.submit(container.querySelector('form')!)
    expect(calls).toHaveLength(1)
    await act(async () => { pending.resolve({ data: [] }) })
    expect(submitButton()).toHaveProperty('disabled', false)
  })
})
