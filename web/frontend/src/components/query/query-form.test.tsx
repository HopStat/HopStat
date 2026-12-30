import { createRef, useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, within } from '@testing-library/react'
import { QueryForm, type QueryFormHandle } from './query-form'
import { SettingsContext, settingsDefaults, type SiteSettings } from '@/contexts/settings-context'
import { deleteQueryHistory, listQueryHistory, type QueryHistoryRecord } from '@/lib/query-history-db'
import { resetTurnstileScriptForTests, type TurnstileClient, type TurnstileRenderOptions } from '@/lib/turnstile'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { Node, QuerySubmitMeta } from '@/types/domain'

vi.mock('@/lib/query-history-db', async importOriginal => ({
  ...await importOriginal<typeof import('@/lib/query-history-db')>(),
  listQueryHistory: vi.fn(),
  deleteQueryHistory: vi.fn(),
}))

const ALL = ['ping', 'traceroute', 'bgp_route']

function node(id: number, name: string, extra: Partial<Node> = {}): Node {
  return { id, name, enabled_cmds: ALL, active: true, ...extra } as Node
}

function entry(target: string, command = 'ping', nodeId = 1, usedAt = 1): QueryHistoryRecord {
  return { key: `${command}|${nodeId}|${target}`, target, command, nodeId, nodeName: `n${nodeId}`, usedAt }
}

const istanbul = node(1, 'Istanbul', { is_default: true, bgp_active: true })
const sofia = node(2, 'Sofia', { enabled_cmds: ['ping', 'traceroute'] })

interface SetupOptions {
  nodes?: Node[]
  history?: QueryHistoryRecord[]
  props?: Partial<React.ComponentProps<typeof QueryForm>>
  settings?: Partial<SiteSettings>
}

async function setup({ nodes = [istanbul, sofia], history = [], props, settings }: SetupOptions = {}) {
  vi.mocked(listQueryHistory).mockResolvedValue(history)
  const mock = mockApi({ 'GET /api/v1/nodes': { data: nodes }, 'POST /api/v1/query': { data: { query_id: 'q1' } } })
  const onQuerySubmit = vi.fn<(meta: QuerySubmitMeta) => void>()
  const ref = createRef<QueryFormHandle>()
  let setExtra!: (extra: SetupOptions['props']) => void
  function Host() {
    const [extra, set] = useState<SetupOptions['props']>()
    setExtra = set
    return <QueryForm ref={ref} onQuerySubmit={onQuerySubmit} showNodeSelect {...props} {...extra} />
  }
  const view = renderApp(<Host />, { settings })
  await act(async () => {})
  return {
    ...mock,
    ...view,
    onQuerySubmit,
    ref,
    posts: () => mock.calls.filter(c => c.method === 'POST').map(c => c.body),
    setProps: (extra: SetupOptions['props']) => act(async () => { setExtra(extra) }),
  }
}

const input = () => screen.getByRole<HTMLInputElement>('combobox', { name: 'Target' })
const submit = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Query' })
const radio = (name: string) => screen.getByRole('radio', { name })
const checked = () => screen.getAllByRole('radio').find(r => r.getAttribute('aria-checked') === 'true')?.textContent
const options = () => screen.queryAllByRole('option').map(o => o.textContent)
const nodeTrigger = () => screen.getByRole('combobox', { name: 'Node' })
const type = (value: string) => fireEvent.change(input(), { target: { value } })
const focusInput = () => act(async () => { input().focus() })
const send = () => act(async () => { fireEvent.submit(input().closest('form')!) })
const press = (key: string, target: Element = document.activeElement ?? document.body, init = {}) =>
  fireEvent.keyDown(target, { key, ...init })

async function pickNode(name: string) {
  press('Enter', nodeTrigger())
  const option = await screen.findByRole('option', { name: new RegExp(name) })
  await act(async () => { press('Enter', option) })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(r => { resolve = r })
  return { promise, resolve }
}

beforeEach(() => {
  vi.mocked(listQueryHistory).mockReset().mockResolvedValue([])
  vi.mocked(deleteQueryHistory).mockReset().mockResolvedValue(undefined)
})

