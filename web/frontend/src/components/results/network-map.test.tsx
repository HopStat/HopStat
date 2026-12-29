import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, render, screen, fireEvent } from '@testing-library/react'
import { NetworkMap } from './network-map'
import type { NodeASPath } from '@/types/domain'

vi.mock('@/contexts/i18n-context', () => ({
  useI18n: () => ({
    locale: 'en',
    t: (key: string) =>
      ({
        'result.network_map': 'Network map',
        'result.via_default_route': 'Via default route',
      })[key] ?? key,
  }),
}))

const entries: NodeASPath[] = [
  { node_id: 1, node_name: 'BURSA', prefix: '8.8.8.0/24', as_path: [9121, 3356, 15169] },
  { node_id: 2, node_name: 'SOFIA', prefix: '8.8.8.0/24', as_path: [8866, 6939, 15169] },
]

function renderMap(props: Partial<React.ComponentProps<typeof NetworkMap>> = {}) {
  return render(<NetworkMap entries={entries} enriched={[]} {...props} />)
}

describe('NetworkMap', () => {
  it('renders nothing without a routed node', () => {
    const { container } = renderMap({ entries: [] })
    expect(container.querySelector('svg')).toBeNull()
  })

  it('draws a single node on its own', () => {
    renderMap({ entries: [entries[0]] })
    expect(screen.getByText('BURSA')).toBeTruthy()
  })

  it('draws one box per node plus the merged AS hops', () => {
    renderMap()
    expect(screen.getByText('BURSA')).toBeTruthy()
    expect(screen.getByText('SOFIA')).toBeTruthy()
    // The shared origin appears exactly once.
    expect(screen.getAllByText('AS15169')).toHaveLength(1)
    expect(screen.getByText('AS3356')).toBeTruthy()
  })

  it('highlights only the hovered node path', () => {
    const { container } = renderMap()
    const bursa = screen.getByText('BURSA').closest('g') as SVGGElement

    fireEvent.mouseEnter(bursa)
    const active = container.querySelectorAll('.network-map__edge.is-active')
    expect(active.length).toBeGreaterThan(0)
    // AS8866 belongs to the other node, so its edge must stay neutral.
    active.forEach(edge => expect(edge.getAttribute('class')).not.toContain('nm-c1'))

    fireEvent.mouseLeave(bursa)
    expect(container.querySelectorAll('.network-map__edge.is-active')).toHaveLength(0)
  })

  it('lights the route running through a hovered hop', () => {
    const { container } = renderMap()
    const hop = screen.getByText('AS6939').closest('g') as SVGGElement

    // AS6939 sits only on SOFIA's path, so hovering it traces SOFIA end to end.
    fireEvent.mouseEnter(hop)
    const active = container.querySelectorAll('.network-map__edge.is-active')
    expect(active.length).toBeGreaterThan(0)
    active.forEach(edge => expect(edge.getAttribute('class')).toContain('nm-c1'))

    fireEvent.mouseLeave(hop)
    expect(container.querySelectorAll('.network-map__edge.is-active')).toHaveLength(0)
  })

  it('keeps the focused route when hovering a hop it shares', () => {
    const { container } = renderMap({ queriedNodeId: 2 })

    // AS15169 is shared by both nodes; with SOFIA in focus its route must not jump to BURSA.
    fireEvent.mouseEnter(screen.getByText('AS15169').closest('g') as SVGGElement)
    const active = container.querySelectorAll('.network-map__edge.is-active')
    expect(active.length).toBeGreaterThan(0)
    active.forEach(edge => expect(edge.getAttribute('class')).toContain('nm-c0'))
    active.forEach(edge => expect(edge.getAttribute('class')).not.toContain('nm-c1'))
  })

  it('traces only the chain a hovered hop is part of, not everything its node holds', () => {
    const { container } = renderMap({
      entries: [
        { node_id: 1, node_name: 'BURSA', as_path: [9121, 3356, 15169], best: true },
        { node_id: 1, node_name: 'BURSA', as_path: [9121, 6939, 15169] },
        { node_id: 2, node_name: 'SOFIA', as_path: [8866, 15169], best: true },
      ],
    })
    const activeEdges = () => container.querySelectorAll('.network-map__edge.is-active')

    // AS6939 carries only BURSA's fallback: the fallback chain lights (node → AS9121 →
    // AS6939 → AS15169), the live route over AS3356 stays dark.
    fireEvent.mouseEnter(screen.getByText('AS6939').closest('g') as SVGGElement)
    expect(activeEdges()).toHaveLength(3)
    expect(container.querySelectorAll('.network-map__edge.is-active.is-alt')).toHaveLength(2)

    fireEvent.mouseLeave(screen.getByText('AS6939').closest('g') as SVGGElement)

    // AS3356 carries only the live route: same three edges on the selected chain, no backup.
    fireEvent.mouseEnter(screen.getByText('AS3356').closest('g') as SVGGElement)
    expect(activeEdges()).toHaveLength(3)
    expect(container.querySelectorAll('.network-map__edge.is-active.is-alt')).toHaveLength(0)
  })

  it('does not light a sibling fallback of the same node', () => {
    // The lg.dgn.plus case: one node holding two distinct fallbacks. Hovering a hop on
    // one of them must not light the other.
    const { container } = renderMap({
      entries: [
        { node_id: 3, node_name: 'ESENYURT', as_path: [43260, 201178, 13335], best: true },
        { node_id: 3, node_name: 'ESENYURT', as_path: [43260, 44901, 13335] },
        { node_id: 3, node_name: 'ESENYURT', as_path: [43260, 204457, 15924, 13335] },
      ],
    })

    fireEvent.mouseEnter(screen.getByText('AS15924').closest('g') as SVGGElement)
    // Node → AS43260 → AS204457 → AS15924 → AS13335: four edges, nothing else.
    expect(container.querySelectorAll('.network-map__edge.is-active')).toHaveLength(4)
    const sibling = screen.getByText('AS44901').closest('g') as SVGGElement
    expect(sibling.getAttribute('class')).not.toContain('is-active')
    const live = screen.getByText('AS201178').closest('g') as SVGGElement
    expect(live.getAttribute('class')).not.toContain('is-active')
  })

  it('prints the flag and AS name on the label instead of in a tooltip', () => {
    const { container } = renderMap({
      enriched: [{ asn: 15169, org_name: 'Google LLC', short_name: '', country_code: 'US', flag_emoji: '🇺🇸' }],
    })
    expect(screen.getByText('GOOGLE')).toBeTruthy()
    // The same flag source the rest of the app uses — emoji do not render everywhere.
    const flag = container.querySelector('image[href*="flagcdn.com"]')
    expect(flag?.getAttribute('href')).toContain('/us.png')
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('drops the flag when the lookup gave no country', () => {
    const { container } = renderMap({
      enriched: [{ asn: 15169, org_name: 'Google LLC', short_name: '', country_code: '', flag_emoji: '' }],
    })
    expect(screen.getByText('GOOGLE')).toBeTruthy()
    expect(container.querySelector('image')).toBeNull()
  })

  it('shows no popup for a node box or an AS box', () => {
    const { container } = renderMap()
    fireEvent.mouseEnter(screen.getByText('BURSA').closest('g') as SVGGElement)
    expect(screen.queryByRole('tooltip')).toBeNull()

    // Only node boxes are reachable by keyboard; an AS box activates nothing.
    expect(container.querySelectorAll('g[tabindex]')).toHaveLength(2)
  })

  it('leaves a node with no route off the diagram', () => {
    renderMap({
      entries: [...entries, { node_id: 3, node_name: 'DARK', no_route: true }],
    })
    expect(screen.queryByText('DARK')).toBeNull()
  })

  it('dashes backup paths and keeps the selected one solid', () => {
    const { container } = renderMap({
      entries: [
        { node_id: 1, node_name: 'BURSA', as_path: [9121, 3356, 15169], best: true },
        { node_id: 1, node_name: 'BURSA', as_path: [9121, 6939, 15169] },
        { node_id: 2, node_name: 'SOFIA', as_path: [8866, 15169], best: true },
      ],
    })
    const alt = container.querySelectorAll('.network-map__edge.is-alt')
    expect(alt.length).toBeGreaterThan(0)
    // The hop shared by the selected and the backup path is not itself a backup.
    expect(container.querySelectorAll('.network-map__edge').length).toBeGreaterThan(alt.length)
  })

  it('describes every node path for screen readers', () => {
    const { container } = renderMap()
    const desc = container.querySelector('desc')?.textContent ?? ''
    expect(desc).toContain('BURSA: AS9121 → AS3356 → AS15169')
    expect(desc).toContain('SOFIA: AS8866 → AS6939 → AS15169')
  })
})

describe('NetworkMap caption fitting', () => {
  const twoNodes = [
    { node_id: 1, node_name: 'A', as_path: [43260, 15169], best: true },
    { node_id: 2, node_name: 'B', as_path: [8866, 15169], best: true },
  ]
  const longOrg = [
    { asn: 43260, org_name: 'DGN Teknoloji Hizmetleri', short_name: '', country_code: 'TR', flag_emoji: '' },
  ]

  it('trims a long operator name so the caption stays inside its box', () => {
    const { container } = render(<NetworkMap entries={twoNodes} enriched={longOrg} />)

    const flag = container.querySelector('image')!
    const text = container.querySelector('.network-map__sub')!
    const captionLeft = Number(flag.getAttribute('x'))
    const captionRight =
      Number(text.getAttribute('x')) + (text.textContent?.length ?? 0) * 9 * 0.6

    const boxes = [...container.querySelectorAll('.network-map__box')].map(b => ({
      x: Number(b.getAttribute('x')),
      w: Number(b.getAttribute('width')),
    }))
    const owner = boxes.find(b => captionLeft >= b.x && captionLeft <= b.x + b.w)

    expect(owner).toBeTruthy()
    expect(captionRight).toBeLessThanOrEqual(owner!.x + owner!.w)
  })
})

describe('NetworkMap node selection', () => {
  const entries = [
    { node_id: 1, node_name: 'BURSA', as_path: [9121, 15169], best: true },
    { node_id: 2, node_name: 'SOFIA', as_path: [8866, 15169], best: true },
  ]

  it('re-runs the query from a clicked node', () => {
    const onNodeSelect = vi.fn()
    render(<NetworkMap entries={entries} enriched={[]} onNodeSelect={onNodeSelect} />)

    fireEvent.click(screen.getByText('SOFIA').closest('g') as SVGGElement)
    expect(onNodeSelect).toHaveBeenCalledWith(2)
  })

  it('answers the keyboard too', () => {
    const onNodeSelect = vi.fn()
    render(<NetworkMap entries={entries} enriched={[]} onNodeSelect={onNodeSelect} />)

    const box = screen.getByText('BURSA').closest('g') as SVGGElement
    fireEvent.keyDown(box, { key: 'Enter' })
    expect(onNodeSelect).toHaveBeenCalledWith(1)

    fireEvent.keyDown(box, { key: 'a' })
    expect(onNodeSelect).toHaveBeenCalledTimes(1)
  })

  it('leaves AS hops inert', () => {
    const onNodeSelect = vi.fn()
    const { container } = render(
      <NetworkMap entries={entries} enriched={[]} onNodeSelect={onNodeSelect} />,
    )

    fireEvent.click(screen.getByText('AS15169').closest('g') as SVGGElement)
    expect(onNodeSelect).not.toHaveBeenCalled()
    // Only the node boxes advertise themselves as actionable.
    expect(container.querySelectorAll('g[role="button"]')).toHaveLength(2)
  })
})

describe('NetworkMap focus and captions', () => {
  it('sets a default-route path apart', () => {
    const { container } = renderMap({ entries: [{ ...entries[0], via_default_route: true }, entries[1]] })
    // BURSA's three edges, and none of SOFIA's.
    expect(container.querySelectorAll('.network-map__edge.is-default')).toHaveLength(3)
    expect(container.querySelectorAll('.network-map__edge')).toHaveLength(6)
  })

  it('traces a node focused from the keyboard until it loses focus', () => {
    const { container } = renderMap()
    const box = screen.getByText('SOFIA').closest('g') as SVGGElement
    const active = () => container.querySelectorAll('.network-map__edge.is-active')

    fireEvent.focus(box)
    expect(active()).toHaveLength(3)
    fireEvent.blur(box)
    expect(active()).toHaveLength(0)
  })

  it('stays traceable but not actionable without a select handler', () => {
    const { container } = renderMap()
    const box = screen.getByText('BURSA').closest('g') as SVGGElement
    fireEvent.click(box)
    fireEvent.keyDown(box, { key: ' ' })
    expect(container.querySelector('[role="button"]')).toBeNull()
  })

  it('traces a hop no node routes over live through the node that holds it', () => {
    const { container } = renderMap({
      entries: [
        { node_id: 1, node_name: 'BURSA', as_path: [9121, 15169], best: true },
        { node_id: 1, node_name: 'BURSA', as_path: [6939, 15169] },
      ],
    })
    fireEvent.mouseEnter(screen.getByText('AS6939').closest('g') as SVGGElement)
    expect(container.querySelectorAll('.network-map__edge.is-active')).toHaveLength(2)
  })

  it('falls back to the country code when the operator name is unknown', () => {
    const { container } = renderMap({
      enriched: [{ asn: 15169, org_name: '', short_name: '', country_code: 'US', flag_emoji: '' }],
    })
    expect(container.querySelector('.network-map__sub')?.textContent).toBe('US')
    expect(container.querySelector('image')?.getAttribute('href')).toContain('/us.png')
  })
})

describe('NetworkMap sizing', () => {
  let resize: ((width: number) => void) | undefined
  const disconnect = vi.fn()

  beforeEach(() => {
    resize = undefined
    disconnect.mockClear()
    vi.stubGlobal('ResizeObserver', class {
      constructor(callback: (entries: { contentRect: { width: number } }[]) => void) {
        resize = width => act(() => callback([{ contentRect: { width } }]))
      }
      observe() {}
      disconnect = disconnect
    })
  })

  const svgWidth = (container: HTMLElement) => Number(container.querySelector('svg')?.getAttribute('width'))

  it('never scales past full size, and shrinks to fit a narrower panel', () => {
    const { container, unmount } = renderMap()
    const full = svgWidth(container)
    resize!(5000)
    expect(svgWidth(container)).toBe(full)
    resize!(530)
    expect(svgWidth(container)).toBeLessThanOrEqual(530)
    unmount()
    expect(disconnect).toHaveBeenCalled()
  })

  it('stops shrinking while the labels are still legible', () => {
    const { container } = renderMap()
    resize!(10)
    const natural = Number(container.querySelector('svg')!.getAttribute('viewBox')!.split(' ')[2])
    expect(svgWidth(container)).toBeCloseTo(natural * 0.4)
  })

  it('measures the panel even when the paths arrive after it mounted', () => {
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(300)
    const { container, rerender } = renderMap({ entries: [] })
    rerender(<NetworkMap entries={entries} enriched={[]} />)
    expect(svgWidth(container)).toBeLessThanOrEqual(300)
    expect(resize).toBeDefined()
  })

  it('uses the first measurement where ResizeObserver is missing', () => {
    vi.stubGlobal('ResizeObserver', undefined)
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(300)
    const { container } = renderMap()
    expect(svgWidth(container)).toBeLessThanOrEqual(300)
  })
})
