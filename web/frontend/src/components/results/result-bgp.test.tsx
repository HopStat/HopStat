import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ResultBGP } from './result-bgp'
import type { ASInfo, BGPResult, BGPRoute, CommunityRule } from '@/types/domain'
import '@/globals.css'

vi.mock('@/contexts/i18n-context', () => ({
  useI18n: () => ({
    t: (key: string) =>
      ({
        'result.best': 'Best',
        'result.age': 'Age',
        'result.prefix': 'Prefix',
        'result.as_path': 'AS Path',
        'result.local_pref': 'Local Pref',
        'result.med': 'MED',
        'result.communities': 'Communities',
        'result.best_route': 'Active route',
        'result.via_default_route': 'Via default route',
      })[key] ?? key,
  }),
}))

const enriched: ASInfo[] = [
  { asn: 43260, org_name: 'DGN TEKNOLOJI', short_name: 'DGN', country_code: 'TR', flag_emoji: '🇹🇷' },
  { asn: 9121, org_name: 'TURK TELEKOM', short_name: 'Türk', country_code: 'TR', flag_emoji: '🇹🇷' },
]

const result185: BGPResult = {
  raw: '',
  routes: [
    {
      prefix: '185.203.171.1/32',
      next_hop: '',
      as_path: [43260, 9121],
      local_pref: 0,
      med: 0,
      origin: '',
      communities: [],
      status: '',
      protocol: '',
      age: '—',
      via_default_route: true,
      best: true,
      node_name: 'BURSA',
    },
  ],
}

describe('ResultBGP communities column alignment', () => {
  it('centers route table headers horizontally', () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: query.includes('min-width'),
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    })

    render(<ResultBGP result={result185} enriched={enriched} />)

    for (const label of ['Age', 'Prefix', 'AS Path', 'Communities']) {
      const header = screen.getByText(label).closest('th')
      expect(header).toBeTruthy()
      expect(header?.className).toContain('text-center')
    }
  })

  it('keeps Communities header vertically centered like other headers', () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: query.includes('min-width'),
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    })

    render(<ResultBGP result={result185} enriched={enriched} />)

    const communitiesHeader = screen.getByText('Communities').closest('th')
    const prefixHeader = screen.getByText('Prefix').closest('th')
    expect(communitiesHeader).toBeTruthy()
    expect(prefixHeader).toBeTruthy()

    expect(getComputedStyle(communitiesHeader!).verticalAlign).toBe('middle')
    expect(getComputedStyle(prefixHeader!).verticalAlign).toBe('middle')
  })

  it('top-aligns Communities body cells in the rendered desktop table markup', () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: query.includes('min-width'),
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    })

    render(<ResultBGP result={result185} enriched={enriched} />)

    const communitiesCell = document.querySelector('.result-bgp-table tbody td.result-bgp-table__communities')
    expect(communitiesCell).toBeTruthy()
    expect(communitiesCell?.className).toContain('result-bgp-table__communities')
  })

  it('fits long route age values in the Age column without clipping', () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: query.includes('min-width'),
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    })

    const longAgeResult: BGPResult = {
      ...result185,
      routes: [{ ...result185.routes[0], age: '13h52m54s' }],
    }

    render(<ResultBGP result={longAgeResult} enriched={enriched} />)

    expect(screen.getByText('13h52m54s')).toBeTruthy()
    const ageCell = document.querySelector('.result-bgp-table tbody td.result-bgp-table__age')
    expect(ageCell).toBeTruthy()
    expect(ageCell?.className).toContain('tabular-nums')
    expect(ageCell?.className).toContain('whitespace-nowrap')
  })

  it('renders full IPv4 /32 prefixes in the Prefix column', () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: query.includes('min-width'),
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    })

    const hostResult: BGPResult = {
      ...result185,
      routes: [{ ...result185.routes[0], prefix: '213.146.165.165/32', via_default_route: true }],
    }

    render(<ResultBGP result={hostResult} enriched={enriched} />)

    const prefixCell = document.querySelector('.result-bgp-table tbody td.result-bgp-table__prefix')
    expect(prefixCell?.textContent).toBe('213.146.165.165/32')
    expect(prefixCell?.className).toContain('whitespace-nowrap')
  })

  it('renders full IPv6 /128 prefixes without a fixed width cap', () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: query.includes('min-width'),
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    })

    const ipv6Prefix = '2001:0db8:85a3:0000:0000:8a2e:0370:7334/128'
    const ipv6Result: BGPResult = {
      ...result185,
      routes: [{ ...result185.routes[0], prefix: ipv6Prefix }],
    }

    render(<ResultBGP result={ipv6Result} enriched={enriched} />)

    const prefixCell = document.querySelector('.result-bgp-table tbody td.result-bgp-table__prefix') as HTMLElement | null
    expect(prefixCell?.textContent).toBe(ipv6Prefix)
    expect(prefixCell?.className).toContain('whitespace-nowrap')
    expect(getComputedStyle(prefixCell!).maxWidth).toBe('none')
  })
})

