import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { useQueryStream } from './use-sse'

/** Minimal stand-in for EventSource: jsdom has none, and the hook is built around one. */
class StubEventSource {
  static instances: StubEventSource[] = []
  url: string
  closed = false
  onerror: (() => void) | null = null
  private listeners = new Map<string, Array<(e: MessageEvent) => void>>()

  constructor(url: string) {
    this.url = url
    StubEventSource.instances.push(this)
  }

  addEventListener(type: string, fn: (e: MessageEvent) => void) {
    const list = this.listeners.get(type) ?? []
    list.push(fn)
    this.listeners.set(type, list)
  }

  close() {
    this.closed = true
  }

  /** Deliver a server event to the hook. */
  emit(type: string, data: unknown) {
    this.emitRaw(type, JSON.stringify(data))
  }

  emitRaw(type: string, data: string) {
    for (const fn of this.listeners.get(type) ?? []) {
      fn({ data } as MessageEvent)
    }
  }
}

const latest = () => StubEventSource.instances[StubEventSource.instances.length - 1]

beforeEach(() => {
  StubEventSource.instances = []
  vi.stubGlobal('EventSource', StubEventSource)
})
afterEach(() => vi.unstubAllGlobals())

describe('useQueryStream', () => {
  it('stays idle without a query id', () => {
    const { result } = renderHook(() => useQueryStream(null))
    expect(result.current.result).toBeNull()
    expect(result.current.lines).toEqual([])
    expect(StubEventSource.instances).toHaveLength(0)
  })

  it('opens the stream for a query and collects its output', () => {
    const { result } = renderHook(() => useQueryStream('abc'))
    expect(latest().url).toBe('/api/v1/query/abc/stream')

    act(() => { latest().emit('output', { line: 'first' }) })
    act(() => { latest().emit('output', { line: 'second' }) })
    expect(result.current.lines).toEqual(['first', 'second'])

    act(() => { latest().emit('output_done', {}) })
    expect(result.current.outputComplete).toBe(true)

    act(() => { latest().emit('result', { id: 'abc', status: 'done', raw: '', lines: [] }) })
    expect(result.current.result?.status).toBe('done')
  })

  // The reset on a new query is the behaviour most at risk of regressing: without it the
  // previous query's output would still be on screen while the new one runs.
  it('drops the previous query’s state when the id changes', () => {
    const { result, rerender } = renderHook(({ id }) => useQueryStream(id), {
      initialProps: { id: 'first' as string | null },
    })
    act(() => { latest().emit('output', { line: 'stale' }) })
    act(() => { latest().emit('output_done', {}) })
    expect(result.current.lines).toEqual(['stale'])

    rerender({ id: 'second' })
    expect(result.current.lines).toEqual([])
    expect(result.current.result).toBeNull()
    expect(result.current.outputComplete).toBe(false)
    expect(latest().url).toBe('/api/v1/query/second/stream')
  })

  it('clears everything when the query id goes away', () => {
    const { result, rerender } = renderHook(({ id }) => useQueryStream(id), {
      initialProps: { id: 'abc' as string | null },
    })
    act(() => { latest().emit('output', { line: 'x' }) })
    expect(result.current.lines).toEqual(['x'])

    rerender({ id: null })
    expect(result.current.lines).toEqual([])
    expect(result.current.result).toBeNull()
  })

  it('closes the stream it opened when the id changes', () => {
    const { rerender } = renderHook(({ id }) => useQueryStream(id), {
      initialProps: { id: 'first' as string | null },
    })
    const first = latest()
    rerender({ id: 'second' })
    expect(first.closed).toBe(true)
  })
})

const turk = { asn: 9121, org_name: 'Turk Telekom', short_name: 'Turk', country_code: 'TR', flag_emoji: '' }