describe('submitting', () => {
  it('sends the trimmed target to the default node and reports the query', async () => {
    const { posts, onQuerySubmit } = await setup({ nodes: [sofia, istanbul] })
    expect(submit().disabled).toBe(true)
    type('  8.8.8.8 ')
    expect(submit().disabled).toBe(false)
    await send()

    expect(posts()).toEqual([{ node_id: 1, command: 'bgp_route', target: '8.8.8.8', options: {} }])
    expect(onQuerySubmit).toHaveBeenCalledWith({
      queryId: 'q1', command: 'bgp_route', bgpActive: true, target: '8.8.8.8', nodeId: 1, nodeName: 'Istanbul', nodeSlug: null,
    })
  })

  it('does nothing for a blank target or without nodes', async () => {
    const { posts } = await setup({ nodes: [] })
    type('   ')
    await send()
    type('8.8.8.8')
    await send()
    expect(posts()).toEqual([])
    expect(submit().disabled).toBe(true)
    // With no node to ask about, every command stays on offer.
    expect(screen.getAllByRole('radio')).toHaveLength(3)
    expect(screen.queryByRole('combobox', { name: 'Node' })).toBeNull()
  })

  it('sends the configured ping count and hop limit', async () => {
    const { posts } = await setup({ settings: { ping_count: '7', max_hops: '12' } })
    type('a.example')
    fireEvent.click(radio('Ping'))
    expect(document.activeElement).toBe(input())
    await send()
    fireEvent.click(radio('Tracert'))
    await send()
    expect(posts()).toMatchObject([
      { command: 'ping', options: { ping_count: 7 } },
      { command: 'traceroute', options: { max_hops: 12 } },
    ])
  })

  it('falls back to the default ping count and hop limit when the settings are not numbers', async () => {
    const { posts } = await setup({ settings: { ping_count: '', max_hops: 'x' } })
    type('a.example')
    fireEvent.click(radio('Ping'))
    await send()
    fireEvent.click(radio('Tracert'))
    await send()
    expect(posts()).toMatchObject([{ options: { ping_count: 5 } }, { options: { max_hops: 30 } }])
  })

  it('shows a spinner and accepts no second query while one is in flight', async () => {
    const { posts, routes, ref } = await setup({ history: [entry('9.9.9.9')] })
    const reply = deferred<object>()
    routes['POST /api/v1/query'] = () => reply.promise
    type('8.8.8.8')
    await send()
    expect(submit().disabled).toBe(true)
    expect(screen.queryByRole('button', { name: 'Clear target' })).toBeNull()

    await send()
    await act(async () => { await ref.current!.runQuery('ping', '1.1.1.1') })
    // The form keeps naming the query that is running.
    expect(input().value).toBe('8.8.8.8')
    expect(checked()).toBe('BGP')

    type('9')
    await focusInput()
    await act(async () => { fireEvent.mouseDown(screen.getByRole('option')) })
    expect(input().value).toBe('9')
    expect(posts()).toHaveLength(1)

    await act(async () => { reply.resolve({ data: { query_id: 'q1' } }) })
    expect(submit().disabled).toBe(false)
  })

  it('translates a coded error, shows a plain one as sent, and clears it on the next success', async () => {
    const { routes, onQuerySubmit } = await setup()
    routes['POST /api/v1/query'] = jsonResponse({ error: 'nope', error_code: 'COMMAND_DISABLED' }, 400)
    type('8.8.8.8')
    await send()
    expect(screen.getByRole('alert').textContent).toBe('Command not enabled for this node.')

    routes['POST /api/v1/query'] = () => { throw new Error('socket closed') }
    await send()
    expect(screen.getByRole('alert').textContent).toBe('socket closed')
    expect(onQuerySubmit).not.toHaveBeenCalled()

    routes['POST /api/v1/query'] = { data: { query_id: 'q2' } }
    await send()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(onQuerySubmit).toHaveBeenCalledOnce()
  })

  it('still shows an error when the rejection carries no message', async () => {
    const { routes } = await setup()
    routes['POST /api/v1/query'] = () => { throw 'gone' }
    type('8.8.8.8')
    await send()
    expect(screen.getByRole('alert').textContent).toBeTruthy()
    expect(submit().disabled).toBe(false)
  })
})