describe('ResultBGP copy control', () => {
  const result: BGPResult = {
    raw: '',
    routes: [{
      prefix: '8.8.8.0/24', next_hop: '10.0.0.1', as_path: [43260, 15169],
      local_pref: 100, med: 0, origin: 'IGP', communities: [], status: '', protocol: '',
      age: '1d', best: true,
    }],
  }

  it('offers a copy control with the result', () => {
    const { container } = render(<ResultBGP result={result} enriched={[]} copyText={() => 'report'} />)
    expect(container.querySelector('.result-bgp-copyable__actions')).toBeTruthy()
  })

  it('acknowledges a click on the result the same way as the button', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    Object.assign(navigator, { clipboard: { writeText } })

    const { container } = render(<ResultBGP result={result} enriched={[]} copyText={() => 'report'} />)
    const button = container.querySelector('.result-bgp-copyable__actions button') as HTMLElement
    expect(button.textContent).toBe('result.copy_result')

    fireEvent.click(container.querySelector('.result-table-frame') as HTMLElement)
    await waitFor(() => expect(button.textContent).toBe('result.copied'))
  })

  it('copies when the result itself is clicked', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    Object.assign(navigator, { clipboard: { writeText } })
    const copyText = vi.fn(() => 'report')

    const { container } = render(<ResultBGP result={result} enriched={[]} copyText={copyText} />)
    fireEvent.click(container.querySelector('.result-table-frame') as HTMLElement)

    expect(writeText).toHaveBeenCalledWith('report')
  })

  it('does not copy when the click ended a text selection', () => {
    const writeText = vi.fn(() => Promise.resolve())
    Object.assign(navigator, { clipboard: { writeText } })
    vi.spyOn(window, 'getSelection').mockReturnValue({ toString: () => '8.8.8.0/24' } as Selection)

    const { container } = render(<ResultBGP result={result} enriched={[]} copyText={() => 'report'} />)
    fireEvent.click(container.querySelector('.result-table-frame') as HTMLElement)

    expect(writeText).not.toHaveBeenCalled()
    vi.restoreAllMocks()
  })

  it('stays inert without a copy source', () => {
    const { container } = render(<ResultBGP result={result} enriched={[]} />)
    expect(container.querySelector('.result-bgp-copyable__actions')).toBeNull()
  })
})

describe('ResultBGP columns', () => {
  const base = result185.routes[0]
  const headers = () => [...document.querySelectorAll('thead th')].map(th => th.textContent)
  const rows = () => [...document.querySelectorAll('tbody tr')].map(tr => [...tr.children].map(td => td.textContent))
  const cards = () => [...document.querySelectorAll('.result-table-frame.md\\:hidden > div')].map(el => el.textContent)

  it('renders nothing without routes', () => {
    const { container } = render(<ResultBGP result={{ raw: '', routes: null as unknown as BGPRoute[] }} enriched={[]} />)
    expect(container.innerHTML).toBe('')
  })

  it('puts the best route first and compares nodes and metrics', () => {
    render(
      <ResultBGP
        enriched={[]}
        result={{
          raw: '',
          routes: [
            { ...base, best: undefined, via_default_route: false, prefix: '10.0.0.0/8', node_name: 'SOFIA', as_path: [2], local_pref: 100, med: 5, age: '2d' },
            { ...base, best: true, via_default_route: false, prefix: '10.1.0.0/16', node_name: 'BURSA', as_path: [1], local_pref: 200, med: undefined as unknown as number, age: '' },
            { ...base, best: undefined, via_default_route: false, prefix: '', node_name: '', as_path: [], local_pref: 100, med: 5, age: '1d' },
          ],
        }}
      />,
    )
    expect(headers()).toEqual(['Best', 'result.node', 'Age', 'Prefix', 'AS Path', 'Local Pref', 'MED'])
    expect(rows()).toEqual([
      ['', 'BURSA', '—', '10.1.0.0/16', 'AS1', '200', '—'],
      ['', 'SOFIA', '2d', '10.0.0.0/8', 'AS2', '100', '5'],
      ['', '—', '1d', '—', '—', '100', '5'],
    ])
    expect(screen.getAllByLabelText('Active route')).toHaveLength(1)
    expect(cards()).toEqual([
      '10.1.0.0/16BURSAAS1Local Pref 200 · MED —',
      '10.0.0.0/8SOFIAAS2Local Pref 100 · MED 5',
      '—Local Pref 100 · MED 5',
    ])
  })

  it('leaves out metrics that are the same on every route', () => {
    render(<ResultBGP enriched={[]} result={{ raw: '', routes: [
      { ...base, via_default_route: false, local_pref: 100 },
      { ...base, via_default_route: false, local_pref: 100, best: undefined },
    ] }} />)
    expect(headers()).toEqual(['Best', 'Age', 'Prefix', 'AS Path'])
  })

  it('shows one metric without the other', () => {
    render(<ResultBGP enriched={[]} result={{ raw: '', routes: [{ ...base, via_default_route: false, med: 7 }] }} />)
    expect(headers()).toEqual(['Best', 'Age', 'Prefix', 'AS Path', 'MED'])
    expect(cards()).toEqual(['185.203.171.1/32MED 7'])
  })

  it('shows communities and matched rules, tolerating routes that carry neither', () => {
    const rule: CommunityRule = {
      id: 1, community: '65000:9', severity: 'info', message_i18n: 'Matched', scope: '', node_id: null,
      active: true, created_at: '', updated_at: '',
    }
    render(<ResultBGP enriched={[]} result={{ raw: '', routes: [
      { ...base, via_default_route: false, communities: ['65000:1'] },
      { ...base, via_default_route: false, best: undefined, communities: null as unknown as string[], matched_rules: [rule] },
      { ...base, via_default_route: false, best: undefined, as_path: null as unknown as number[], communities: null as unknown as string[] },
    ] }} />)
    expect(rows().map(row => row.at(-1))).toEqual(['65000:1', '65000:9', ''])
    // The narrow layout has no column header, so it labels the badges itself.
    expect(cards()[0]).toContain('COMMUNITIES65000:1')
    expect(cards()[2]).toBe('185.203.171.1/32')
  })
})