describe('useQueryStream events', () => {
  it('ignores events it cannot read', () => {
    const { result } = renderHook(() => useQueryStream('abc'))
    act(() => {
      for (const type of ['output', 'partial', 'result']) latest().emitRaw(type, '{broken')
      latest().emit('output', {})
    })
    expect(result.current).toEqual({ result: null, lines: [], error: null, outputComplete: false })
    expect(latest().closed).toBe(false)
  })

  it('builds a running result from the first partial', () => {
    const { result } = renderHook(() => useQueryStream('abc'))
    act(() => { latest().emit('partial', { raw: '  ' }) })
    expect(result.current.result).toEqual({
      id: 'abc', status: 'running', raw: '', parsed: null, duration_ms: 0, error_msg: '', error_code: '',
      matched_rules: [], as_path: [], as_path_prefix: undefined, as_path_enriched: [], as_path_nodes: undefined,
    })
  })

  it('keeps earlier fields when a later partial leaves them out', () => {
    const { result } = renderHook(() => useQueryStream('abc'))
    const nodes = [{ node_id: 1, node_name: 'A', as_path: [9121] }]
    act(() => {
      latest().emit('partial', {
        raw: 'raw', parsed: { raw: 'raw' }, matched_rules: [{ id: 1 }],
        as_path: [9121], as_path_prefix: '1.1.1.0/24', as_path_enriched: [turk], as_path_nodes: nodes,
      })
    })
    const first = result.current.result
    act(() => { latest().emit('partial', {}) })
    expect(result.current.result).toEqual(first)

    act(() => { latest().emit('result', { id: 'abc', status: 'done', raw: '' }) })
    expect(result.current.result).toMatchObject({
      status: 'done', as_path: [9121], as_path_prefix: '1.1.1.0/24', as_path_enriched: [turk], as_path_nodes: nodes,
    })
  })

  it('clears stale enrichment when a new AS path arrives without it', () => {
    const { result } = renderHook(() => useQueryStream('abc'))
    act(() => { latest().emit('partial', { as_path: [9121], as_path_enriched: [turk] }) })
    const nodes = [{ node_id: 2, node_name: 'B', as_path: [15169] }]
    act(() => { latest().emit('result', { id: 'abc', status: 'done', raw: '', as_path: [15169], as_path_nodes: nodes }) })
    expect(result.current.result).toMatchObject({ as_path: [15169], as_path_enriched: [], as_path_nodes: nodes })
  })

  it('fills the terminal from the result only when nothing was streamed', () => {
    const { result, rerender } = renderHook(({ id }) => useQueryStream(id), { initialProps: { id: 'one' } })
    act(() => { latest().emit('result', { id: 'one', status: 'done', raw: 'a\n\nb' }) })
    expect(result.current.lines).toEqual(['a', 'b'])
    expect(latest().closed).toBe(true)

    rerender({ id: 'two' })
    act(() => { latest().emit('output', { line: 'live' }) })
    act(() => { latest().emit('result', { id: 'two', status: 'error', raw: 'other' }) })
    expect(result.current.lines).toEqual(['live'])
    expect(latest().closed).toBe(true)
  })

  it('stays connected while the result is not final', () => {
    renderHook(() => useQueryStream('abc'))
    act(() => { latest().emit('result', { id: 'abc', status: 'running', raw: '' }) })
    expect(latest().closed).toBe(false)
  })
})