describe('nodes and commands', () => {
  it('reports the node list and the selection, and sends to the picked node', async () => {
    const onNodesChange = vi.fn()
    const { posts, onQuerySubmit } = await setup({ props: { onNodesChange } })
    expect(onNodesChange).toHaveBeenLastCalledWith([istanbul, sofia], '1')
    await pickNode('Sofia')
    expect(onNodesChange).toHaveBeenLastCalledWith([istanbul, sofia], '2')
    // Sofia has no BGP, so the command moves to the first one it does allow.
    expect(screen.queryByRole('radio', { name: 'BGP' })).toBeNull()
    expect(checked()).toBe('Ping')

    type('8.8.8.8')
    await send()
    expect(posts()).toMatchObject([{ node_id: 2, command: 'ping' }])
    expect(onQuerySubmit.mock.calls[0][0]).toMatchObject({ bgpActive: false, nodeSlug: 'sofia' })
  })

  it('ignores the empty value the select echoes while its list is empty', async () => {
    const { container } = await setup()
    await pickNode('Sofia')
    fireEvent.change(container.querySelector('select')!, { target: { value: '' } })
    expect(nodeTrigger().textContent).toBe('Sofia')
  })

  it('hides the node field unless asked for it', async () => {
    const { posts } = await setup({ props: { showNodeSelect: undefined }, history: [entry('9.9.9.9', 'ping', 2)] })
    expect(screen.queryByRole('combobox', { name: 'Node' })).toBeNull()
    // A history entry then runs on the only node the visitor can see.
    await focusInput()
    await act(async () => { fireEvent.mouseDown(screen.getByRole('option')) })
    expect(posts()).toMatchObject([{ node_id: 1, target: '9.9.9.9' }])
  })

  it('shows the node field, switched off, while the list is loading', async () => {
    mockApi({ 'GET /api/v1/nodes': { data: [] } })
    renderApp(<QueryForm onQuerySubmit={() => {}} showNodeSelect />)
    const field = () => screen.queryByRole<HTMLButtonElement>('combobox', { name: 'Node' })
    expect(field()?.disabled).toBe(true)
    await act(async () => {})
    expect(field()).toBeNull()
  })

  it('says so when the node list cannot be loaded', async () => {
    mockApi({ 'GET /api/v1/nodes': jsonResponse({ error: 'down' }, 500) })
    renderApp(<QueryForm onQuerySubmit={() => {}} showNodeSelect />)
    await act(async () => {})
    expect(screen.getByRole('alert').textContent).toBe('Could not load the nodes. Please reload the page.')
    type('8.8.8.8')
    expect(submit().disabled).toBe(true)
  })

  it('recovers a command after leaving a node that offers none', async () => {
    await setup({ nodes: [istanbul, node(3, 'Bare', { enabled_cmds: ['as_path'] })] })
    await pickNode('Bare')
    expect(screen.queryAllByRole('radio')).toHaveLength(0)
    await pickNode('Istanbul')
    expect(checked()).toBe('Ping')
  })

  it('moves between commands with the arrow keys, wrapping at both ends', async () => {
    vi.useFakeTimers()
    const { unmount } = await setup()
    const arrow = (key: string) => {
      fireEvent.keyDown(screen.getAllByRole('radio').find(r => r.tabIndex === 0)!, { key })
      act(() => { vi.runAllTimers() })
    }
    arrow('ArrowRight')
    expect(checked()).toBe('Ping')
    expect(document.activeElement).toBe(radio('Ping'))
    arrow('ArrowDown')
    expect(checked()).toBe('Tracert')
    arrow('ArrowUp')
    arrow('ArrowLeft')
    expect(checked()).toBe('BGP')
    arrow('Home')
    expect(checked()).toBe('BGP')

    fireEvent.keyDown(radio('BGP'), { key: 'ArrowLeft' })
    unmount()
    expect(() => vi.runAllTimers()).not.toThrow()
  })

  it.each([
    ['an ambiguous name', [istanbul, node(2, 'Sofia'), node(3, 'SOFIA')], '2'],
    ['a name that reads as a command', [istanbul, node(2, 'Ping')], '2'],
    ['a name with no ASCII form', [istanbul, node(2, '東京')], '2'],
    ['a name equal to another node id', [istanbul, node(2, '1')], '2'],
    ['a name equal to its own id', [istanbul, node(2, '2')], '2'],
  ])('links by id for %s', async (_, nodes, slug) => {
    const { ref, onQuerySubmit } = await setup({ nodes })
    await act(async () => { await ref.current!.runQuery('ping', '8.8.8.8', '2') })
    expect(onQuerySubmit.mock.calls[0][0].nodeSlug).toBe(slug)
  })
})

