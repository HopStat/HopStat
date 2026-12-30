import { describe, expect, it } from 'vitest'
import {
  bestBGPRoute,
  buildBgpMapAsPath,
  extractASPathFromBGP,
  extractASPathFromLines,
  isPingOutputComplete,
  isTracerouteHopLine,
  mergePingResult,
  parsePingFromLines,
  shouldShowBgpAsPathMap,
} from './result-parse'
import type { BGPResult, BGPRoute } from '@/types/domain'

describe('buildBgpMapAsPath', () => {
  it('returns empty when there is no route or GeoIP target ASN', () => {
    expect(buildBgpMapAsPath([], null)).toEqual([])
  })

  it('uses GeoIP target ASN when there is no route AS path', () => {
    expect(buildBgpMapAsPath([], 9121)).toEqual([9121])
  })

  it('keeps route AS path without appending GeoIP target ASN', () => {
    expect(buildBgpMapAsPath([9121, 174], 15169)).toEqual([9121, 174])
  })

  it('keeps path unchanged when target ASN is already present', () => {
    expect(buildBgpMapAsPath([9121, 174], 174)).toEqual([9121, 174])
  })

  it('drops invalid zero ASNs and falls back to GeoIP target', () => {
    expect(buildBgpMapAsPath([0, 0], 9121)).toEqual([9121])
  })
})

describe('shouldShowBgpAsPathMap', () => {
  it('hides the map when there is no AS path', () => {
    expect(shouldShowBgpAsPathMap('bgp_route', [], { hasBgpRoutes: false })).toBe(false)
  })

  it('shows the map when routes include a path', () => {
    expect(shouldShowBgpAsPathMap('bgp_route', [9121, 174], { hasBgpRoutes: true })).toBe(true)
  })

  it('hides the map for target-only enrichment without BGP routes', () => {
    expect(shouldShowBgpAsPathMap('bgp_route', [9121], { hasBgpRoutes: false })).toBe(false)
  })
})

describe('parsePingFromLines', () => {
  it('parses transmitted and received counts', () => {
    const result = parsePingFromLines([
      'PING 8.8.8.8 (8.8.8.8): 56 data bytes',
      '64 bytes from 8.8.8.8: icmp_seq=0 ttl=118 time=10.2 ms',
      '--- 8.8.8.8 ping statistics ---',
      '5 packets transmitted, 5 received, 0% packet loss',
      'rtt min/avg/max/mdev = 9.1/10.2/11.0/0.5 ms',
    ])
    expect(result.packets_sent).toBe(5)
    expect(result.packets_recv).toBe(5)
    expect(result.packet_loss).toBe(0)
    expect(result.avg_rtt).toBeCloseTo(10.2)
  })

  it('updates sent and received live without premature loss', () => {
    const result = parsePingFromLines([
      'PING 8.8.8.8 (8.8.8.8): 56 data bytes',
      '64 bytes from 8.8.8.8: icmp_seq=0 ttl=118 time=10.2 ms',
      '64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=9.8 ms',
    ])
    expect(result.packets_sent).toBe(2)
    expect(result.packets_recv).toBe(2)
    expect(result.packet_loss).toBeUndefined()
  })

  it('counts timeout lines toward sent probes', () => {
    const result = parsePingFromLines([
      '64 bytes from 8.8.8.8: icmp_seq=0 ttl=118 time=10.2 ms',
      'Request timeout for icmp_seq 1',
      '64 bytes from 8.8.8.8: icmp_seq=2 ttl=118 time=11.0 ms',
    ])
    expect(result.packets_sent).toBe(3)
    expect(result.packets_recv).toBe(2)
    expect(result.packet_loss).toBeUndefined()
  })
})

describe('isPingOutputComplete', () => {
  it('detects summary line', () => {
    expect(isPingOutputComplete(['5 packets transmitted, 5 received'])).toBe(true)
    expect(isPingOutputComplete(['64 bytes from 8.8.8.8'])).toBe(false)
  })
})

describe('mergePingResult', () => {
  it('prefers server values when present', () => {
    const merged = mergePingResult(
      { packets_sent: 5, packets_recv: 2 },
      { packets_sent: 5, packets_recv: 5, avg_rtt: 12 },
    )
    expect(merged.packets_recv).toBe(5)
    expect(merged.avg_rtt).toBe(12)
  })
})

describe('BGP routes', () => {
  const route = (as_path: number[], best = false) => ({ as_path, best }) as BGPRoute

  it('picks the best route, or the first when none is marked', () => {
    const [a, b] = [route([1]), route([2], true)]
    expect(bestBGPRoute([a, b])).toBe(b)
    expect(bestBGPRoute([a])).toBe(a)
    expect(bestBGPRoute([])).toBeUndefined()
    expect(bestBGPRoute(undefined)).toBeUndefined()
  })

  it('takes the AS path of that route', () => {
    expect(extractASPathFromBGP({ raw: '', routes: [route([1]), route([2, 3], true)] })).toEqual([2, 3])
    expect(extractASPathFromBGP({ raw: '', routes: [route([])] } as BGPResult)).toEqual([])
    expect(extractASPathFromBGP(null)).toEqual([])
  })

  it('needs a BGP lookup, and accepts a path found by the server', () => {
    expect(shouldShowBgpAsPathMap('ping', [1], { hasBgpRoutes: true })).toBe(false)
    expect(shouldShowBgpAsPathMap('bgp_route', [1], { hasServerAsPath: true })).toBe(true)
    expect(shouldShowBgpAsPathMap('bgp_route', [1])).toBe(false)
  })

  it('finds an AS path in terminal output', () => {
    expect(extractASPathFromLines(['prefix', 'AS_PATH: [ ]', 'as_path: [9121, 15169]'])).toEqual([9121, 15169])
    expect(extractASPathFromLines(['nothing'])).toEqual([])
  })
})

