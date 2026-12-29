import { describe, expect, it } from 'vitest'
import { buildNetworkGraph, fitCaption, isBackupFor, COMPACT_LAYOUT, SUB_ADVANCE, WIDE_LAYOUT } from './network-graph'
import type { NodeASPath } from '@/types/domain'

function entry(id: number, name: string, path: number[], extra: Partial<NodeASPath> = {}): NodeASPath {
  return { node_id: id, node_name: name, as_path: path, prefix: '8.8.8.0/24', ...extra }
}

const colOf = (g: ReturnType<typeof buildNetworkGraph>, key: string) =>
  g!.vertices.find(v => v.key === key)!.col

describe('buildNetworkGraph', () => {
  it('needs at least one routed node', () => {
    expect(buildNetworkGraph(undefined, [])).toBeNull()
    expect(buildNetworkGraph([], [])).toBeNull()
    expect(buildNetworkGraph([entry(1, 'A', [], { no_route: true })], [])).toBeNull()

    // The map replaced the single-path AS map, so one node is a valid diagram.
    const single = buildNetworkGraph([entry(1, 'A', [9121, 15169])], [])!
    expect(single.vertices.filter(v => v.kind === 'node')).toHaveLength(1)
    expect(single.edges).toHaveLength(2)
  })

  it('merges a shared hop into one vertex and keeps both branches', () => {
    const graph = buildNetworkGraph([
      entry(1, 'BURSA', [9121, 3356, 15169]),
      entry(2, 'SOFIA', [8866, 6939, 15169]),
    ], [])!

    const origin = graph.vertices.filter(v => v.asn === 15169)
    expect(origin).toHaveLength(1)
    expect(origin[0].nodeIds.sort()).toEqual([1, 2])

    expect(graph.vertices.filter(v => v.kind === 'node')).toHaveLength(2)
    // Two 3-hop paths that only share the origin: 6 distinct edges.
    expect(graph.edges).toHaveLength(6)
    expect(graph.edges.every(e => e.nodeIds.length === 1 || e.nodeIds.length === 2)).toBe(true)
  })

  it('shares a common prefix then diverges', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [9121, 3356, 15169]),
      entry(2, 'B', [9121, 3356, 20940]),
    ], [])!

    const shared = graph.edges.find(e => e.from === 'as:9121' && e.to === 'as:3356')!
    expect(shared.nodeIds.sort()).toEqual([1, 2])
    expect(graph.vertices.filter(v => v.asn === 9121)).toHaveLength(1)
    // Two distinct origins, both terminal.
    expect(graph.edges.filter(e => e.from === 'as:3356')).toHaveLength(2)
  })

  it('keeps every edge pointing left to right when paths differ in length', () => {
    const graph = buildNetworkGraph([
      entry(1, 'short', [9121, 15169]),
      entry(2, 'long', [8866, 6939, 3356, 174, 15169]),
      entry(3, 'mid', [8866, 1299, 15169]),
    ], [])!

    for (const edge of graph.edges) {
      expect(colOf(graph, edge.from)).toBeLessThan(colOf(graph, edge.to))
    }
    // Node boxes are pinned to the left, the shared origin lands rightmost.
    expect(graph.vertices.filter(v => v.kind === 'node').every(v => v.col === 0)).toBe(true)
    const maxCol = Math.max(...graph.vertices.map(v => v.col))
    expect(colOf(graph, 'as:15169')).toBe(maxCol)
  })

  it('collapses prepends and drops non-consecutive repeats', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [9121, 9121, 9121, 3356, 15169]),
      entry(2, 'B', [8866, 3356, 15169]),
    ], [])!

    const prepended = graph.vertices.find(v => v.asn === 9121)!
    expect(prepended.count).toBe(3)
    expect(prepended.label).toBe('3×AS9121')

    // A poisoned path revisiting an AS must not create a second vertex or a cycle.
    const poisoned = buildNetworkGraph([
      entry(1, 'A', [9121, 3356, 9121, 15169]),
      entry(2, 'B', [8866, 15169]),
    ], [])!
    expect(poisoned.vertices.filter(v => v.asn === 9121)).toHaveLength(1)
    for (const edge of poisoned.edges) {
      expect(colOf(poisoned, edge.from)).toBeLessThan(colOf(poisoned, edge.to))
    }
  })

  it('refuses an edge that would close a cycle across two nodes', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [3356, 6939, 15169]),
      entry(2, 'B', [6939, 3356, 15169]),
    ], [])!

    const forward = graph.edges.some(e => e.from === 'as:3356' && e.to === 'as:6939')
    const backward = graph.edges.some(e => e.from === 'as:6939' && e.to === 'as:3356')
    expect(forward && backward).toBe(false)
    expect(graph.vertices.length).toBeGreaterThan(0)
  })

  it('leaves nodes with no route off the diagram', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [9121, 15169]),
      entry(2, 'B', [8866, 15169]),
      entry(3, 'DARK', [], { no_route: true }),
      entry(4, 'EMPTY', []),
    ], [])!

    expect(graph.vertices.filter(v => v.kind === 'node').map(v => v.label)).toEqual(['A', 'B'])
  })

  it('carries enrichment and default-route context onto the vertices', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [9121, 15169], { via_default_route: true, prefix: '8.8.8.8/32' }),
      entry(2, 'B', [8866, 15169]),
    ], [
      { asn: 15169, org_name: 'Google LLC', short_name: '', country_code: 'US', flag_emoji: '🇺🇸' },
    ])!

    const origin = graph.vertices.find(v => v.asn === 15169)!
    expect(origin.org).toBe('GOOGLE')
    expect(origin.cc).toBe('US')

    const box = graph.vertices.find(v => v.kind === 'node' && v.nodeId === 1)!
    expect(box.viaDefaultRoute).toBe(true)
    expect(box.prefix).toBe('8.8.8.8/32')
    expect(graph.edges.find(e => e.from === 'n:1')!.viaDefaultRoute).toBe(true)
  })

  it('produces stable geometry across repeated calls', () => {
    const build = () => buildNetworkGraph([
      entry(1, 'A', [9121, 3356, 15169]),
      entry(2, 'B', [8866, 6939, 15169]),
      entry(3, 'C', [8866, 3356, 15169]),
    ], [])!

    const first = build()
    const second = build()
    expect(second.vertices.map(v => [v.key, v.col, v.row])).toEqual(first.vertices.map(v => [v.key, v.col, v.row]))
    expect(second.width).toBe(first.width)
    expect(second.height).toBe(first.height)
    expect(first.width).toBeGreaterThan(WIDE_LAYOUT.boxW)
  })

  it('caps the node count so the diagram stays a diagram', () => {
    const many = Array.from({ length: 30 }, (_, i) => entry(i + 1, `N${i}`, [1000 + i, 15169]))
    const graph = buildNetworkGraph(many, [])!
    expect(graph.vertices.filter(v => v.kind === 'node')).toHaveLength(24)
  })
})