describe('address family limits', () => {
  const v6 = node(3, 'Six', { address_family: 'ipv6' })

  it('refuses a target the node cannot reach without sending it', async () => {
    const { posts } = await setup({ nodes: [v6] })
    expect(input().placeholder).toBe('2001:4860::8888')
    expect(screen.getByText('IPv6 only')).toBeTruthy()
    type('8.8.8.8')
    await send()
    expect(screen.getByRole('alert').textContent).toBe('This node only supports IPv6 destinations.')
    expect(posts()).toEqual([])

    type('2001:db8::1')
    await send()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(posts()).toHaveLength(1)
  })

  it('refuses a programmatic run the same way and leaves the form as it was', async () => {
    const { posts, ref } = await setup({ nodes: [istanbul, v6] })
    await act(async () => { await ref.current!.runQuery('ping', '8.8.8.8', '3') })
    expect(screen.getByRole('alert').textContent).toBe('This node only supports IPv6 destinations.')
    expect(input().value).toBe('')
    expect(posts()).toEqual([])
  })

  it('leaves history out that its node, or the selected one, cannot run', async () => {
    await setup({
      nodes: [v6, istanbul],
      history: [entry('8.8.8.8', 'ping', 3), entry('1.1.1.1', 'ping', 1), entry('4.4.4.4', 'ping', 99), entry('2001:db8::1', 'ping', 99)],
    })
    await pickNode('Six')
    await focusInput()
    expect(options().sort()).toEqual(['1.1.1.1Ping · n1', '2001:db8::1Ping · n99'])
  })

  it('suggests a target that fits the command', async () => {
    await setup()
    expect(input().placeholder).toBe('8.8.8.8 or 1.1.1.0/24')
    fireEvent.click(radio('Ping'))
    expect(input().placeholder).toBe('8.8.8.8, 1.1.1.0/24 or google.com')
  })
})

describe('programmatic runs', () => {
  it('runs on the given node with a command that node allows', async () => {
    const { posts, ref } = await setup()
    await act(async () => { await ref.current!.runQuery('bgp_route', '1.1.1.0/24', '2') })
    expect(posts()).toMatchObject([{ node_id: 2, command: 'traceroute', target: '1.1.1.0/24' }])
    expect(input().value).toBe('1.1.1.0/24')
    expect(checked()).toBe('Tracert')
    expect(nodeTrigger().textContent).toBe('Sofia')
  })

  it('runs on the selected node when the given one is gone', async () => {
    const { posts, ref } = await setup()
    await act(async () => { await ref.current!.runQuery('ping', '8.8.8.8', '42') })
    expect(posts()).toMatchObject([{ node_id: 1, command: 'ping' }])
  })

  it('sends the asked command when the node allows none of the known ones', async () => {
    const { posts, ref } = await setup({ nodes: [node(1, 'Bare', { enabled_cmds: ['as_path'] })] })
    await act(async () => { await ref.current!.runQuery('ping', '8.8.8.8') })
    expect(posts()).toMatchObject([{ command: 'ping' }])
  })

  it('treats a node without a command list as allowing everything', async () => {
    const { posts, ref } = await setup({ nodes: [node(1, 'Old', { enabled_cmds: [] })] })
    await act(async () => { await ref.current!.runQuery('bgp_route', '8.8.8.8') })
    expect(posts()).toMatchObject([{ command: 'bgp_route' }])
  })

  it('picks up new history on request', async () => {
    const { ref } = await setup()
    vi.mocked(listQueryHistory).mockResolvedValue([entry('9.9.9.9')])
    await act(async () => { await ref.current!.refreshHistory() })
    await act(async () => { press('Escape', document.body) })
    expect(options()).toHaveLength(1)
  })
})

