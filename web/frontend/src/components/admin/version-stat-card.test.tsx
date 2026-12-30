import { act, fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { VersionStatCard } from './version-stat-card'
import { getLastSeenVersion, setLastSeenVersion } from '@/lib/version-seen'
import { deferred, tr } from '@/test/admin-form'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const STATUS = 'GET /api/v1/admin/update/status'
const APPLY = 'POST /api/v1/admin/update/apply'
const current = {
  current: 'v2.2.0', latest: 'v2.2.0', update_available: false, release_url: 'https://github.com/HopStat/HopStat/releases',
  release_notes: 'Latest notes', self_update_enabled: true,
}
const outdated = { ...current, latest: 'v2.3.0', update_available: true }
const reload = vi.fn()

async function setup(status: object, extra: Parameters<typeof mockApi>[0] = {}) {
  const api = mockApi({ [STATUS]: { data: status }, ...extra })
  const view = renderApp(<VersionStatCard />)
  await act(async () => {})
  return { ...api, ...view }
}
const card = () => document.querySelector<HTMLElement>('.admin-version-card')!
const click = async (el: HTMLElement) => { await act(async () => { fireEvent.click(el) }) }
const button = (key: Parameters<typeof tr>[0]) => screen.getByRole('button', { name: tr(key) })
const wait = async (ms: number) => { await act(async () => { await vi.advanceTimersByTimeAsync(ms) }) }

beforeEach(() => {
  reload.mockReset()
  vi.stubGlobal('location', { href: 'http://localhost/admin', reload })
})

describe('VersionStatCard', () => {
  it('shows the installed version and remembers it on the first visit', async () => {
    await setup(current)
    expect(card().textContent).toContain('v2.2.0')
    expect(card().textContent).toContain(tr('admin.up_to_date'))
    expect(card().textContent).toContain(tr('admin.version_latest_installed'))
    expect(getLastSeenVersion()).toBe('v2.2.0')
  })

  it('shows an available update and keeps the version seen before', async () => {
    setLastSeenVersion('v2.1.0')
    await setup(outdated)
    expect(card().textContent).toContain('v2.2.0v2.3.0')
    expect(card().textContent).toContain(tr('admin.version_update_ready'))
    expect(getLastSeenVersion()).toBe('v2.1.0')
  })

  it('reports a failed check and recovers on retry', async () => {
    const { routes } = await setup({}, { [STATUS]: jsonResponse({ error: 'github unreachable' }, 503) })
    expect(screen.getByText('github unreachable')).toBeTruthy()
    routes[STATUS] = { data: current }
    await click(button('admin.retry'))
    expect(card().textContent).toContain(tr('admin.up_to_date'))
  })

  it('opens the notes since the version last seen, and marks them seen when closed', async () => {
    setLastSeenVersion('v2.0.0')
    const { calls, routes } = await setup(current)
    routes[STATUS] = { data: { ...current, release_notes: 'All notes', release_versions: ['v2.1.0', 'v2.2.0'] } }
    await click(card())
    expect(calls.at(-1)?.path).toBe('/api/v1/admin/update/status?since=v2.0.0')
    expect(screen.getByText('All notes')).toBeTruthy()
    expect(screen.getByText('2 releases included')).toBeTruthy()
    await click(button('admin.whats_new_got_it'))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(getLastSeenVersion()).toBe('v2.2.0')
  })

  it('opens from the keyboard, with Enter or Space only', async () => {
    await setup(current)
    await act(async () => { fireEvent.keyDown(card(), { key: 'a' }) })
    expect(screen.queryByRole('dialog')).toBeNull()
    await act(async () => { fireEvent.keyDown(card(), { key: 'Enter' }) })
    expect(screen.getByRole('dialog')).toBeTruthy()
    await click(button('admin.whats_new_got_it'))
    await act(async () => { fireEvent.keyDown(card(), { key: ' ' }) })
    expect(screen.getByRole('dialog')).toBeTruthy()
  })

  it('works without storage, asking for notes since the installed version', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockReturnValue(null)
    const { calls } = await setup(current)
    await click(card())
    expect(calls.at(-1)?.path).toBe('/api/v1/admin/update/status?since=v2.2.0')
  })

  it('falls back to the notes of the latest release, without an old release count', async () => {
    const { routes } = await setup(current)
    routes[STATUS] = { data: { ...current, release_notes: 'All notes', release_versions: ['v2.1.0', 'v2.2.0'] } }
    await click(card())
    await click(button('admin.whats_new_got_it'))
    routes[STATUS] = () => { throw new Error('offline') }
    await click(card())
    expect(screen.getByText('Latest notes')).toBeTruthy()
    expect(screen.queryByText('2 releases included')).toBeNull()
  })

  it('does not mark an update seen when its notes are only closed', async () => {
    setLastSeenVersion('v2.1.0')
    await setup(outdated)
    await click(card())
    await act(async () => { fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' }) })
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(getLastSeenVersion()).toBe('v2.1.0')
  })
})

describe('updating', () => {
  async function startUpdate(extra: Parameters<typeof mockApi>[0]) {
    vi.useFakeTimers()
    setLastSeenVersion('v2.1.0')
    const api = await setup(outdated, extra)
    await click(card())
    await click(button('admin.update_apply'))
    return api
  }

  it('waits for the new version, then reloads the page', async () => {
    const { calls, routes } = await startUpdate({
      [APPLY]: jsonResponse({ data: { message: 'update started' } }, 202), 'GET /health': { status: 'ok', version: '2.2.0' },
    })
    expect(calls.some(c => c.method === 'POST' && c.path === '/api/v1/admin/update/apply')).toBe(true)
    expect(card().getAttribute('aria-disabled')).toBe('true')
    expect(card().textContent).toContain(tr('admin.update_applying'))
    const before = calls.length
    await click(card())
    expect(calls).toHaveLength(before)

    await wait(1500)
    expect(reload).not.toHaveBeenCalled()
    routes['GET /health'] = { status: 'ok', version: '2.3.0' }
    await wait(2000)
    expect(reload).toHaveBeenCalledTimes(1)
    expect(getLastSeenVersion()).toBe('v2.3.0')
  })

  it('shows a refused update and allows another try', async () => {
    await startUpdate({ [APPLY]: jsonResponse({ error: 'no update available' }, 400) })
    expect(screen.getByRole('alert').textContent).toBe(tr('admin.update_failed'))
    expect(button('admin.update_apply')).toHaveProperty('disabled', false)
    expect(getLastSeenVersion()).toBe('v2.1.0')
  })

  it('keeps the skipped notes unseen when the new version never starts', async () => {
    await startUpdate({ [APPLY]: { data: {} }, 'GET /health': { status: 'ok', version: '2.2.0' } })
    await wait(120_000)
    expect(screen.getByRole('alert').textContent).toBe(tr('admin.update_failed'))
    expect(reload).not.toHaveBeenCalled()
    expect(getLastSeenVersion()).toBe('v2.1.0')
  })

  it('stops waiting when the card goes away', async () => {
    const { calls, unmount } = await startUpdate({ [APPLY]: { data: {} }, 'GET /health': { status: 'ok', version: '2.3.0' } })
    unmount()
    await wait(120_000)
    expect(calls.some(c => c.path === '/health')).toBe(false)
    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload another page when it goes away before the update is accepted', async () => {
    const pending = deferred<object>()
    const { unmount } = await startUpdate({ [APPLY]: () => pending.promise, 'GET /health': { status: 'ok', version: '2.3.0' } })
    unmount()
    await act(async () => { pending.resolve({ data: {} }) })
    await wait(120_000)
    expect(reload).not.toHaveBeenCalled()
  })
})
