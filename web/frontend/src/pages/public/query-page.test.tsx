import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { QueryPage } from './query-page'
import { listQueryHistory } from '@/lib/query-history-db'
import { mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { Node } from '@/types/domain'

vi.mock('@/lib/query-history-db', async importOriginal => ({
  ...await importOriginal<typeof import('@/lib/query-history-db')>(),
  listQueryHistory: vi.fn(async () => []),
}))

// The result view has its own tests; here only what the page hands it matters.
vi.mock('@/components/results/result-container', () => ({
  ResultContainer: (props: {
    queryId: string
    command: string
    shareUrl: string
    historyContext: { target: string; nodeId: number; nodeName: string }
    onNodeSelect: (id: number) => void
    onHistorySaved: () => void
  }) => (
    <div data-testid="result">
      <output>{[props.queryId, props.command, props.historyContext.target, props.historyContext.nodeName, props.shareUrl].join(' ')}</output>
      <button onClick={() => props.onNodeSelect(1)}>map 1</button>
      <button onClick={() => props.onNodeSelect(2)}>map 2</button>
      <button onClick={props.onHistorySaved}>saved</button>
    </div>
  ),
}))

const nodes = [
  { id: 1, name: 'Istanbul', is_default: true, enabled_cmds: [] },
  { id: 2, name: 'Sofia', enabled_cmds: [] },
] as unknown as Node[]

function Location() {
  const navigate = useNavigate()
  return <><p data-testid="path">{useLocation().pathname}</p><Link to="/communities">open communities</Link><button onClick={() => navigate(-1)}>browser back</button></>
}

async function setup(route = '/', settings = {}) {
  // The page reads a shared link off the real address once; the router supplies the rest.
  window.history.replaceState(null, '', route)
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  let id = 0
  const mock = mockApi({
    'GET /api/v1/nodes': { data: nodes },
    'GET /api/v1/myip': { data: { ip: '192.0.2.9' } },
    'GET /api/v1/communities': { data: [] },
    'GET /api/v1/quick-queries': {
      data: [{ id: 1, command: 'ping', target: '9.9.9.9', name: 'Quad9', node_id: 2 }, { id: 2, command: 'bgp_route', target: '1.1.1.0/24', name: 'CF' }],
    },
    'POST /api/v1/query': () => ({ data: { query_id: `q${++id}` } }),
  })
  renderApp(<><QueryPage /><Location /></>, { route, settings })
  await act(async () => {})
  return { posts: () => mock.calls.filter(c => c.method === 'POST').map(c => c.body) }
}

const path = () => screen.getByTestId('path').textContent
const result = () => screen.queryByTestId('result')?.querySelector('output')?.textContent
const click = (el: Element) => act(async () => { fireEvent.click(el) })
const card = (name: RegExp) => screen.getByRole('button', { name })

afterEach(() => window.history.replaceState(null, '', '/'))

describe('QueryPage', () => {
  it('runs a quick query on its node and puts a shareable address in the bar', async () => {
    const { posts } = await setup()
    await click(card(/Quad9/))
    expect(posts()).toMatchObject([{ node_id: 2, command: 'ping', target: '9.9.9.9' }])
    expect(path()).toBe('/sofia/ping/9.9.9.9')
    expect(result()).toBe('q1 ping 9.9.9.9 Sofia http://localhost:3000/sofia/ping/9.9.9.9')
    expect(screen.queryByText('Quad9')).toBeNull()
  })

  it('runs a quick query without a node on the default one', async () => {
    const { posts } = await setup()
    await click(card(/CF/))
    expect(posts()).toMatchObject([{ node_id: 1, command: 'bgp_route' }])
    expect(path()).toBe('/bgp/1.1.1.0/24')
  })

  it('asks the same from another node on the map, but not from the one shown', async () => {
    const { posts } = await setup()
    await click(card(/CF/))
    await click(screen.getByText('map 1'))
    expect(posts()).toHaveLength(1)
    await click(screen.getByText('map 2'))
    expect(posts()[1]).toMatchObject({ node_id: 2, command: 'bgp_route', target: '1.1.1.0/24' })
    expect(result()).toContain('q2')
  })

  it('reloads the history when a result is saved', async () => {
    await setup()
    await click(card(/CF/))
    vi.mocked(listQueryHistory).mockClear()
    await click(screen.getByText('saved'))
    expect(listQueryHistory).toHaveBeenCalledOnce()
  })

  it('traces to the visitor from the header', async () => {
    const { posts } = await setup()
    await click(screen.getAllByRole('button', { name: '192.0.2.9' })[0])
    expect(posts()).toMatchObject([{ command: 'traceroute', target: '192.0.2.9' }])
  })

  it('runs a shared link once', async () => {
    const { posts } = await setup('/sofia/bgp/1.1.1.0/24')
    expect(posts()).toMatchObject([{ node_id: 2, command: 'bgp_route', target: '1.1.1.0/24' }])
    expect(result()).toContain('q1')
    expect(path()).toBe('/sofia/bgp/1.1.1.0/24')
  })

  it('returns home from a query address without a target', async () => {
    const { posts } = await setup('/bgp/')
    expect(path()).toBe('/')
    expect(posts()).toEqual([])
    expect(card(/CF/)).toBeTruthy()
  })

  it('drops the result on the way home', async () => {
    await setup('/', { site_name: '' })
    await click(card(/CF/))
    await click(screen.getByRole('button', { name: 'Looking Glass' }))
    expect(path()).toBe('/')
    expect(result()).toBeUndefined()
    expect(card(/CF/)).toBeTruthy()
    expect(window.scrollTo).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' })
  })

  it('replaces a result with the communities and does not bring it back', async () => {
    await setup()
    await click(card(/CF/))
    await click(screen.getByText('open communities'))
    expect(result()).toBeUndefined()
    expect(screen.getByText('No communities configured yet.')).toBeTruthy()
    await click(screen.getByRole('button', { name: 'Back to query' }))
    expect(path()).toBe('/')
    expect(result()).toBeUndefined()
    expect(card(/CF/)).toBeTruthy()
  })

  it('shows the result again when the browser goes back to it', async () => {
    const { posts } = await setup()
    await click(card(/Quad9/))
    await click(screen.getByText('open communities'))
    await click(screen.getByText('browser back'))
    expect(path()).toBe('/sofia/ping/9.9.9.9')
    expect(result()).toContain('q1 ping 9.9.9.9 Sofia')
    expect(posts()).toHaveLength(1)
  })

  it('goes back to the result the address names, not the latest one', async () => {
    await setup()
    await click(card(/Quad9/))
    await click(screen.getByText('open communities'))
    await click(screen.getAllByRole('button', { name: '192.0.2.9' })[0])
    expect(result()).toContain('q2 traceroute')
    await click(screen.getByText('browser back'))
    expect(result()).toContain('q1 ping 9.9.9.9')
  })

  it('leaves the communities to trace to the visitor', async () => {
    await setup('/communities')
    await click(screen.getAllByRole('button', { name: '192.0.2.9' })[0])
    expect(path()).toBe('/traceroute/192.0.2.9')
    expect(result()).toContain('q1 traceroute')
  })
})