describe('shared links', () => {
  const link = (nodeToken: string | null, command = 'ping') => ({ initialQuery: { command, target: '8.8.8.8', node: nodeToken } })

  it.each([
    ['its slug', 'sofia', 2],
    ['its id', '2', 2],
    ['nothing', null, 1],
    ['an unknown name', 'paris', 1],
  ])('runs once on the node named by %s', async (_, token, id) => {
    const { posts, setProps } = await setup({ props: link(token) })
    expect(posts()).toMatchObject([{ node_id: id, command: 'ping', target: '8.8.8.8' }])
    expect(input().value).toBe('8.8.8.8')
    await setProps({ initialQuery: { ...link(token).initialQuery } })
    expect(posts()).toHaveLength(1)
  })

  it('uses the default node, not a lookalike, for a name with no ASCII form', async () => {
    const { posts } = await setup({ nodes: [istanbul, node(2, '東京')], props: link('Москва') })
    expect(posts()).toMatchObject([{ node_id: 1 }])
  })

  it('does not run without nodes', async () => {
    const { posts } = await setup({ nodes: [], props: link(null) })
    expect(posts()).toEqual([])
    expect(input().value).toBe('')
  })

  it('waits for the settings, which say whether a Turnstile token is needed', async () => {
    const mock = mockApi({ 'GET /api/v1/nodes': { data: [istanbul] }, 'POST /api/v1/query': { data: { query_id: 'q' } } })
    let setLoading!: (loading: boolean) => void
    function Host() {
      const [loading, set] = useState(true)
      setLoading = set
      return (
        <SettingsContext.Provider value={{ settings: settingsDefaults, loading, reload: () => {} }}>
          <QueryForm onQuerySubmit={() => {}} {...link(null)} />
        </SettingsContext.Provider>
      )
    }
    renderApp(<Host />)
    await act(async () => {})
    expect(mock.calls.map(c => c.method)).toEqual(['GET'])
    await act(async () => { setLoading(false) })
    expect(mock.calls.map(c => c.method)).toEqual(['GET', 'POST'])
  })
})

