import { describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, within } from '@testing-library/react'
import { CommunitiesPanel } from './communities-panel'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const PATH = 'GET /api/v1/communities'

async function setup(reply: Parameters<typeof mockApi>[0][string]) {
  mockApi({ [PATH]: reply })
  const onClose = vi.fn()
  const view = renderApp(<CommunitiesPanel onClose={onClose} />)
  await act(async () => {})
  return { ...view, onClose }
}

describe('CommunitiesPanel', () => {
  it('lists the communities in numeric order with severity and description', async () => {
    await setup({
      data: [
        { id: 1, community: '64500:100', severity: 'alert', message_i18n: 'Blackhole' },
        { id: 2, community: '64500:20', severity: 'info', message_i18n: '  ' },
      ],
    })
    const rows = screen.getAllByRole('row').slice(1).map(r => within(r).getAllByRole('cell').map(c => c.textContent))
    expect(rows).toEqual([['64500:20', '—', 'INFO'], ['64500:100', 'Blackhole', 'ALERT']])
  })

  it('shows that it is loading, then that there are none', async () => {
    let reply!: (value: object) => void
    await setup(() => new Promise<object>(resolve => { reply = resolve }))
    expect(screen.getByText('Loading communities…')).toBeTruthy()
    expect(screen.queryByText('No communities configured yet.')).toBeNull()
    await act(async () => { reply({ data: [] }) })
    expect(screen.queryByText('Loading communities…')).toBeNull()
    expect(screen.getByText('No communities configured yet.')).toBeTruthy()
  })

  it('shows the server error, or a general one when there is no message', async () => {
    const { unmount } = await setup(jsonResponse({ error: 'database is locked' }, 500))
    expect(screen.getByRole('alert').textContent).toBe('database is locked')
    expect(screen.queryByText('No communities configured yet.')).toBeNull()
    unmount()
    await setup(() => { throw 'gone' })
    expect(screen.getByRole('alert').textContent).toBe('Could not load communities.')
  })

  it.each([
    ['an answer', () => ({ data: [] })],
    ['a failure', () => { throw new Error('late') }],
  ])('ignores %s that arrives after it is closed', async (_, settle) => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {})
    let release!: () => void
    const { unmount } = await setup(async () => {
      await new Promise<void>(resolve => { release = resolve })
      return settle()
    })
    unmount()
    await act(async () => { release() })
    expect(errors).not.toHaveBeenCalled()
  })

  it('closes from the toolbar', async () => {
    const { onClose } = await setup({ data: [] })
    fireEvent.click(screen.getByRole('button', { name: 'Back to query' }))
    expect(onClose).toHaveBeenCalledOnce()
  })
})