describe('buildNetworkGraph queried node', () => {
  it('puts the queried node first so it leads the rows and colours', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [9121, 15169]),
      entry(2, 'B', [8866, 15169]),
      entry(3, 'C', [1299, 15169]),
    ], [], { queriedNodeId: 3 })!

    const boxes = graph.vertices.filter(v => v.kind === 'node').sort((a, b) => a.row - b.row)
    expect(boxes.map(v => v.label)).toEqual(['C', 'A', 'B'])
  })

  it('ignores a queried node that has no route on the map', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [9121, 15169]),
      entry(2, 'B', [8866, 15169]),
    ], [], { queriedNodeId: 99 })!

    const boxes = graph.vertices.filter(v => v.kind === 'node').sort((a, b) => a.row - b.row)
    expect(boxes.map(v => v.label)).toEqual(['A', 'B'])
  })
})

describe('buildNetworkGraph backup paths', () => {
  it('draws a node’s backup path and marks only its own edges as alternate', () => {
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'A', as_path: [9121, 3356, 15169], best: true },
      { node_id: 1, node_name: 'A', as_path: [9121, 6939, 15169] },
      { node_id: 2, node_name: 'B', as_path: [8866, 15169], best: true },
    ], [])!

    // One box per node, not per path.
    expect(graph.vertices.filter(v => v.kind === 'node')).toHaveLength(2)
    // The backup's own hop is present.
    expect(graph.vertices.some(v => v.asn === 6939)).toBe(true)

    // Both of node 1's paths leave through this edge, so it is not a fallback for it.
    const shared = graph.edges.find(e => e.from === 'n:1' && e.to === 'as:9121')!
    expect(isBackupFor(shared, 1)).toBe(false)
    const backup = graph.edges.find(e => e.from === 'as:9121' && e.to === 'as:6939')!
    expect(isBackupFor(backup, 1)).toBe(true)
    const selected = graph.edges.find(e => e.from === 'as:9121' && e.to === 'as:3356')!
    expect(isBackupFor(selected, 1)).toBe(false)
  })

  it('keeps a node whose only path is a backup on the map', () => {
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'A', as_path: [9121, 15169], best: true },
      { node_id: 2, node_name: 'B', as_path: [8866, 15169] },
    ], [])!

    expect(graph.vertices.filter(v => v.kind === 'node')).toHaveLength(2)
    expect(isBackupFor(graph.edges.find(e => e.from === 'n:2')!, 2)).toBe(true)
  })

  it('counts nodes, not paths, against the node cap', () => {
    const many = Array.from({ length: 30 }, (_, i) => ([
      { node_id: i + 1, node_name: `N${i}`, as_path: [1000 + i, 15169], best: true },
      { node_id: i + 1, node_name: `N${i}`, as_path: [2000 + i, 15169] },
    ])).flat()
    const graph = buildNetworkGraph(many, [])!
    expect(graph.vertices.filter(v => v.kind === 'node')).toHaveLength(24)
  })
})