describe('history suggestions', () => {
  const history = [entry('8.8.8.8', 'ping', 1, 3), entry('8.8.4.4', 'traceroute', 2, 2), entry('1.1.1.1', 'bgp_route', 1, 1)]

  it('opens on focus, narrows while typing and closes when nothing matches', async () => {
    await setup({ history })
    expect(options()).toEqual([])
    await focusInput()
    expect(options()).toHaveLength(3)
    expect(input().getAttribute('aria-expanded')).toBe('true')
    type('8.8')
    expect(options()).toHaveLength(2)
    type('8.8x')
    expect(options()).toHaveLength(0)
    expect(input().getAttribute('aria-expanded')).toBe('false')
  })

  it('does not open for a value filled in while the field is not focused', async () => {
    await setup({ history })
    type('8.8')
    expect(options()).toEqual([])
  })

  it('runs a clicked entry on its own node', async () => {
    const { posts } = await setup({ history })
    await focusInput()
    await act(async () => { fireEvent.mouseDown(screen.getByRole('option', { name: /8\.8\.4\.4/ })) })
    expect(posts()).toMatchObject([{ node_id: 2, command: 'traceroute', target: '8.8.4.4' }])
    expect(nodeTrigger().textContent).toBe('Sofia')
    expect(options()).toEqual([])
    expect(document.activeElement).toBe(document.body)
  })

  it('runs an entry on the selected node when its own node is gone', async () => {
    const { posts } = await setup({ history: [entry('8.8.8.8', 'ping', 99)] })
    await focusInput()
    await act(async () => { fireEvent.mouseDown(screen.getByRole('option')) })
    expect(posts()).toMatchObject([{ node_id: 1 }])
  })

  it('walks the list with the arrows in both directions and runs the highlighted entry on Enter', async () => {
    const { posts } = await setup({ history })
    await focusInput()
    const active = () => screen.getAllByRole('option').findIndex(o => o.getAttribute('aria-selected') === 'true')
    const seen = ['ArrowDown', 'ArrowDown', 'ArrowDown', 'ArrowDown', 'ArrowUp', 'ArrowUp'].map(key => { press(key); return active() })
    expect(seen).toEqual([0, 1, 2, 0, 2, 1])
    expect(input().getAttribute('aria-activedescendant')).toBe('query-target-suggestions-item-1')
    const target = screen.getAllByRole('option')[1].textContent
    await act(async () => { press('Enter') })
    expect(target).toContain((posts()[0] as { target: string }).target)
  })

  it('leaves Enter and the arrows alone when no entry is highlighted or listed', async () => {
    const { posts } = await setup()
    await focusInput()
    // fireEvent returns false when the default was prevented.
    expect(press('Enter')).toBe(true)
    expect(press('ArrowDown')).toBe(true)
    expect(press('ArrowUp')).toBe(true)
    expect(posts()).toEqual([])
  })

  it('does not run an entry highlighted in a list that has since closed', async () => {
    const { posts, setProps } = await setup({ history })
    await focusInput()
    type('8.8.4.4')
    press('ArrowDown')
    await send()
    await setProps({ showFormHint: false })
    await focusInput()
    expect(options()).toEqual([])
    expect(input().getAttribute('aria-activedescendant')).toBeNull()
    expect(press('Enter')).toBe(true)
    await act(async () => {})
    expect(posts()).toHaveLength(1)
  })

  it('closes on Escape, then clears the target on the next one', async () => {
    await setup({ history })
    await focusInput()
    type('8.8')
    press('Escape')
    expect(options()).toEqual([])
    expect(input().value).toBe('8.8')
    press('Escape')
    expect(input().value).toBe('')
    expect(options()).toHaveLength(3)
    // From outside the field too.
    press('Escape', document.body)
    expect(options()).toEqual([])
  })

  it('closes on a press elsewhere but not on one in the field or the list', async () => {
    await setup({ history })
    await focusInput()
    fireEvent.mouseDown(input())
    fireEvent.mouseDown(screen.getByRole('listbox'))
    expect(options()).toHaveLength(3)
    fireEvent.mouseDown(document.body)
    expect(options()).toEqual([])
    await act(async () => { input().blur() })
    await focusInput()
    expect(options()).toHaveLength(3)
    fireEvent.mouseDown(document)
    expect(options()).toEqual([])
  })

  it('stays closed when the field was left before the history was read', async () => {
    await setup({ history })
    const slow = deferred<QueryHistoryRecord[]>()
    vi.mocked(listQueryHistory).mockReturnValue(slow.promise)
    type('8.8.8.8')
    await focusInput()
    await send()
    await act(async () => { slow.resolve(history) })
    expect(options()).toEqual([])
  })

  it('removes an entry and keeps the rest listed', async () => {
    await setup({ history })
    await focusInput()
    vi.mocked(listQueryHistory).mockResolvedValue(history.slice(1))
    const remove = () => screen.getAllByRole('button', { name: 'Remove from history', hidden: true })
    const target = within(screen.getByRole('option', { name: /8\.8\.8\.8/ }).parentElement!)
    await act(async () => { fireEvent.mouseDown(target.getByRole('button', { name: 'Remove from history' })) })
    expect(deleteQueryHistory).toHaveBeenCalledWith('ping|1|8.8.8.8')
    expect(options()).toHaveLength(2)

    vi.mocked(deleteQueryHistory).mockRejectedValue(new Error('locked'))
    await act(async () => { fireEvent.mouseDown(remove()[0]) })
    expect(options()).toHaveLength(2)
  })

  it('works without a readable history', async () => {
    vi.mocked(listQueryHistory).mockRejectedValue(new Error('private mode'))
    const mock = mockApi({ 'GET /api/v1/nodes': { data: [istanbul] }, 'POST /api/v1/query': { data: { query_id: 'q' } } })
    renderApp(<QueryForm onQuerySubmit={() => {}} />)
    await act(async () => {})
    await focusInput()
    expect(options()).toEqual([])
    type('8.8.8.8')
    await send()
    expect(mock.calls.some(c => c.method === 'POST')).toBe(true)
  })

  it('clears the target with the button and offers the history again', async () => {
    const { routes } = await setup({ history })
    routes['POST /api/v1/query'] = jsonResponse({ error: 'boom' }, 500)
    type('8.8.8.8')
    await send()
    expect(screen.getByRole('alert')).toBeTruthy()
    const clear = screen.getByRole('button', { name: 'Clear target' })
    // The press must not take the focus from the field, which would drop the phone keyboard.
    expect(fireEvent.mouseDown(clear)).toBe(false)
    await act(async () => { fireEvent.click(clear) })
    expect(input().value).toBe('')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(document.activeElement).toBe(input())
    expect(options()).toHaveLength(3)
  })
})

