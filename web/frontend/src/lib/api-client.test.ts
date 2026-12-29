import { describe, expect, it, vi } from 'vitest'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { api, apiFetch, ApiError, checkSession, exportAuditCSV, login } from './api-client'

const html = () => new Response('<html>Bad gateway</html>', { status: 502 })
const failure = (promise: Promise<unknown>) => promise.then(
  () => { throw new Error('expected a rejection') },
  (err: ApiError) => ({ name: err.name, message: err.message, code: err.code }),
)

describe('api', () => {
  it('sends each verb with its body and returns the data', async () => {
    const reply = { data: { id: 1 } }
    const { calls } = mockApi({
      'GET /api/v1/x': reply, 'POST /api/v1/x': reply, 'PUT /api/v1/x': reply, 'PATCH /api/v1/x': reply, 'DELETE /api/v1/x': reply,
    })
    await expect(api.get('/x?p=1')).resolves.toEqual({ id: 1 })
    await api.post('/x', { a: 1 })
    await api.post('/x')
    await api.put('/x', { b: 2 })
    await api.patch('/x')
    await api.delete('/x')
    expect(calls).toEqual([
      { method: 'GET', path: '/api/v1/x?p=1', body: undefined },
      { method: 'POST', path: '/api/v1/x', body: { a: 1 } },
      { method: 'POST', path: '/api/v1/x', body: undefined },
      { method: 'PUT', path: '/api/v1/x', body: { b: 2 } },
      { method: 'PATCH', path: '/api/v1/x', body: undefined },
      { method: 'DELETE', path: '/api/v1/x', body: undefined },
    ])
  })

  it('sends the session cookie and lets the caller add headers', async () => {
    const { fetchMock } = mockApi({ 'GET /api/v1/x': { data: null } })
    await apiFetch('/x', { headers: { 'X-Test': '1' } })
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/x', {
      credentials: 'include',
      headers: { 'Content-Type': 'application/json', 'X-Test': '1' },
    })
  })

  it('returns nothing for 204', async () => {
    mockApi({ 'DELETE /api/v1/x': () => new Response(null, { status: 204 }) })
    await expect(api.delete('/x')).resolves.toBeUndefined()
  })

  it('sends an expired session to the login page', async () => {
    vi.stubGlobal('location', { href: '/admin' })
    mockApi({ 'GET /api/v1/x': () => jsonResponse({}, 401) })
    expect(await failure(api.get('/x'))).toEqual({ name: 'ApiError', message: 'Unauthorized', code: 'UNAUTHORIZED' })
    expect(window.location.href).toBe('/admin/login')
  })

  it.each([
    [{ error: 'bad target', error_code: 'INVALID_TARGET' }, 'bad target', 'INVALID_TARGET'],
    [{ error: { message: 'nope', code: 'E1' } }, 'nope', 'E1'],
    [{ error: { message: ' ', code: 'E2' } }, 'E2', 'E2'],
    [{ error: {} }, 'Request failed', undefined],
    [{ error: '  ' }, 'Request failed', undefined],
    [{}, 'Request failed', undefined],
  ])('reads the error out of %j', async (body, message, code) => {
    mockApi({ 'GET /api/v1/x': () => jsonResponse(body, 400) })
    expect(await failure(api.get('/x'))).toEqual({ name: 'ApiError', message, code })
  })

  // The message is shown to the user, so a proxy error page must not surface as a JSON
  // parser complaint.
  it('reports the status when the reply is not JSON', async () => {
    mockApi({ 'GET /api/v1/x': html, 'POST /api/v1/auth/login': html })
    const expected = { name: 'ApiError', message: 'Request failed (HTTP 502)', code: undefined }
    expect(await failure(api.get('/x'))).toEqual(expected)
    expect(await failure(login('a', 'b'))).toEqual(expected)
  })
})

describe('login', () => {
  const ROUTE = 'POST /api/v1/auth/login'

  it('posts the credentials and returns the expiry', async () => {
    const { calls } = mockApi({ [ROUTE]: { data: { expires_at: 'soon' } } })
    await expect(login('a@b.c', 'pw')).resolves.toEqual({ expires_at: 'soon' })
    expect(calls[0].body).toEqual({ email: 'a@b.c', password: 'pw' })
  })

  it('carries the reason and code of a refusal', async () => {
    const { routes } = mockApi({ [ROUTE]: () => jsonResponse({ error: 'invalid credentials', error_code: 'UNAUTHORIZED' }, 401) })
    expect(await failure(login('a', 'b'))).toMatchObject({ message: 'invalid credentials', code: 'UNAUTHORIZED' })
    routes[ROUTE] = () => jsonResponse({}, 500)
    expect(await failure(login('a', 'b'))).toMatchObject({ message: 'Login failed', code: undefined })
  })
})

describe('checkSession', () => {
  it('is true only for an accepted session', async () => {
    const { routes } = mockApi({ 'GET /api/v1/auth/session': {} })
    await expect(checkSession()).resolves.toBe(true)
    routes['GET /api/v1/auth/session'] = () => jsonResponse({}, 401)
    await expect(checkSession()).resolves.toBe(false)
    routes['GET /api/v1/auth/session'] = () => { throw new Error('offline') }
    await expect(checkSession()).resolves.toBe(false)
  })
})

describe('exportAuditCSV', () => {
  const ROUTE = 'GET /api/v1/admin/audit/export'

  it('downloads the file and releases it', async () => {
    mockApi({ [ROUTE]: () => new Response('a,b') })
    const createObjectURL = vi.fn(() => 'blob:audit')
    const revokeObjectURL = vi.fn()
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL, revokeObjectURL }))
    let clicked = ''
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicked = `${this.href} ${this.download}`
    })
    await exportAuditCSV()
    expect(clicked).toBe('blob:audit audit_log.csv')
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:audit')
  })

  it('fails without downloading anything', async () => {
    mockApi({ [ROUTE]: () => jsonResponse({}, 500) })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    await expect(exportAuditCSV()).rejects.toThrow('Export failed')
    expect(click).not.toHaveBeenCalled()
  })
})