describe('buildNetworkGraph layout', () => {
  const entries = [
    { node_id: 1, node_name: 'A', as_path: [9121, 3356, 15169], best: true },
    { node_id: 2, node_name: 'B', as_path: [8866, 6939, 15169], best: true },
  ]

  it('narrows the geometry in compact mode so less shrinking is needed', () => {
    const wide = buildNetworkGraph(entries, [])!
    const compact = buildNetworkGraph(entries, [], { compact: true })!

    expect(wide.layout).toEqual(WIDE_LAYOUT)
    expect(compact.layout).toEqual(COMPACT_LAYOUT)
    expect(compact.width).toBeLessThan(wide.width)
    expect(compact.height).toBeLessThan(wide.height)
  })

  it('keeps the same graph, only smaller', () => {
    const wide = buildNetworkGraph(entries, [])!
    const compact = buildNetworkGraph(entries, [], { compact: true })!

    expect(compact.vertices.map(v => v.key)).toEqual(wide.vertices.map(v => v.key))
    expect(compact.edges.map(e => e.key)).toEqual(wide.edges.map(e => e.key))
    expect(compact.vertices.map(v => [v.col, v.row])).toEqual(wide.vertices.map(v => [v.col, v.row]))
  })
})

describe('buildNetworkGraph vertical layout', () => {
  const entries = [
    { node_id: 1, node_name: 'A', as_path: [9121, 3356, 15169], best: true },
    { node_id: 2, node_name: 'B', as_path: [8866, 3356, 15169], best: true },
  ]

  it('runs paths downwards and spreads siblings sideways', () => {
    const across = buildNetworkGraph(entries, [])!
    const down = buildNetworkGraph(entries, [], { vertical: true })!

    expect(across.vertical).toBe(false)
    expect(down.vertical).toBe(true)
    // Same graph, transposed: taller than it is wide, where the horizontal one is wider.
    expect(down.height).toBeGreaterThan(across.height)
    expect(down.width).toBeLessThan(across.width)

    // Depth now increases downwards, and the shared hop sits below both node boxes.
    const box = down.vertices.find(v => v.key === 'n:1')!
    const shared = down.vertices.find(v => v.asn === 3356)!
    const origin = down.vertices.find(v => v.asn === 15169)!
    expect(shared.y).toBeGreaterThan(box.y)
    expect(origin.y).toBeGreaterThan(shared.y)
  })

  it('connects boxes bottom to top', () => {
    const down = buildNetworkGraph(entries, [], { vertical: true })!
    const edge = down.edges.find(e => e.from === 'n:1')!
    const from = down.vertices.find(v => v.key === edge.from)!
    // The path starts at the horizontal centre of the box, not its right edge.
    expect(edge.d.startsWith(`M ${from.x + down.layout.boxW / 2} `)).toBe(true)
  })
})