describe('useQueryStream polling fallback', () => {
  const ROUTE = 'GET /api/v1/query/abc'
  const tick = (ms = 2000) => act(async () => { await vi.advanceTimersByTimeAsync(ms) })
  const drop = () => act(() => { latest().onerror?.() })
  const running = { data: { id: 'abc', status: 'running', raw: '' } }

  beforeEach(() => { vi.useFakeTimers() })

  it('polls until the query is done once the stream drops', async () => {
    const { routes, calls } = mockApi({ [ROUTE]: { data: { id: 'abc', status: 'running', raw: '', output_lines: ['one'] } } })
    const { result } = renderHook(() => useQueryStream('abc'))
    drop()
    expect(latest().closed).toBe(true)

    await tick()
    expect(result.current.lines).toEqual(['one'])
    expect(result.current.outputComplete).toBe(false)

    routes[ROUTE] = { data: { id: 'abc', status: 'done', raw: '', output_lines: ['one', 'two'] } }
    await tick()
    expect(result.current.lines).toEqual(['one', 'two'])
    expect(result.current.outputComplete).toBe(true)
    expect(result.current.result).toMatchObject({ id: 'abc', status: 'done' })
    expect(result.current.result).not.toHaveProperty('output_lines')

    await tick(10_000)
    expect(calls).toHaveLength(2)
  })

  it('takes lines from raw output unless some were already streamed', async () => {
    mockApi({
      [ROUTE]: { data: { id: 'abc', status: 'error', raw: 'x\n\ny' } },
      'GET /api/v1/query/two': { data: { id: 'two', status: 'done', raw: 'x' } },
    })
    const { result, rerender } = renderHook(({ id }) => useQueryStream(id), { initialProps: { id: 'abc' } })
    drop()
    await tick()
    expect(result.current.lines).toEqual(['x', 'y'])
    expect(result.current.result?.status).toBe('error')

    rerender({ id: 'two' })
    act(() => { latest().emit('output', { line: 'live' }) })
    drop()
    await tick()
    expect(result.current.lines).toEqual(['live'])
    expect(result.current.outputComplete).toBe(true)
  })

  it('gives up after five failures in a row, not five in total', async () => {
    const { routes, calls } = mockApi({ [ROUTE]: () => jsonResponse({}, 503) })
    const { result } = renderHook(() => useQueryStream('abc'))
    drop()
    await tick(8000)
    expect(calls).toHaveLength(4)
    routes[ROUTE] = running
    await tick()
    routes[ROUTE] = () => { throw new Error('offline') }
    await tick(8000)
    expect(result.current.error).toBeNull()

    await tick()
    expect(result.current.error).toBe('Failed to fetch result')
    await tick(10_000)
    expect(calls).toHaveLength(10)
  })

  it('times out when the query never finishes', async () => {
    const { calls } = mockApi({ [ROUTE]: running })
    const { result } = renderHook(() => useQueryStream('abc'))
    drop()
    await tick(660_000)
    expect(result.current.error).toBeNull()
    await tick()
    expect(result.current.error).toBe('Timeout')
    const count = calls.length
    await tick(10_000)
    expect(calls).toHaveLength(count)
  })

  it('does not stack requests while one is slow', async () => {
    let finish: (reply: object) => void = () => {}
    const { calls } = mockApi({ [ROUTE]: () => new Promise<object>(resolve => { finish = resolve }) })
    renderHook(() => useQueryStream('abc'))
    drop()
    await tick(8000)
    expect(calls).toHaveLength(1)
    finish(running)
    await tick()
    expect(calls).toHaveLength(2)
  })

  it('starts one poller, and none after the result or after leaving', async () => {
    const { calls } = mockApi({ [ROUTE]: running, 'GET /api/v1/query/two': running })
    const { rerender, unmount } = renderHook(({ id }) => useQueryStream(id), { initialProps: { id: 'abc' } })
    drop()
    drop()
    await tick()
    expect(calls).toHaveLength(1)

    rerender({ id: 'two' })
    act(() => { latest().emit('result', { id: 'two', status: 'done', raw: '' }) })
    drop()
    await tick(4000)
    expect(calls).toHaveLength(1)

    rerender({ id: 'abc' })
    unmount()
    drop()
    await tick(4000)
    expect(calls).toHaveLength(1)
  })

  it.each([
    ['reply', { data: { id: 'abc', status: 'done', raw: 'late', output_lines: ['late'] } }],
    ['failure', jsonResponse({}, 500)],
  ])('drops a late %s that belongs to the previous query', async (_kind, reply) => {
    let finish: (reply: object) => void = () => {}
    const { calls } = mockApi({ [ROUTE]: () => new Promise<object>(resolve => { finish = resolve }) })
    const { result, rerender } = renderHook(({ id }) => useQueryStream(id), { initialProps: { id: 'abc' } })
    drop()
    await tick()
    rerender({ id: 'two' })
    finish(reply)
    await tick(12_000)
    expect(result.current).toEqual({ result: null, lines: [], error: null, outputComplete: false })
    expect(calls).toHaveLength(1)
  })
})
