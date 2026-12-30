import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AuditPage } from './audit-page'
import { deferred, tr } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const entry = {
  id: 1, created_at: '2026-01-02T03:04:05Z', source_ip: '192.0.2.10', command: 'ping', params: '1.1.1.1 · count 5',
  duration_ms: 42, success: true, node_name: 'Istanbul',
}
const pageOf = (id: number, target: string, total: number) => ({
  data: [{ ...entry, id, params: target }], meta: { total, today: 1, page: 0, limit: 20 },
})
const requestedPage = (call: MockCall) => new URL(call.path, 'http://x').searchParams.get('page')

const alertMock = vi.fn()
beforeEach(() => {
  alertMock.mockReset()
  vi.stubGlobal('alert', alertMock)
})

describe('AuditPage', () => {
  it('lists entries and asks for the first page', async () => {
    const { calls } = mockApi({
      'GET /api/v1/admin/audit': {
        data: [entry, { ...entry, id: 2, created_at: '', params: 'example.com', success: false, node_name: undefined }],
        meta: { total: 2 },
      },
    })
    renderApp(<AuditPage />)
    const first = within((await screen.findByText('1.1.1.1')).closest('tr')!)
    expect(first.getByText(new Date(entry.created_at).toLocaleString())).toBeTruthy()
    expect(first.getByText('Istanbul')).toBeTruthy()
    expect(first.getByText('42ms')).toBeTruthy()
    expect(first.getByText(tr('admin.ok'))).toBeTruthy()
    const second = within(screen.getByText('example.com').closest('tr')!)
    expect(second.getByText('-')).toBeTruthy()
    expect(second.getByText('—')).toBeTruthy()
    expect(second.getByText(tr('admin.error'))).toBeTruthy()
    expect(calls.map(c => c.path)).toEqual(['/api/v1/admin/audit?limit=20&page=0'])
    expect(screen.queryByRole('button', { name: tr('admin.audit_next') })).toBeNull()
  })

  it('moves between pages', async () => {
    const { calls } = mockApi({ 'GET /api/v1/admin/audit': call => pageOf(1, `10.0.0.${requestedPage(call)}`, 400) })
    renderApp(<AuditPage />)
    await screen.findByText('10.0.0.0')
    const prev = screen.getByRole('button', { name: tr('admin.audit_prev') })
    const next = screen.getByRole('button', { name: tr('admin.audit_next') })
    expect(prev).toHaveProperty('disabled', true)
    expect(screen.getByText('…')).toBeTruthy()

    fireEvent.click(next)
    await screen.findByText('10.0.0.1')
    fireEvent.click(prev)
    await screen.findByText('10.0.0.0')
    fireEvent.click(screen.getByRole('button', { name: '20' }))
    await screen.findByText('10.0.0.19')
    expect(next).toHaveProperty('disabled', true)
    expect(calls.map(requestedPage)).toEqual(['0', '1', '0', '19'])
  })

  it('says why the log cannot be loaded', async () => {
    mockApi({ 'GET /api/v1/admin/audit': jsonResponse({ error: 'boom' }, 500) })
    renderApp(<AuditPage />)
    expect((await screen.findByRole('alert')).textContent).toBe('HTTP 500')
  })

  it('does not report a failure for a page already left', async () => {
    const slow = deferred<object>()
    mockApi({
      'GET /api/v1/admin/audit': call => requestedPage(call) === '1' ? slow.promise : pageOf(1, `10.0.0.${requestedPage(call)}`, 60),
    })
    renderApp(<AuditPage />)
    await screen.findByText('10.0.0.0')
    fireEvent.click(screen.getByRole('button', { name: '2' }))
    fireEvent.click(screen.getByRole('button', { name: '3' }))
    await screen.findByText('10.0.0.2')
    await act(async () => { slow.resolve(jsonResponse({ error: 'boom' }, 500)) })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('ignores a slow response for a page already left', async () => {
    const slow = deferred<object>()
    mockApi({
      'GET /api/v1/admin/audit': call => requestedPage(call) === '1' ? slow.promise : pageOf(1, `10.0.0.${requestedPage(call)}`, 60),
    })
    renderApp(<AuditPage />)
    await screen.findByText('10.0.0.0')
    fireEvent.click(screen.getByRole('button', { name: '2' }))
    fireEvent.click(screen.getByRole('button', { name: '3' }))
    await screen.findByText('10.0.0.2')
    await act(async () => { slow.resolve(pageOf(1, '10.0.0.1', 60)) })
    expect(screen.getByText('10.0.0.2')).toBeTruthy()
    expect(screen.queryByText('10.0.0.1')).toBeNull()
  })

  it('treats a response without data as empty', async () => {
    const { calls } = mockApi({ 'GET /api/v1/admin/audit': {} })
    renderApp(<AuditPage />)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(screen.getAllByRole('row')).toHaveLength(1)
  })

  it('keeps the table empty on a server error', async () => {
    const { calls } = mockApi({ 'GET /api/v1/admin/audit': jsonResponse({ error: 'boom', data: [entry] }, 500) })
    renderApp(<AuditPage />)
    await act(async () => {})
    expect(calls).toHaveLength(1)
    expect(screen.getAllByRole('row')).toHaveLength(1)
  })

  it('sends an expired session to the login page', async () => {
    const location = { href: 'http://localhost/admin/audit' }
    vi.stubGlobal('location', location)
    mockApi({ 'GET /api/v1/admin/audit': jsonResponse({ error: 'unauthorized' }, 401) })
    renderApp(<AuditPage />)
    await waitFor(() => expect(location.href).toBe('/admin/login'))
  })

  it('opens and closes the GeoIP lookup for an address', async () => {
    mockApi({
      'GET /api/v1/admin/audit': { data: [entry], meta: { total: 1 } },
      'GET /api/v1/admin/geoip/lookup': jsonResponse({ error: 'geoip not available' }, 503),
    })
    renderApp(<AuditPage />)
    fireEvent.click(await screen.findByRole('button', { name: '192.0.2.10' }))
    const dialog = await screen.findByRole('dialog', { name: '192.0.2.10' })
    expect(await within(dialog).findByText('geoip not available')).toBeTruthy()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('downloads the CSV export', async () => {
    const { calls } = mockApi({
      'GET /api/v1/admin/audit': { data: [], meta: { total: 0 } },
      'GET /api/v1/admin/audit/export': new Response('ID\n1\n', { headers: { 'Content-Type': 'text/csv' } }),
    })
    URL.createObjectURL = vi.fn(() => 'blob:csv')
    URL.revokeObjectURL = vi.fn()
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    renderApp(<AuditPage />)
    fireEvent.click(screen.getByRole('button', { name: tr('admin.export_csv') }))
    await waitFor(() => expect(click).toHaveBeenCalledTimes(1))
    expect(calls.map(c => c.path)).toContain('/api/v1/admin/audit/export')
    expect(alertMock).not.toHaveBeenCalled()
  })

  it.each([
    ['a server error', () => jsonResponse({ error: 'boom' }, 500), 'Export failed'],
    ['an unknown failure', () => { throw 'offline' }, tr('admin.error')],
  ])('reports %s when exporting', async (_name, reply, message) => {
    mockApi({ 'GET /api/v1/admin/audit': { data: [], meta: { total: 0 } }, 'GET /api/v1/admin/audit/export': reply })
    renderApp(<AuditPage />)
    fireEvent.click(screen.getByRole('button', { name: tr('admin.export_csv') }))
    await waitFor(() => expect(alertMock).toHaveBeenCalledWith(message))
  })
})