describe('fitCaption', () => {
  it('keeps a name that already fits', () => {
    expect(fitCaption('GOOGLE', 100)).toBe('GOOGLE')
  })

  it('trims at a word boundary when the box is too narrow', () => {
    // COMPACT_LAYOUT box minus the flag leaves room for about twelve characters.
    expect(fitCaption('DGN TEKNOLOJI', 12 * SUB_ADVANCE)).toBe('DGN')
  })

  it('cuts mid-word only when there is no earlier boundary', () => {
    expect(fitCaption('TEKNOLOJIHIZMET', 6 * SUB_ADVANCE)).toBe('TEKNOL')
    expect(fitCaption('A LONGNAME', 6 * SUB_ADVANCE)).toBe('A LONG')
  })

  it('gives up when there is no room at all', () => {
    expect(fitCaption('GOOGLE', 2)).toBe('')
  })
})

describe('buildNetworkGraph backup hops', () => {
  it('marks a hop only the backup route passes through', () => {
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'A', as_path: [9121, 3356, 15169], best: true },
      { node_id: 1, node_name: 'A', as_path: [9121, 6939, 15169] },
    ], [])!

    const onlyBackup = graph.vertices.find(v => v.asn === 6939)!
    const onSelected = graph.vertices.find(v => v.asn === 3356)!
    const shared = graph.vertices.find(v => v.asn === 15169)!
    const box = graph.vertices.find(v => v.kind === 'node')!

    expect(isBackupFor(onlyBackup, 1)).toBe(true)
    expect(isBackupFor(onSelected, 1)).toBe(false)
    // The origin is reached by both, so it is not a backup hop.
    expect(isBackupFor(shared, 1)).toBe(false)
    expect(isBackupFor(box, 1)).toBe(false)
  })

  it('clears the backup mark when another node selects that hop', () => {
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'A', as_path: [9121, 6939, 15169] },
      { node_id: 2, node_name: 'B', as_path: [8866, 6939, 15169], best: true },
    ], [])!

    // For B it is the live path; for A it is only a fallback.
    const hop = graph.vertices.find(v => v.asn === 6939)!
    expect(isBackupFor(hop, 2)).toBe(false)
    expect(isBackupFor(hop, 1)).toBe(true)
  })
})

describe('isBackupFor with a shared edge', () => {
  // The live shape that made this necessary: ESENYURT falls back over the very hop BURSA
  // uses as its live path.
  const entries = [
    { node_id: 1, node_name: 'BURSA', as_path: [43260, 204457, 15169], best: true },
    { node_id: 2, node_name: 'ESENYURT', as_path: [43260, 44901, 15169], best: true },
    { node_id: 2, node_name: 'ESENYURT', as_path: [43260, 204457, 15169] },
  ]

  it('calls the same edge live for one node and a fallback for the other', () => {
    const graph = buildNetworkGraph(entries, [])!
    const contested = graph.edges.find(e => e.from === 'as:43260' && e.to === 'as:204457')!

    expect(isBackupFor(contested, 1)).toBe(false)
    expect(isBackupFor(contested, 2)).toBe(true)

    const esenyurtLive = graph.edges.find(e => e.from === 'as:43260' && e.to === 'as:44901')!
    expect(isBackupFor(esenyurtLive, 2)).toBe(false)
  })

  it('treats a hop as live when nothing is in focus and any node routes over it', () => {
    const graph = buildNetworkGraph(entries, [])!
    const contested = graph.edges.find(e => e.from === 'as:43260' && e.to === 'as:204457')!
    expect(isBackupFor(contested, null)).toBe(false)
  })
})

