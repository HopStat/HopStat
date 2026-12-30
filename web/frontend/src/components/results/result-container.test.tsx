import type { ComponentProps } from 'react'
import { act, fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { saveSuccessfulQuery } from '@/lib/query-history-db'
import { mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { BGPRoute, QueryResult } from '@/types/domain'
import { ResultContainer } from './result-container'

vi.mock('@/lib/query-history-db', () => ({ saveSuccessfulQuery: vi.fn() }))
const save = vi.mocked(saveSuccessfulQuery)

class StubEventSource {
  static latest: StubEventSource
  onerror: (() => void) | null = null
  private listeners = new Map<string, (e: MessageEvent) => void>()
  constructor() { StubEventSource.latest = this }
  addEventListener(type: string, fn: (e: MessageEvent) => void) { this.listeners.set(type, fn) }
  close() {}
  emit(type: string, data: unknown) { this.listeners.get(type)?.({ data: JSON.stringify(data) } as MessageEvent) }
}

const writeText = vi.fn<(text: string) => Promise<void>>()

beforeEach(() => {
  vi.stubGlobal('EventSource', StubEventSource)
  save.mockReset().mockResolvedValue()
  writeText.mockReset().mockResolvedValue()
  Object.assign(navigator, { clipboard: { writeText } })
})

const emit = (type: string, data: unknown) => act(async () => { StubEventSource.latest.emit(type, data) })
const output = (...lines: string[]) => act(async () => {
  for (const line of lines) StubEventSource.latest.emit('output', { line })
})
const finish = (data: Partial<QueryResult> = {}) => emit('result', { ...done, ...data })

const done: QueryResult = {
  id: 'q1', status: 'done', raw: '', parsed: null, duration_ms: 1, error_msg: '', error_code: '',
  matched_rules: [], as_path: [], as_path_enriched: [],
}
const context = { target: '8.8.8.8', nodeId: 1, nodeName: 'BURSA' }
const shareUrl = 'https://lg.example/q'
const route: BGPRoute = {
  prefix: '8.8.8.0/24', next_hop: '10.0.0.1', as_path: [9121, 15169], local_pref: 100, med: 0, origin: 'IGP',
  communities: [], status: '', protocol: '', age: '1d', best: true,
}

const show = (props: Partial<ComponentProps<typeof ResultContainer>> = {}) =>
  renderApp(<ResultContainer queryId="q1" command="ping" historyContext={context} shareUrl={shareUrl} {...props} />)

/** Loses the stream and lets every polling attempt fail. */
async function loseConnection() {
  vi.useFakeTimers()
  mockApi({})
  act(() => StubEventSource.latest.onerror?.())
  await act(() => vi.advanceTimersByTimeAsync(2000 * 5))
}

const stat = (label: string) => screen.getByText(label).nextElementSibling?.textContent
const map = () => screen.queryByRole('img', { name: 'Network map' })

describe('ResultContainer', () => {
  it('renders nothing without a query', () => {
    const { container } = show({ queryId: null })
    expect(container.innerHTML).toBe('')
  })

  it('streams a ping, then settles on its statistics', async () => {
    const { container } = show()
    expect(screen.getByText('Ping')).toBeTruthy()
    expect(stat('Sent')).toBe('…')
    expect(container.querySelector('[aria-busy]')).toBeTruthy()

    await output('64 bytes from 8.8.8.8: icmp_seq=1 ttl=117 time=2.00 ms')
    expect(stat('Received')).toBe('1')
    expect(stat('Loss')).toBe('…')

    // The summary line ends the ping for the reader even while the server is still working.
    await output('1 packets transmitted, 1 received, 0% packet loss')
    expect(stat('Loss')).toBe('0.0%')
    expect(container.querySelector('[aria-busy]')).toBeNull()

    await finish({ parsed: { packets_sent: 1, packets_recv: 1, packet_loss: 0, min_rtt: 3, avg_rtt: 3, max_rtt: 3 } })
    expect(stat('Avg RTT')).toBe('3.00ms')
  })

  it('stops the traceroute indicator once its output is complete', async () => {
    const { container } = show({ command: 'traceroute' })
    await output('1 10.0.0.1 1 ms')
    expect(container.querySelector('.animate-hop-in')).toBeTruthy()
    expect(container.querySelector('[aria-busy]')).toBeTruthy()
    await emit('output_done', {})
    expect(container.querySelector('[aria-busy]')).toBeNull()
  })

  it('shows the raw result when no line was streamed, and copies a full report', async () => {
    show({ command: 'traceroute' })
    await finish({ raw: 'first\n\nsecond\n' })
    expect(screen.getByText('second')).toBeTruthy()
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Copy' })) })
    expect(writeText).toHaveBeenCalledWith(`$ traceroute 8.8.8.8  @ BURSA\n\nfirst\nsecond\n\n${shareUrl}`)
  })

  it('works without a command or context', async () => {
    const { container } = show({ command: undefined, historyContext: undefined, shareUrl: undefined })
    await output('hello')
    expect(container.querySelector('.result-share-bar')).toBeNull()
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Copy' })) })
    expect(writeText).toHaveBeenCalledWith('$\n\nhello')
    await finish()
    expect(save).not.toHaveBeenCalled()
  })

  it('names an unknown command by its identifier', () => {
    show({ command: 'mtr' })
    expect(screen.getByText('mtr')).toBeTruthy()
  })
})

describe('ResultContainer history', () => {
  it('saves a successful query once', async () => {
    const onHistorySaved = vi.fn()
    show({ onHistorySaved })
    await output('x')
    expect(save).not.toHaveBeenCalled()
    await finish()
    await finish()
    expect(save).toHaveBeenCalledTimes(1)
    expect(save).toHaveBeenCalledWith({ target: '8.8.8.8', command: 'ping', nodeId: 1, nodeName: 'BURSA' })
    expect(onHistorySaved).toHaveBeenCalledTimes(1)
  })

  it('does not need a listener, and survives storage being unavailable', async () => {
    const first = show()
    await finish()
    expect(save).toHaveBeenCalledTimes(1)
    first.unmount()

    const onHistorySaved = vi.fn()
    save.mockRejectedValue(new Error('indexedDB unavailable'))
    show({ onHistorySaved })
    await finish()
    expect(save).toHaveBeenCalledTimes(2)
    expect(onHistorySaved).not.toHaveBeenCalled()
  })

  it.each([{ error_msg: 'boom' }, { error_code: 'TIMEOUT' }, { status: 'error' as const }])(
    'does not save a failed query (%o)', async failure => {
      show()
      await finish(failure)
      expect(save).not.toHaveBeenCalled()
    })
})

describe('ResultContainer errors', () => {
  it('translates a server error and keeps the output above it', async () => {
    show({ command: 'traceroute' })
    await output('1 10.0.0.1 1 ms')
    await finish({ status: 'error', error_code: 'COMMAND_TIMEOUT', error_msg: 'command timed out' })
    expect(screen.getByRole('alert').textContent).toBe('Command timed out.')
    expect(screen.getByText('1 10.0.0.1 1 ms')).toBeTruthy()
  })

  it('shows only the error when the connection is lost before any output', async () => {
    const { container } = show()
    await loseConnection()
    expect(screen.getByRole('alert').textContent).toBe('Could not load query result.')
    expect(container.querySelector('.ping-stat-grid')).toBeNull()
  })

  it('keeps streamed output when the connection is lost', async () => {
    const { container } = show({ command: 'traceroute' })
    await output('1 10.0.0.1 1 ms')
    await loseConnection()
    expect(screen.getByRole('alert').textContent).toBe('Could not load query result.')
    expect(screen.getByText('1 10.0.0.1 1 ms')).toBeTruthy()
    expect(container.querySelector('[aria-busy]')).toBeNull()
    expect(screen.queryByText('Completed')).toBeNull()
  })

  it('keeps BGP routes that already arrived when the connection is lost', async () => {
    show({ command: 'bgp_route' })
    await emit('partial', { parsed: { raw: '', routes: [route] } })
    await loseConnection()
    expect(screen.getByRole('alert').textContent).toBe('Could not load query result.')
    expect(screen.getAllByText('8.8.8.0/24').length).toBeGreaterThan(0)
  })
})

describe('ResultContainer BGP', () => {
  const bgp = { command: 'bgp_route' }
  const desc = () => map()?.querySelector('desc')?.textContent

  it('draws the best route from the queried node and lists the routes', async () => {
    const { container } = show(bgp)
    await finish({ parsed: { raw: '', routes: [route] } })
    expect(desc()).toBe('BURSA: AS9121 → AS15169')
    expect(container.querySelector('.result-bgp-table')).toBeTruthy()
    expect(container.querySelector('.output-terminal')).toBeNull()

    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Copy result' })) })
    expect(writeText.mock.calls[0][0]).toContain('prefix=8.8.8.0/24')
  })

  it('prefers the path the server resolved', async () => {
    show(bgp)
    await finish({ as_path: [3356, 15169], as_path_prefix: '8.8.8.0/24', parsed: { raw: '', routes: [route] } })
    expect(desc()).toBe('BURSA: AS3356 → AS15169')
  })

  it('draws every node the server reported and re-runs from a clicked one', async () => {
    const onNodeSelect = vi.fn()
    show({ ...bgp, onNodeSelect })
    await finish({
      parsed: { raw: '', routes: [route] },
      as_path_nodes: [
        { node_id: 1, node_name: 'BURSA', as_path: [9121, 15169], best: true },
        { node_id: 2, node_name: 'SOFIA', as_path: [8866, 15169], best: true },
      ],
    })
    expect(desc()).toBe('BURSA: AS9121 → AS15169; SOFIA: AS8866 → AS15169')
    fireEvent.click(screen.getByText('SOFIA'))
    expect(onNodeSelect).toHaveBeenCalledWith(2)
  })

  it('names the target AS when the route itself carries no path', async () => {
    show(bgp)
    const target_as = { asn: 15169, org_name: 'Google LLC', short_name: '', country_code: 'US', flag_emoji: '' }
    await finish({ parsed: { raw: '', routes: [{ ...route, prefix: '', as_path: [] }], target_as } })
    expect(desc()).toBe('BURSA: AS15169')
    expect(screen.getByText('GOOGLE')).toBeTruthy()
  })

  it('keeps the server enrichment of the target AS over the GeoIP one', async () => {
    show(bgp)
    const google = { asn: 15169, org_name: 'Google LLC', short_name: '', country_code: 'US', flag_emoji: '' }
    await finish({
      parsed: { raw: '', routes: [{ ...route, as_path: [] }], target_as: { ...google, org_name: 'Stale' } },
      as_path_enriched: [google],
    })
    expect(screen.getByText('GOOGLE')).toBeTruthy()
    expect(screen.queryByText('STALE')).toBeNull()
  })

  it('has no map without a node to start it from', async () => {
    show({ ...bgp, historyContext: undefined })
    await finish({ parsed: { raw: '', routes: [route] } })
    expect(map()).toBeNull()
    expect(screen.getAllByText('8.8.8.0/24').length).toBeGreaterThan(0)
  })

  it('explains that no route matched', async () => {
    show(bgp)
    await finish({ raw: 'no matching BGP routes for 8.8.8.8' })
    expect(screen.getByText('No matching BGP routes for 8.8.8.8.')).toBeTruthy()
    expect(map()).toBeNull()
  })

  it('shows streamed text while there is no result yet', async () => {
    show(bgp)
    await output('looking up', 'AS_PATH: 9121 15169')
    expect(screen.getByText(/looking up/)).toBeTruthy()
    expect(map()).toBeNull()
  })
})
