import { describe, expect, it, vi } from 'vitest'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { normalizeVersion, waitForHealth } from './wait-for-health'

describe('normalizeVersion', () => {
  it('strips leading v', () => {
    expect(normalizeVersion('v2.1.22')).toBe('2.1.22')
  })
})

describe('waitForHealth', () => {
  it('waits until health is ok and version matches', async () => {
    vi.useFakeTimers()
    const fetchHealth = vi.fn<() => Promise<{ status?: string; version?: string } | null>>()
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce({ status: 'ok', version: 'v2.1.21' })
      .mockResolvedValueOnce({ status: 'ok', version: 'v2.1.22' })

    const promise = waitForHealth({
      expectedVersion: 'v2.1.22',
      initialDelayMs: 100,
      intervalMs: 100,
      maxAttempts: 5,
      fetchHealth,
    })

    await vi.advanceTimersByTimeAsync(100)
    await vi.advanceTimersByTimeAsync(100)
    await vi.advanceTimersByTimeAsync(100)

    await expect(promise).resolves.toEqual({ status: 'ok', version: 'v2.1.22' })
    expect(fetchHealth).toHaveBeenCalledTimes(3)
    vi.useRealTimers()
  })

  it('accepts first ok health when no expected version', async () => {
    vi.useFakeTimers()
    const fetchHealth = vi.fn().mockResolvedValue({ status: 'ok', version: 'v2.1.22' })

    const promise = waitForHealth({
      initialDelayMs: 0,
      intervalMs: 50,
      fetchHealth,
    })

    await vi.runAllTimersAsync()
    await expect(promise).resolves.toEqual({ status: 'ok', version: 'v2.1.22' })
    vi.useRealTimers()
  })

  it('throws when service never becomes ready', async () => {
    vi.useFakeTimers()
    const fetchHealth = vi.fn().mockResolvedValue(null)

    const promise = waitForHealth({
      initialDelayMs: 0,
      intervalMs: 10,
      maxAttempts: 2,
      fetchHealth,
    })

    const expectation = expect(promise).rejects.toThrow('service not ready')
    await vi.runAllTimersAsync()
    await expectation
    vi.useRealTimers()
  })
})

describe('waitForHealth requests', () => {
  const quick = { initialDelayMs: 0, intervalMs: 10 }

  it('polls /health past errors and restarts', async () => {
    vi.useFakeTimers()
    const replies = [() => { throw new Error('refused') }, () => jsonResponse({}, 503), () => jsonResponse({ status: 'ok' })]
    const { calls } = mockApi({ 'GET /health': () => replies.shift()!() })
    const promise = waitForHealth({ ...quick, expectedVersion: 'v2' })
    await vi.runAllTimersAsync()
    await expect(promise).resolves.toEqual({ status: 'ok' })
    expect(calls).toHaveLength(3)
  })

  it.each([
    ['dev', 'v2.0.0', true],
    ['v2.0.0', 'dev', true],
    ['v2.0.0', '2.0.0', true],
    ['v2.0.0', 'v', false],
    ['v', 'v2.0.0', false],
  ])('expecting %s and seeing %s: ready is %s', async (expectedVersion, version, ready) => {
    vi.useFakeTimers()
    const outcome = waitForHealth({
      ...quick, expectedVersion, maxAttempts: 1, fetchHealth: async () => ({ status: 'ok', version }),
    }).then(() => true, () => false)
    await vi.runAllTimersAsync()
    await expect(outcome).resolves.toBe(ready)
  })

  it('waits 1.5 seconds before the first request by default', async () => {
    vi.useFakeTimers()
    const { calls } = mockApi({ 'GET /health': { status: 'ok' } })
    const promise = waitForHealth()
    await vi.advanceTimersByTimeAsync(1499)
    expect(calls).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(1)
    await expect(promise).resolves.toEqual({ status: 'ok' })
  })
})

describe('waitForHealth cancellation', () => {
  it('never starts when already cancelled', async () => {
    const fetchHealth = vi.fn()
    await expect(waitForHealth({ signal: AbortSignal.abort(), fetchHealth })).rejects.toThrow('Aborted')
    expect(fetchHealth).not.toHaveBeenCalled()
  })

  it('stops while waiting between attempts', async () => {
    vi.useFakeTimers()
    const abort = new AbortController()
    const fetchHealth = vi.fn().mockResolvedValue(null)
    const outcome = expect(waitForHealth({ initialDelayMs: 0, signal: abort.signal, fetchHealth }))
      .rejects.toMatchObject({ name: 'AbortError' })
    await vi.advanceTimersByTimeAsync(100)
    abort.abort()
    await outcome
    await vi.advanceTimersByTimeAsync(10_000)
    expect(fetchHealth).toHaveBeenCalledOnce()
  })

  // The dashboard reloads the page on success, so leaving it mid-request must not count.
  it('does not report success for a request that was in flight when cancelled', async () => {
    vi.useFakeTimers()
    const abort = new AbortController()
    let answer: (health: { status: string }) => void = () => {}
    const fetchHealth = () => new Promise<{ status: string }>(resolve => { answer = resolve })
    const outcome = expect(waitForHealth({ initialDelayMs: 0, signal: abort.signal, fetchHealth }))
      .rejects.toMatchObject({ name: 'AbortError' })
    await vi.advanceTimersByTimeAsync(0)
    abort.abort()
    answer({ status: 'ok' })
    await outcome
  })
})