describe('isBackupFor outside the focused node', () => {
  // The live shape behind "why is BELCLOUD on this map": three nodes reach the target
  // directly, and only SOFIA also holds a fallback through AS44901.
  const entries = [
    { node_id: 1, node_name: 'ESENYURT', as_path: [43260, 201178], best: true },
    { node_id: 2, node_name: 'BURSA', as_path: [43260, 201178], best: true },
    { node_id: 3, node_name: 'SOFIA', as_path: [43260, 201178], best: true },
    { node_id: 3, node_name: 'SOFIA', as_path: [43260, 44901, 201178] },
  ]

  it('marks a hop no node routes over live as a fallback, whoever is in focus', () => {
    const graph = buildNetworkGraph(entries, [], { queriedNodeId: 1 })!
    const intoBelcloud = graph.edges.find(e => e.from === 'as:43260' && e.to === 'as:44901')!
    const belcloud = graph.vertices.find(v => v.asn === 44901)!

    // Focused on ESENYURT, which never touches this hop.
    expect(isBackupFor(intoBelcloud, 1)).toBe(true)
    expect(isBackupFor(belcloud, 1)).toBe(true)
    // And for the node that actually holds it as a fallback.
    expect(isBackupFor(intoBelcloud, 3)).toBe(true)
  })

  it('still calls the shared live hop a live one', () => {
    const graph = buildNetworkGraph(entries, [], { queriedNodeId: 1 })!
    const shared = graph.edges.find(e => e.from === 'as:43260' && e.to === 'as:201178')!

    expect(isBackupFor(shared, 1)).toBe(false)
    expect(isBackupFor(shared, 3)).toBe(false)
    expect(isBackupFor(shared, null)).toBe(false)
  })
})

describe('edges that skip a column', () => {
  it('runs straight when the row it crosses is clear', () => {
    // The live shape: four nodes reach the target directly, so the fallback hop settles on
    // its own row and the live edge has nothing to avoid.
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'ESENYURT', as_path: [43260, 201178], best: true },
      { node_id: 2, node_name: 'BURSA', as_path: [43260, 201178], best: true },
      { node_id: 3, node_name: 'LEVENT', as_path: [43260, 201178], best: true },
      { node_id: 4, node_name: 'SOFIA', as_path: [43260, 201178], best: true },
      { node_id: 4, node_name: 'SOFIA', as_path: [43260, 44901, 201178] },
    ], [])!

    const direct = graph.edges.find(e => e.from === 'as:43260' && e.to === 'as:201178')!
    const from = graph.vertices.find(v => v.key === 'as:43260')!
    const to = graph.vertices.find(v => v.key === 'as:201178')!
    const belcloud = graph.vertices.find(v => v.asn === 44901)!

    expect(to.col - from.col).toBeGreaterThan(1)
    expect(belcloud.row).not.toBe(from.row)
    expect(direct.d).toContain(' L ')
  })

  it('bows only around a box standing in its way', () => {
    // Two nodes share the origin, and the middle hop lands on the same row as the edge
    // that skips it.
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'A', as_path: [100, 300, 900], best: true },
      { node_id: 2, node_name: 'B', as_path: [100, 900], best: true },
    ], [])!

    const skipping = graph.edges.find(e => e.from === 'as:100' && e.to === 'as:900')!
    const middle = graph.vertices.find(v => v.asn === 300)!
    const from = graph.vertices.find(v => v.asn === 100)!

    if (middle.row === from.row) {
      expect(skipping.d).toContain('C')
      expect(skipping.d).not.toContain(' L ')
    } else {
      expect(skipping.d).toContain(' L ')
    }
  })
})

describe('hop placement', () => {
  it('drops a hop only the last node uses down beside it', () => {
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'ESENYURT', as_path: [43260, 201178], best: true },
      { node_id: 2, node_name: 'BURSA', as_path: [43260, 201178], best: true },
      { node_id: 3, node_name: 'LEVENT', as_path: [43260, 201178], best: true },
      { node_id: 4, node_name: 'SOFIA', as_path: [43260, 201178], best: true },
      { node_id: 4, node_name: 'SOFIA', as_path: [43260, 44901, 201178] },
    ], [], { queriedNodeId: 1 })!

    const sofia = graph.vertices.find(v => v.nodeId === 4)!
    const belcloud = graph.vertices.find(v => v.asn === 44901)!
    const hub = graph.vertices.find(v => v.asn === 43260)!

    // Only SOFIA reaches it, so it sits on SOFIA's row rather than at the top.
    expect(belcloud.row).toBe(sofia.row)
    // The hub every node crosses stays in the middle of the fan.
    expect(hub.row).toBeGreaterThan(0)
    expect(hub.row).toBeLessThan(sofia.row)
  })

  it('pushes a colliding hop to the next free row instead of overlapping', () => {
    const graph = buildNetworkGraph([
      { node_id: 1, node_name: 'A', as_path: [100, 999], best: true },
      { node_id: 2, node_name: 'B', as_path: [200, 999], best: true },
    ], [])!

    const first = graph.vertices.find(v => v.asn === 100)!
    const second = graph.vertices.find(v => v.asn === 200)!
    expect(first.col).toBe(second.col)
    expect(first.row).not.toBe(second.row)
  })
})