describe('isTracerouteHopLine', () => {
  it('accepts numbered hops only', () => {
    expect(isTracerouteHopLine(' 1  10.0.0.1  1.2 ms')).toBe(true)
    expect(isTracerouteHopLine('2.|-- 10.0.0.1')).toBe(true)
    for (const line of ['', 'traceroute to 8.8.8.8', 'Start: now', '* * *']) expect(isTracerouteHopLine(line)).toBe(false)
  })
})

describe('parsePingFromLines formats', () => {
  const parse = (...lines: string[]) => {
    const { raw, ...rest } = parsePingFromLines(lines)
    expect(raw).toBe(lines.join('\n'))
    return rest
  }

  // A sub-millisecond MikroTik reply used to be read as that many milliseconds.
  it.each([
    ['seq=1 time=345us', 0.345],
    ['seq=1 time=1ms200us', 1.2],
    ['seq=1 time=1s5ms', 1005],
    ['seq=1 time=1.2ms ttl=57', 1.2],
    ['seq=1 time=7 size=56', 7],
    ['64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time<1 ms', 1],
  ])('reads the reply time of %j', (line, ms) => {
    expect(parse(line).avg_rtt).toBeCloseTo(ms)
  })

  it('counts a reply without a time as sent but not received', () => {
    expect(parse('seq=1 timeout', '', 'seq=2 time=2ms')).toEqual({
      packets_sent: 2, packets_recv: 1, min_rtt: 2, avg_rtt: 2, max_rtt: 2,
    })
  })

  it('does not count a duplicate reply as another one received', () => {
    expect(parse(
      '64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=4.00 ms',
      '64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=9.00 ms (DUP!)',
    )).toEqual({ packets_sent: 1, packets_recv: 1, min_rtt: 4, avg_rtt: 4, max_rtt: 4 })
  })

  it('reads a BusyBox summary', () => {
    expect(parse('3 packets transmitted, 2 packets received, 33% packet loss', 'round-trip min/avg/max = 1.0/2.0/3.0 ms'))
      .toEqual({ packets_sent: 3, packets_recv: 2, packet_loss: 33, min_rtt: 1, avg_rtt: 2, max_rtt: 3 })
  })

  it('works out the loss when the summary omits it', () => {
    expect(parse('4 packets transmitted, 3 received').packet_loss).toBe(25)
    expect(parse('0 packets transmitted, 0 received').packet_loss).toBeUndefined()
    expect(parse('5 packets transmitted, 5 received, 0% loss').packet_loss).toBe(0)
  })

  it.each([
    'packets transmitted',
    'received loss x packets transmitted',
    'loss x received y packets transmitted',
    'packets received packet loss x packets transmitted',
    'packet loss x packets transmitted',
    'x% packet loss y packets transmitted',
    'rtt unknown',
    'rtt = 1/2',
    'rtt = a/b/c ms',
  ])('takes nothing from the damaged line %j', line => {
    expect(parse(line)).toEqual({})
  })
})

describe('merging server and streamed ping results', () => {
  const lines = { raw: 'streamed', packets_sent: 3, packets_recv: 2, avg_rtt: 9 }
  // What the Go side sends when it parsed nothing: its struct has no optional numbers.
  const empty = { packets_sent: 0, packets_recv: 0, packet_loss: 0, min_rtt: 0, avg_rtt: 0, max_rtt: 0 }

  it('keeps the streamed numbers when the server parsed nothing', () => {
    expect(mergePingResult(lines, empty)).toEqual(lines)
    expect(mergePingResult(lines, { ...empty, raw: 'server' })).toEqual({ ...lines, raw: 'server' })
  })

  it('leaves the numbers unknown, not zero, when neither side parsed anything', () => {
    expect(mergePingResult(parsePingFromLines(['ping: unknown host']), empty)).toEqual({ raw: 'ping: unknown host' })
  })

  it('keeps a real total loss', () => {
    expect(mergePingResult({}, { ...empty, packets_sent: 5, packet_loss: 100 }))
      .toMatchObject({ packets_sent: 5, packets_recv: 0, packet_loss: 100 })
  })

  it('fills the gaps of either side', () => {
    expect(mergePingResult(lines, { packets_sent: 4, min_rtt: NaN })).toEqual({
      raw: 'streamed', packets_sent: 4, packets_recv: 2, packet_loss: undefined,
      min_rtt: undefined, avg_rtt: 9, max_rtt: undefined,
    })
    expect(mergePingResult({ avg_rtt: NaN }, null).avg_rtt).toBeUndefined()
  })
})
