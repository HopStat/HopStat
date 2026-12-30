import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { useAuth } from './auth-context'
import { AuthProvider } from './auth-provider'

const SESSION = 'GET /api/v1/auth/session'
const LOGIN = 'POST /api/v1/auth/login'
const LOGOUT = 'POST /api/v1/auth/logout'

async function mount() {
  const hook = renderHook(() => useAuth(), { wrapper: AuthProvider })
  expect(hook.result.current.ready).toBe(false)
  await waitFor(() => expect(hook.result.current.ready).toBe(true))
  return hook.result
}

describe('AuthProvider', () => {
  it('restores a valid session', async () => {
    mockApi({ [SESSION]: {} })
    expect((await mount()).current.isAuthenticated).toBe(true)
  })

  it.each([
    ['is rejected', () => jsonResponse({}, 401)],
    ['cannot be checked', () => { throw new Error('offline') }],
  ])('becomes ready signed out when the session %s', async (_case, handler) => {
    mockApi({ [SESSION]: handler })
    expect((await mount()).current.isAuthenticated).toBe(false)
  })

  it('signs in with the given credentials', async () => {
    const { calls } = mockApi({ [SESSION]: () => jsonResponse({}, 401), [LOGIN]: { data: { expires_at: 'x' } } })
    const auth = await mount()
    await act(() => auth.current.login('a@b.c', 'pw'))
    expect(calls.at(-1)?.body).toEqual({ email: 'a@b.c', password: 'pw' })
    expect(auth.current.isAuthenticated).toBe(true)
  })

  it('stays signed out when the login is refused', async () => {
    mockApi({
      [SESSION]: () => jsonResponse({}, 401),
      [LOGIN]: () => jsonResponse({ error: 'invalid credentials' }, 401),
    })
    const auth = await mount()
    await act(() => expect(auth.current.login('a@b.c', 'no')).rejects.toThrow('invalid credentials'))
    expect(auth.current.isAuthenticated).toBe(false)
  })

  it.each([
    ['', { ok: true }],
    [' even when the server is unreachable', () => { throw new Error('offline') }],
  ])('signs out%s', async (_case, handler) => {
    const { calls } = mockApi({ [SESSION]: {}, [LOGOUT]: handler })
    const auth = await mount()
    await act(() => auth.current.logout())
    expect(calls.at(-1)).toMatchObject({ method: 'POST', path: '/api/v1/auth/logout' })
    expect(auth.current.isAuthenticated).toBe(false)
  })

  it('refuses to be used outside its provider', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(() => renderHook(() => useAuth())).toThrow('useAuth must be used within AuthProvider')
  })
})