describe('layout spacing', () => {
  const entries = [
    { node_id: 1, node_name: 'A', as_path: [43260, 201178], best: true },
    { node_id: 2, node_name: 'B', as_path: [43260, 201178], best: true },
    { node_id: 3, node_name: 'C', as_path: [43260, 201178], best: true },
    { node_id: 4, node_name: 'D', as_path: [43260, 201178], best: true },
  ]

  it('centres a hop every node crosses on the middle of the fan', () => {
    const graph = buildNetworkGraph(entries, [])!
    const boxes = graph.vertices.filter(v => v.kind === 'node')
    const hub = graph.vertices.find(v => v.asn === 43260)!

    const middle = (Math.min(...boxes.map(v => v.y)) + Math.max(...boxes.map(v => v.y))) / 2
    expect(hub.y).toBe(middle)
  })

  it('leaves room between the node column and the first hop', () => {
    const graph = buildNetworkGraph(entries, [])!
    const box = graph.vertices.find(v => v.kind === 'node')!
    const hub = graph.vertices.find(v => v.asn === 43260)!

    const gap = hub.x - (box.x + graph.layout.boxW)
    expect(gap).toBe(graph.layout.colW - graph.layout.boxW + graph.layout.nodeGap)
    expect(graph.layout.nodeGap).toBeGreaterThan(0)
  })
})

describe('edges crossing a column', () => {
  /** Samples a drawn connector — any run of `M`, `L` and `C` segments — as points. */
  function samplePath(d: string): [number, number][] {
    const tokens = d.match(/[MLC]|-?\d+(\.\d+)?/g)!
    const points: [number, number][] = []
    let at: [number, number] = [0, 0]
    let i = 0
    while (i < tokens.length) {
      const cmd = tokens[i++]
      const take = (n: number) => tokens.slice(i, (i += n)).map(Number)
      if (cmd === 'M') {
        const [x, y] = take(2)
        at = [x, y]
        points.push(at)
      } else if (cmd === 'L') {
        const [x, y] = take(2)
        for (let s = 1; s <= 64; s++) points.push([at[0] + (x - at[0]) * s / 64, at[1] + (y - at[1]) * s / 64])
        at = [x, y]
      } else {
        const [x1, y1, x2, y2, x3, y3] = take(6)
        const [x0, y0] = at
        for (let s = 1; s <= 64; s++) {
          const t = s / 64
          const u = 1 - t
          points.push([
            u * u * u * x0 + 3 * u * u * t * x1 + 3 * u * t * t * x2 + t * t * t * x3,
            u * u * u * y0 + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t * t * t * y3,
          ])
        }
        at = [x3, y3]
      }
    }
    return points
  }

  /** Edges that pass through a box other than their own two ends. */
  function crossings(graph: NonNullable<ReturnType<typeof buildNetworkGraph>>) {
    const { boxW, boxH } = graph.layout
    const hits: string[] = []
    for (const edge of graph.edges) {
      for (const box of graph.vertices) {
        if (box.key === edge.from || box.key === edge.to) continue
        const left = graph.vertical ? box.x : box.x
        const top = graph.vertical ? box.y - boxH / 2 : box.y - boxH / 2
        if (samplePath(edge.d).some(([x, y]) => x > left && x < left + boxW && y > top && y < top + boxH)) {
          hits.push(`${edge.key} through ${box.label}`)
        }
      }
    }
    return hits
  }

  // The shape from the field: one node's fallback skips a column whose only hop sits
  // between the rows that edge runs across.
  const field = [
    { node_id: 1, node_name: 'Radore-01', as_path: [201178, 9121, 15169], best: true },
    { node_id: 1, node_name: 'Radore-01', as_path: [201178, 34984, 15169] },
    { node_id: 1, node_name: 'Radore-01', as_path: [201178, 47697, 15169] },
    { node_id: 2, node_name: 'Equinix-01', as_path: [201178, 204457, 15169], best: true },
    { node_id: 3, node_name: 'Radore-02', as_path: [201178, 204457, 15169], best: true },
    { node_id: 4, node_name: 'Sofia-01', as_path: [201178, 4849, 4849, 47697, 15169], best: true },
    { node_id: 5, node_name: 'Sofia-02', as_path: [201178, 4849, 4849, 47697, 15169] },
  ]

  it('keeps every hop clear of the edges that skip its column', () => {
    for (const opts of [{}, { compact: true }, { vertical: true }, { compact: true, vertical: true }]) {
      expect(crossings(buildNetworkGraph(field, [], { queriedNodeId: 1, ...opts })!)).toEqual([])
    }
  })

  it('moves a hop off a skipping edge rather than drawing through it', () => {
    // N2's live edge runs from its box to 700 two columns away, and 400 — the first hop
    // of its own fallback — would sit right on that line.
    const entries = [
      { node_id: 1, node_name: 'N1', as_path: [600, 900], best: true },
      { node_id: 2, node_name: 'N2', as_path: [700, 900], best: true },
      { node_id: 2, node_name: 'N2', as_path: [400, 600, 900] },
    ]
    for (const opts of [{}, { compact: true }, { vertical: true }]) {
      expect(crossings(buildNetworkGraph(entries, [], opts)!)).toEqual([])
    }
  })

  it('routes a same-row edge through the gap between rows, clear of the boxes it passes', () => {
    // N1's fallback starts at 100, three columns away on N1's own row, past 200 and 500.
    const entries = [
      { node_id: 1, node_name: 'N1', as_path: [200, 500, 100, 900], best: true },
      { node_id: 1, node_name: 'N1', as_path: [100, 700, 900] },
      { node_id: 2, node_name: 'N2', as_path: [400, 900], best: true },
    ]
    for (const opts of [{}, { compact: true }, { vertical: true }]) {
      const graph = buildNetworkGraph(entries, [], opts)!
      expect(crossings(graph)).toEqual([])
      expect(graph.edges.find(e => e.from === 'n:1' && e.to === 'as:100')!.d).toContain(' L ')
    }
  })
})