describe('while a result is shown', () => {
  const history = [entry('8.8.8.8', 'bgp_route'), entry('1.1.1.1', 'bgp_route')]

  async function shown() {
    const frames: FrameRequestCallback[] = []
    const view = await setup({ history, props: { showFormHint: false } })
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb))
    type('8.8.8.8')
    await send()
    return { ...view, flush: () => act(() => { frames.splice(0).forEach(cb => cb(0)) }) }
  }

  it('selects the shown target on focus and does not offer it again', async () => {
    const { flush } = await shown()
    await focusInput()
    input().setSelectionRange(7, 7)
    flush()
    expect([input().selectionStart, input().selectionEnd]).toEqual([0, 7])
    expect(options()).toEqual([])
    type('')
    expect(options()).toEqual(['1.1.1.1BGP · n1'])
  })

  it('leaves the selection alone when the value changed before the frame', async () => {
    const { flush } = await shown()
    await focusInput()
    type('9.9.9.9')
    input().setSelectionRange(3, 3)
    flush()
    expect([input().selectionStart, input().selectionEnd]).toEqual([3, 3])
  })

  it('starts a new target when typing outside the field', async () => {
    await shown()
    await act(async () => { press('1', document.body) })
    expect(input().value).toBe('1')
  })

  it('hides the hint', async () => {
    const { setProps } = await shown()
    expect(screen.queryByText(/Type a target/)).toBeNull()
    await setProps({ showFormHint: true })
    expect(screen.getByText(/Type a target/)).toBeTruthy()
  })
})

describe('page-wide keys', () => {
  function focusExtra(markup: string) {
    const host = document.createElement('div')
    host.innerHTML = markup
    document.body.append(host)
    const el = host.querySelector<HTMLElement>('[data-focus]')!
    el.focus()
    return { el, remove: () => host.remove() }
  }

  it('sends typed characters to the target field', async () => {
    await setup({ history: [entry('8.8.8.8')] })
    await act(async () => { press('8', document.body) })
    expect(document.activeElement).toBe(input())
    expect(input().value).toBe('8')
    expect(options()).toHaveLength(1)
    // From here on the browser types into the field itself.
    expect(press('.', input())).toBe(true)
    expect(input().value).toBe('8')
  })

  it('works when nothing at all has the focus', async () => {
    await setup()
    const active = vi.spyOn(document, 'activeElement', 'get').mockReturnValue(null)
    await act(async () => { press('8', document.body) })
    active.mockRestore()
    expect(input().value).toBe('8')
  })

  it('ignores shortcuts, named keys and handled events', async () => {
    await setup()
    press('a', document.body, { ctrlKey: true })
    press('a', document.body, { metaKey: true })
    press('a', document.body, { altKey: true })
    press('F5', document.body)
    const stop = (e: Event) => e.preventDefault()
    document.body.addEventListener('keydown', stop)
    press('a', document.body)
    document.body.removeEventListener('keydown', stop)
    expect(input().value).toBe('')
  })

  it.each([
    ['another input', '<input data-focus>'],
    ['a textarea', '<textarea data-focus></textarea>'],
    ['a native select', '<select data-focus></select>'],
    ['an open menu', '<div data-radix-popper-content-wrapper><button data-focus>x</button></div>'],
    ['a dialog', '<div role="dialog"><button data-focus>x</button></div>'],
    ['an editable block', '<div data-focus data-editable tabindex="0">x</div>'],
  ])('leaves typing in %s alone', async (_, markup) => {
    await setup()
    const { el, remove } = focusExtra(markup)
    // jsdom does not implement isContentEditable.
    if ('editable' in el.dataset) Object.defineProperty(el, 'isContentEditable', { value: true })
    expect(press('a', el)).toBe(true)
    remove()
    expect(input().value).toBe('')
  })

  it('lets Space activate a focused button but takes its other keys', async () => {
    await setup()
    const { el, remove } = focusExtra('<button data-focus>x</button>')
    expect(press(' ', el)).toBe(true)
    expect(input().value).toBe('')
    await act(async () => { press('a', el) })
    expect(input().value).toBe('a')
    remove()
  })

  it('does not type while a query is running', async () => {
    const { routes } = await setup()
    routes['POST /api/v1/query'] = () => new Promise(() => {})
    type('8.8.8.8')
    await send()
    press('1', document.body)
    expect(input().value).toBe('8.8.8.8')
  })

  it('cycles Tab through node, command and target', async () => {
    await setup()
    const tab = async (shiftKey = false) => {
      await act(async () => { press('Tab', document.activeElement!, { shiftKey }) })
      return document.activeElement
    }
    const order = [nodeTrigger(), radio('BGP'), input()]
    expect([await tab(), await tab(), await tab(), await tab()]).toEqual([...order, order[0]])
    expect([await tab(true), await tab(true), await tab(true)]).toEqual([order[2], order[1], order[0]])
    act(() => { nodeTrigger().blur() })
    expect(await tab(true)).toBe(input())
  })

  it('leaves Tab alone on the other controls of the form and after someone handled it', async () => {
    await setup()
    submit().disabled = false
    submit().focus()
    expect(press('Tab', submit())).toBe(true)
    const stop = (e: Event) => e.preventDefault()
    await focusInput()
    input().addEventListener('keydown', stop)
    press('Tab', input())
    expect(document.activeElement).toBe(input())
  })
})

