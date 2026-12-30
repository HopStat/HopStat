import { act, fireEvent, screen, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { SettingsPage } from './settings-page'
import { deferred, field, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi, type MockCall } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const stored = {
  site_name: 'Example LG', site_description: 'Looking glass', logo_path: '/logo.png?v=1', header_color: '#112233',
  url_website: 'https://example.com', url_peeringdb: '', url_contact: '', url_terms: '', url_privacy: '',
  ping_count: '5', max_hops: '30', traceroute_max_timeouts: '5', active_languages: 'en,tr',
  query_timeout_sec: '30', traceroute_timeout_sec: '60', self_update_enabled: 'true', audit_retention_days: '90',
}
const geoip = {
  configured: true, enabled: true, account_id: '123456', license_key_set: true, update_interval: '72h', asn_last_download: '',
  city_last_download: '', last_download: '2026-01-02T03:04:05Z', asn_build_date: '', city_build_date: '', asn_loaded: true, city_loaded: true,
}
const turnstile = { configured: true, site_key: 'site', secret_set: true, hostnames: ['lg.example.net', 'www.example.net'] }

const SETTINGS = '/api/v1/admin/settings'
const alertMock = vi.fn()

async function renderPage(extra: Parameters<typeof mockApi>[0] = {}) {
  const reload = vi.fn()
  const api = mockApi({
    [`GET ${SETTINGS}`]: { data: stored },
    [`PUT ${SETTINGS}`]: { data: stored },
    'GET /api/v1/admin/account': { data: { id: 1, email: 'admin@example.com' } },
    'GET /api/v1/admin/geoip/status': { data: geoip },
    'GET /api/v1/admin/turnstile': { data: turnstile },
    ...extra,
  })
  const view = renderApp(<SettingsPage />, { reload })
  await act(async () => {})
  return { ...api, ...view, reload }
}

const button = (name: string) => screen.getByRole('button', { name })
const click = async (name: string) => { await act(async () => { fireEvent.click(button(name)) }) }
const writes = (calls: MockCall[]) => calls.filter(c => c.method !== 'GET')
const slider = (label: string) => screen.getByText(label, { selector: 'label' }).parentElement!.parentElement!.querySelector('input')!
const card = (title: string) => within(screen.getByRole('heading', { name: title }).parentElement!.parentElement!)

beforeEach(() => {
  alertMock.mockReset()
  vi.stubGlobal('alert', alertMock)
})

describe('site settings', () => {
  it('sends every edited value and tells the site to reload its settings', async () => {
    vi.useFakeTimers()
    const { calls, reload } = await renderPage()
    expect(field(tr('admin.site_name')).value).toBe('Example LG')
    type(field(tr('admin.site_name')), 'New')
    type(field(tr('admin.site_description')), 'Desc')
    type(screen.getByPlaceholderText('#1e293b'), '#abcdef')
    type(slider(tr('admin.ping_count')), '7')
    type(slider(tr('admin.max_hops')), '20')
    type(slider(tr('admin.traceroute_max_timeouts')), '3')
    type(slider(tr('admin.query_timeout_sec')), '45')
    type(slider(tr('admin.traceroute_timeout_sec')), '90')
    type(screen.getByLabelText(tr('admin.audit_retention_days')), '0')
    type(field(tr('admin.url_privacy')), 'https://example.com/p')
    fireEvent.click(screen.getByRole('checkbox'))
    await click(tr('admin.save_settings'))
    expect(writes(calls)).toEqual([{
      method: 'PUT', path: SETTINGS, body: {
        ...stored, site_name: 'New', site_description: 'Desc', header_color: '#abcdef', ping_count: '7', max_hops: '20',
        traceroute_max_timeouts: '3', query_timeout_sec: '45', traceroute_timeout_sec: '90', audit_retention_days: '0',
        url_privacy: 'https://example.com/p', self_update_enabled: 'false',
      },
    }])
    expect(reload).toHaveBeenCalledTimes(1)
    expect(button(tr('admin.saved'))).toHaveProperty('disabled', true)
    act(() => { vi.advanceTimersByTime(2000) })
    expect(button(tr('admin.save_settings'))).toHaveProperty('disabled', false)
  })

  it('repairs numbers out of range or unreadable, and fills in missing keys', async () => {
    const { calls } = await renderPage({
      [`GET ${SETTINGS}`]: { data: { site_name: 'Old', ping_count: '99', max_hops: '0', query_timeout_sec: 'abc', active_languages: '', self_update_enabled: 'false', header_color: '' } },
    })
    expect(screen.getByRole('checkbox')).toHaveProperty('checked', false)
    expect(screen.getByPlaceholderText('#1e293b')).toHaveProperty('value', '#1e293b')
    fireEvent.click(screen.getByRole('checkbox'))
    await click(tr('admin.save_settings'))
    expect(writes(calls)[0].body).toMatchObject({
      ping_count: '20', max_hops: '1', query_timeout_sec: '30', traceroute_timeout_sec: '60', active_languages: 'en,tr',
      self_update_enabled: 'true', audit_retention_days: '90',
    })
  })

  it('cannot save the defaults over stored settings that did not load', async () => {
    const { calls } = await renderPage({ [`GET ${SETTINGS}`]: jsonResponse({ error: 'failed to load settings' }, 500) })
    expect(screen.getByRole('alert').textContent).toBe('failed to load settings')
    expect(button(tr('admin.save_settings'))).toHaveProperty('disabled', true)
    await click(tr('admin.save_settings'))
    expect(writes(calls)).toHaveLength(0)
  })

  it('cannot save before the stored settings arrive', async () => {
    const pending = deferred<object>()
    await renderPage({ [`GET ${SETTINGS}`]: () => pending.promise })
    expect(button(tr('admin.save_settings'))).toHaveProperty('disabled', true)
    await act(async () => { pending.resolve({ data: stored }) })
    expect(button(tr('admin.save_settings'))).toHaveProperty('disabled', false)
  })

  it('keeps edits made while a save is in flight', async () => {
    const pending = deferred<object>()
    await renderPage({ [`PUT ${SETTINGS}`]: () => pending.promise })
    await click(tr('admin.save_settings'))
    type(field(tr('admin.site_name')), 'Typed meanwhile')
    await act(async () => { pending.resolve({ data: stored }) })
    expect(field(tr('admin.site_name')).value).toBe('Typed meanwhile')
  })

  it('reports a failed save and keeps the edits', async () => {
    const { routes, reload } = await renderPage({ [`PUT ${SETTINGS}`]: jsonResponse({ error: 'audit_retention_days must be a whole number' }, 400) })
    type(field(tr('admin.site_name')), 'New')
    await click(tr('admin.save_settings'))
    expect(alertMock).toHaveBeenLastCalledWith('audit_retention_days must be a whole number')
    expect(field(tr('admin.site_name')).value).toBe('New')
    expect(reload).not.toHaveBeenCalled()
    routes[`PUT ${SETTINGS}`] = () => { throw 'offline' }
    await click(tr('admin.save_settings'))
    expect(alertMock).toHaveBeenLastCalledWith(tr('admin.error'))
  })

  it('toggles languages in a fixed order but never removes the last one', async () => {
    const { calls } = await renderPage({ [`GET ${SETTINGS}`]: { data: { ...stored, active_languages: 'tr' } } })
    const language = (code: string) => screen.getByText(code, { selector: 'button span' }).closest('button')!
    fireEvent.click(language('tr'))
    fireEvent.click(language('de'))
    fireEvent.click(language('en'))
    await click(tr('admin.save_settings'))
    expect(writes(calls)[0].body).toMatchObject({ active_languages: 'tr,en,de' })
  })

  it('drops a language that is switched off', async () => {
    const { calls } = await renderPage()
    fireEvent.click(screen.getByText('tr', { selector: 'button span' }))
    await click(tr('admin.save_settings'))
    expect(writes(calls)[0].body).toMatchObject({ active_languages: 'en' })
  })

  it('takes a colour from the picker', async () => {
    const { container } = await renderPage()
    type(container.querySelector<HTMLInputElement>('input[type=color]')!, '#00ff00')
    expect(screen.getByPlaceholderText('#1e293b')).toHaveProperty('value', '#00ff00')
  })
})

describe('logo', () => {
  const logo = new File(['png'], 'logo.png', { type: 'image/png' })
  const input = (container: HTMLElement) => container.querySelector<HTMLInputElement>('input[type=file]')!
  const upload = async (container: HTMLElement, files: File[]) => {
    await act(async () => { fireEvent.change(input(container), { target: { files } }) })
  }

  it('uploads a file and previews the result', async () => {
    const pending = deferred<object>()
    const { calls, container, reload } = await renderPage({ [`POST ${SETTINGS}/logo`]: () => pending.promise })
    await upload(container, [logo])
    expect(screen.getByText(tr('admin.uploading'))).toBeTruthy()
    expect(input(container).disabled).toBe(true)
    await act(async () => { pending.resolve({ data: { logo_path: '/logo.png?v=2' } }) })
    expect(screen.getByRole('img', { name: tr('admin.logo') }).getAttribute('src')).toBe('/logo.png?v=2')
    expect(screen.getByText(tr('admin.logo_change'))).toBeTruthy()
    expect((writes(calls)[0].body as FormData).get('logo')).toBeInstanceOf(File)
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['the reason the server gives', () => jsonResponse({ error: 'SVG contains disallowed content' }, 400), 'SVG contains disallowed content'],
    ['the status of a reply that is not JSON', () => new Response('<html>', { status: 413 }), 'Upload failed: HTTP 413'],
    ['a fallback', () => { throw 'offline' }, 'Upload failed'],
  ])('reports %s when an upload fails', async (_name, reply, message) => {
    const { container } = await renderPage({ [`POST ${SETTINGS}/logo`]: reply })
    await upload(container, [logo])
    expect(alertMock).toHaveBeenCalledWith(message)
    expect(input(container).disabled).toBe(false)
    expect(screen.getByRole('img', { name: tr('admin.logo') }).getAttribute('src')).toBe('/logo.png?v=1')
  })

  it('changes nothing without a file or a path in the reply', async () => {
    const { calls, container, reload } = await renderPage({ [`POST ${SETTINGS}/logo`]: {} })
    await upload(container, [])
    expect(writes(calls)).toHaveLength(0)
    await upload(container, [logo])
    expect(writes(calls)).toHaveLength(1)
    expect(reload).not.toHaveBeenCalled()
  })

  it('survives leaving the page during an upload', async () => {
    const pending = deferred<object>()
    const { container, unmount, reload } = await renderPage({ [`POST ${SETTINGS}/logo`]: () => pending.promise })
    await upload(container, [logo])
    unmount()
    await act(async () => { pending.resolve({ data: { logo_path: '/logo.png?v=2' } }) })
    expect(reload).toHaveBeenCalledTimes(1)
    expect(alertMock).not.toHaveBeenCalled()
  })

  it('removes the logo on save', async () => {
    const { calls } = await renderPage()
    await click(tr('admin.logo_remove'))
    expect(screen.queryByRole('img', { name: tr('admin.logo') })).toBeNull()
    expect(screen.getByText(tr('admin.logo_choose'))).toBeTruthy()
    await click(tr('admin.save_settings'))
    expect(writes(calls)[0].body).toMatchObject({ logo_path: '' })
  })
})

describe('Turnstile', () => {
  const PUT = 'PUT /api/v1/admin/turnstile'

  it('saves the keys and never shows the stored secret', async () => {
    vi.useFakeTimers()
    const { calls, reload } = await renderPage({ [PUT]: { data: { ...turnstile, site_key: 'site2', hostnames: ['a.example'] } } })
    expect(screen.getByText(tr('admin.turnstile_status_on'))).toBeTruthy()
    expect(field(tr('admin.turnstile_secret')).value).toBe('')
    expect(field(tr('admin.turnstile_hostnames')).value).toBe('lg.example.net\nwww.example.net')
    type(field(tr('admin.turnstile_site_key')), 'site2')
    type(field(tr('admin.turnstile_secret')), 'shh')
    type(field(tr('admin.turnstile_hostnames')), 'A.example')
    await click(tr('admin.turnstile_save'))
    expect(writes(calls)).toEqual([{
      method: 'PUT', path: '/api/v1/admin/turnstile', body: { site_key: 'site2', secret: 'shh', hostnames: 'A.example' },
    }])
    expect(field(tr('admin.turnstile_secret')).value).toBe('')
    expect(field(tr('admin.turnstile_hostnames')).value).toBe('a.example')
    expect(reload).toHaveBeenCalledTimes(1)
    expect(button(tr('admin.saved'))).toHaveProperty('disabled', true)
    act(() => { vi.advanceTimersByTime(2000) })
    expect(button(tr('admin.turnstile_save'))).toHaveProperty('disabled', false)
  })

  it('turns the check off', async () => {
    const { calls } = await renderPage({ [PUT]: { data: { configured: false, site_key: '', secret_set: false, hostnames: null } } })
    await click(tr('admin.turnstile_clear'))
    expect(writes(calls)[0].body).toEqual({ clear: true })
    expect(screen.getByText(tr('admin.turnstile_status_off'))).toBeTruthy()
    expect(screen.getByText(tr('admin.turnstile_secret_none'))).toBeTruthy()
    expect(field(tr('admin.turnstile_hostnames')).value).toBe('')
    expect(screen.queryByRole('button', { name: tr('admin.turnstile_clear') })).toBeNull()
  })

  it('shows why a save failed and keeps the input', async () => {
    const { routes } = await renderPage({ [PUT]: jsonResponse({ error: 'must all be set together' }, 400) })
    type(field(tr('admin.turnstile_secret')), 'shh')
    await click(tr('admin.turnstile_save'))
    expect(screen.getByRole('alert').textContent).toBe('must all be set together')
    expect(field(tr('admin.turnstile_secret')).value).toBe('shh')
    routes[PUT] = () => { throw 'offline' }
    await click(tr('admin.turnstile_save'))
    expect(screen.getByRole('alert').textContent).toBe('offline')
  })
})

describe('GeoIP', () => {
  const PUT = 'PUT /api/v1/admin/geoip/config'

  it('saves the credentials and never shows the stored key', async () => {
    vi.useFakeTimers()
    const { calls } = await renderPage({ [PUT]: { data: { ...geoip, account_id: '99', update_interval: '24h' } } })
    const geo = card(tr('admin.geoip_maxmind'))
    expect(geo.getByText(tr('admin.geoip_status_configured'))).toBeTruthy()
    expect(geo.getByText(/ASN \+ City/)).toBeTruthy()
    expect(geo.getByText(new RegExp(new Date(geoip.last_download).toLocaleString().slice(0, 8)))).toBeTruthy()
    type(field(tr('admin.geoip_account_id')), '99')
    type(field(tr('admin.geoip_license_key')), 'key')
    type(field(tr('admin.geoip_update_interval')), '24h')
    await click(tr('admin.geoip_save'))
    expect(writes(calls)).toEqual([{
      method: 'PUT', path: '/api/v1/admin/geoip/config', body: { account_id: '99', license_key: 'key', update_interval: '24h' },
    }])
    expect(field(tr('admin.geoip_license_key')).value).toBe('')
    expect(button(tr('admin.saved'))).toHaveProperty('disabled', true)
    act(() => { vi.advanceTimersByTime(2000) })
    expect(button(tr('admin.geoip_save'))).toHaveProperty('disabled', false)
  })

  it('clears the credentials', async () => {
    const { calls } = await renderPage({
      [PUT]: { data: { ...geoip, configured: false, license_key_set: false, account_id: '', last_download: '', asn_loaded: false, city_loaded: false } },
    })
    await click(tr('admin.geoip_clear'))
    expect(writes(calls)[0].body).toEqual({ clear_credentials: true })
    const geo = card(tr('admin.geoip_maxmind'))
    expect(geo.getByText(tr('admin.geoip_status_not_configured'))).toBeTruthy()
    expect(geo.getByText(/—/)).toBeTruthy()
    expect(geo.getByText(new RegExp(tr('admin.geoip_never')))).toBeTruthy()
    expect(geo.getByText(tr('admin.geoip_license_key_none'))).toBeTruthy()
    expect(screen.queryByRole('button', { name: tr('admin.geoip_clear') })).toBeNull()
  })

  it.each([
    [{ asn_loaded: true, city_loaded: false }, /: ASN$/],
    [{ asn_loaded: false, city_loaded: true }, /: City$/],
  ])('names the one database that is loaded', async (loaded, text) => {
    await renderPage({ 'GET /api/v1/admin/geoip/status': { data: { ...geoip, ...loaded } } })
    expect(card(tr('admin.geoip_maxmind')).getByText(text)).toBeTruthy()
  })

  it('shows why a save failed', async () => {
    const { routes } = await renderPage({ [PUT]: jsonResponse({ error: 'account_id must be digits only' }, 400) })
    await click(tr('admin.geoip_save'))
    expect(screen.getByRole('alert').textContent).toBe('account_id must be digits only')
    routes[PUT] = () => { throw 'offline' }
    await click(tr('admin.geoip_save'))
    expect(screen.getByRole('alert').textContent).toBe('offline')
  })
})

describe('account', () => {
  const PUT = 'PUT /api/v1/admin/account'
  const current = () => type(field(tr('admin.current_password')), 'old-pass')

  it('needs the current password', async () => {
    await renderPage()
    expect(field(tr('admin.email')).value).toBe('admin@example.com')
    expect(button(tr('admin.save_account'))).toHaveProperty('disabled', true)
  })

  it('changes email and password, then clears the password fields', async () => {
    vi.useFakeTimers()
    const { calls } = await renderPage({ [PUT]: { data: { id: 1, email: 'new@example.com' } } })
    type(field(tr('admin.email')), 'new@example.com ')
    current()
    type(field(tr('admin.new_password')), 'new-pass')
    type(field(tr('admin.confirm_password')), 'new-pass')
    await click(tr('admin.save_account'))
    expect(writes(calls)[0]).toMatchObject({
      method: 'PUT', path: '/api/v1/admin/account',
      body: { current_password: 'old-pass', new_password: 'new-pass' },
    })
    expect(field(tr('admin.email')).value).toBe('new@example.com')
    for (const key of ['admin.current_password', 'admin.new_password', 'admin.confirm_password'] as const) {
      expect(field(tr(key)).value).toBe('')
    }
    expect(screen.getByText(tr('admin.account_saved'))).toBeTruthy()
    act(() => { vi.advanceTimersByTime(2000) })
    expect(screen.queryByText(tr('admin.account_saved'))).toBeNull()
  })

  it('leaves the password out when it is not changed', async () => {
    const { calls } = await renderPage({ [PUT]: { data: { id: 1, email: 'admin@example.com' } } })
    current()
    await click(tr('admin.save_account'))
    expect(writes(calls)[0].body).toEqual({ email: 'admin@example.com', current_password: 'old-pass' })
  })

  it('refuses passwords that differ, without a request', async () => {
    const { calls } = await renderPage()
    current()
    type(field(tr('admin.new_password')), 'new-pass')
    type(field(tr('admin.confirm_password')), 'other')
    await click(tr('admin.save_account'))
    expect(screen.getByRole('alert').textContent).toBe(tr('admin.password_mismatch'))
    expect(writes(calls)).toHaveLength(0)
  })

  it('shows why a save failed and keeps the input', async () => {
    const { routes } = await renderPage({ [PUT]: jsonResponse({ error: 'invalid current password' }, 400) })
    current()
    await click(tr('admin.save_account'))
    expect(screen.getByRole('alert').textContent).toBe('invalid current password')
    expect(field(tr('admin.current_password')).value).toBe('old-pass')
    routes[PUT] = () => { throw 'offline' }
    await click(tr('admin.save_account'))
    expect(screen.getByRole('alert').textContent).toBe(tr('admin.error'))
  })
})

it('still renders when nothing can be loaded', async () => {
  const offline = () => { throw 'offline' }
  await renderPage({
    [`GET ${SETTINGS}`]: offline, 'GET /api/v1/admin/account': offline,
    'GET /api/v1/admin/geoip/status': offline, 'GET /api/v1/admin/turnstile': offline,
  })
  expect(screen.getByRole('alert').textContent).toBe('offline')
  expect(field(tr('admin.email')).value).toBe('')
  expect(screen.getByText(tr('admin.turnstile_secret_none'))).toBeTruthy()
  expect(screen.getByText(tr('admin.geoip_license_key_none'))).toBeTruthy()
})