describe('irregular input', () => {
  it('skips an entry without a path and works without AS names', () => {
    const graph = buildNetworkGraph([entry(1, 'A', [100]), { node_id: 2, node_name: 'B' }], undefined)!
    expect(graph.vertices.map(v => v.key)).toEqual(['n:1', 'as:100'])
    expect(graph.vertices[1]).toMatchObject({ org: '', cc: '', flag: '' })
  })

  it('drops the prepend count when paths disagree on it', () => {
    const graph = buildNetworkGraph([entry(1, 'A', [100, 100, 900]), entry(2, 'B', [100, 900])], [])!
    expect(graph.vertices.find(v => v.asn === 100)).toMatchObject({ count: 1, label: 'AS100' })
  })

  it('marks a shared edge as a default route only when every path takes it that way', () => {
    const viaDefault = (second: boolean) => buildNetworkGraph([
      entry(1, 'A', [100, 900], { via_default_route: true }),
      entry(2, 'B', [100, 900], { via_default_route: second }),
    ], [])!.edges.find(e => e.key === 'as:100|as:900')!.viaDefaultRoute
    expect(viaDefault(true)).toBe(true)
    expect(viaDefault(false)).toBe(false)
  })

  it('lists a chain once when a node reports two live routes', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [100, 900], { best: true }),
      entry(1, 'A', [100, 900], { best: true }),
    ], [])!
    expect(graph.vertices.find(v => v.asn === 900)!.paths).toEqual(['1|live'])
    expect(graph.edges.every(e => e.paths.length === 1)).toBe(true)
  })

  it('still places every hop when nodes disagree on the order in a circle', () => {
    const graph = buildNetworkGraph([
      entry(1, 'A', [100, 200]), entry(2, 'B', [200, 300]), entry(3, 'C', [300, 100]),
    ], [])!
    expect(graph.vertices).toHaveLength(6)
    expect(graph.edges).toHaveLength(6)
    for (const v of graph.vertices) {
      expect(v.kind === 'node' ? v.col === 0 : v.col >= 1).toBe(true)
    }
    expect(graph.edges.every(e => e.d.startsWith('M ') && !e.d.includes('NaN'))).toBe(true)
  })
})