describe('Turnstile', () => {
  const settings = { turnstile_site_key: ' site-key ' }
  let options: TurnstileRenderOptions
  let client: { [K in keyof TurnstileClient]: ReturnType<typeof vi.fn<TurnstileClient[K]>> }

  const scripts = () => [...document.querySelectorAll('script[data-turnstile]')]

  beforeEach(() => {
    resetTurnstileScriptForTests()
    scripts().forEach(s => s.remove())
    client = {
      ready: vi.fn(cb => cb()),
      render: vi.fn((_, opts) => { options = opts; return 'w1' }),
      reset: vi.fn(),
      remove: vi.fn(),
      getResponse: vi.fn(() => undefined),
    }
    vi.stubGlobal('turnstile', client)
  })

  it('sends the token with the query and resets the widget for the next one', async () => {
    const { posts, unmount } = await setup({ settings })
    expect(options.sitekey).toBe('site-key')
    type('8.8.8.8')
    await send()
    expect(posts()).toEqual([])
    await act(async () => { options.callback('tok') })
    expect(posts()).toMatchObject([{ 'cf-turnstile-response': 'tok' }])
    expect(client.reset).toHaveBeenCalledWith('w1')
    unmount()
    expect(client.remove).toHaveBeenCalledWith('w1')
  })

  it('refuses to send when the check fails, and lets the visitor try again', async () => {
    const { posts } = await setup({ settings })
    type('8.8.8.8')
    await send()
    await act(async () => { options['error-callback']!() })
    expect(screen.getByRole('alert').textContent).toBe('Security check failed. Please try the query again.')
    expect(client.reset).toHaveBeenCalledWith('w1')
    expect(client.render).toHaveBeenCalledOnce()
    await send()
    await act(async () => { options.callback('tok') })
    expect(posts()).toHaveLength(1)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('loads the script again after it failed, so a retry can succeed', async () => {
    vi.stubGlobal('turnstile', undefined)
    const { posts } = await setup({ settings })
    type('8.8.8.8')
    await send()
    await act(async () => { scripts()[0].dispatchEvent(new Event('error')) })
    expect(screen.getByRole('alert').textContent).toBe('Security check failed. Please try the query again.')
    expect(scripts()).toHaveLength(2)

    vi.stubGlobal('turnstile', client)
    await act(async () => { scripts()[1].dispatchEvent(new Event('load')) })
    await send()
    await act(async () => { options.callback('tok') })
    expect(posts()).toMatchObject([{ 'cf-turnstile-response': 'tok' }])
  })

  it('does not mount a widget into a form that is already gone', async () => {
    vi.stubGlobal('turnstile', undefined)
    const { unmount } = await setup({ settings })
    unmount()
    vi.stubGlobal('turnstile', client)
    await act(async () => { scripts()[0].dispatchEvent(new Event('load')) })
    expect(client.render).not.toHaveBeenCalled()
  })
})
