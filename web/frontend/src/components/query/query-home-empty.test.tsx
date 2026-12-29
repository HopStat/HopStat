import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import { QueryHomeEmpty } from './query-home-empty'
import { listQueryHistory, type QueryHistoryRecord } from '@/lib/query-history-db'
import { mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'
import type { Node } from '@/types/domain'

vi.mock('@/lib/query-history-db', () => ({ listQueryHistory: vi.fn() }))

const dual = { id: 1, name: 'Istanbul' } as Node
const v6 = { id: 2, name: 'Six', address_family: 'ipv6' } as Node

function entry(target: string, command = 'ping', nodeId = 1, nodeName = 'Istanbul'): QueryHistoryRecord {
  return { key: `${command}|${nodeId}|${target}`, target, command, nodeId, nodeName, usedAt: 1 }
}

async function setup(quick: unknown, history: QueryHistoryRecord[] = [], props = {}) {
  vi.mocked(listQueryHistory).mockResolvedValue(history)
  mockApi({ 'GET /api/v1/quick-queries': quick as object })
  const onQuickStart = vi.fn()
  const view = renderApp(<QueryHomeEmpty onQuickStart={onQuickStart} {...props} />)
  await act(async () => {})
  return { ...view, onQuickStart }
}

describe('QueryHomeEmpty', () => {
  beforeEach(() => { vi.mocked(listQueryHistory).mockReset() })

  it('lists the quick queries and starts the clicked one', async () => {
    const { onQuickStart } = await setup({
      data: [
        { id: 1, command: 'bgp_route', target: '1.1.1.0/24', name: 'Cloudflare', node_id: 2 },
        { id: 2, command: 'mtr', target: '8.8.8.8', name: '' },
      ],
    })
    const [first, second] = screen.getAllByRole('button')
    expect(first.textContent).toBe('BGPRoute origin and AS path lookup1.1.1.0/24Cloudflare')
    expect(second.textContent).toBe('mtr8.8.8.8')
    expect(screen.queryByText('Recent queries')).toBeNull()
    fireEvent.click(first)
    fireEvent.click(second)
    expect(onQuickStart.mock.calls).toEqual([['bgp_route', '1.1.1.0/24', 2], ['mtr', '8.8.8.8', null]])
  })

  it('lists recent queries once each, without quick queries', async () => {
    const { onQuickStart } = await setup({ data: null }, [
      entry('8.8.8.8'), entry('8.8.8.8', 'ping', 2, 'Six'), entry('9.9.9.9', 'mtr', 0, ''),
    ])
    const buttons = screen.getAllByRole('button')
    expect(buttons.map(b => b.textContent)).toEqual(['8.8.8.8Ping · Istanbul', '9.9.9.9mtr'])
    buttons.forEach(b => fireEvent.click(b))
    expect(onQuickStart.mock.calls).toEqual([['ping', '8.8.8.8', 1], ['mtr', '9.9.9.9', null]])
  })

  it('renders nothing when there is nothing to offer or both sources fail', async () => {
    const { container } = await setup({ data: [] })
    expect(container.innerHTML).toBe('')

    vi.mocked(listQueryHistory).mockRejectedValue(new Error('private mode'))
    mockApi({})
    const failed = renderApp(<QueryHomeEmpty onQuickStart={() => {}} />)
    await act(async () => {})
    expect(failed.container.innerHTML).toBe('')
  })

  it('leaves out what the node of the entry, or the selected one, cannot reach', async () => {
    await setup(
      { data: [{ id: 1, command: 'ping', target: '8.8.8.8' }, { id: 2, command: 'ping', target: '1.1.1.1', node_id: 1 }] },
      [],
      { nodes: [dual, v6], selectedNodeId: '2' },
    )
    expect(screen.getAllByRole('button').map(b => b.textContent)).toEqual([expect.stringContaining('1.1.1.1')])
  })

  it('fills the recent list from older entries when newer ones cannot run', async () => {
    const blocked = Array.from({ length: 8 }, (_, i) => entry(`8.8.8.${i}`, 'ping', 2, 'Six'))
    await setup({ data: [] }, [...blocked, entry('8.8.8.0')], { nodes: [dual, v6], selectedNodeId: '1' })
    expect(screen.getAllByRole('button').map(b => b.textContent)).toEqual(['8.8.8.0Ping · Istanbul'])
  })
})
