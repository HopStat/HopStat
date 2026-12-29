import { act, fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { GeoIPLookupPage } from './geoip-lookup-page'
import { deferred, tr, type } from '@/test/admin-form'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const LOOKUP = 'GET /api/v1/admin/geoip/lookup'
const google = { asn: 15169, org_name: 'Google LLC', short_name: 'Google', country_code: 'US', flag_emoji: '' }
const report = {
  ip: '8.8.8.8', chosen_source: 'mmdb', result: google,
  blocks: { available: false, matched: false },
  mmdb: { available: true, matched: true, network: '8.8.8.0/24', info: google },
  dns: { available: true, matched: false, skipped: true },
  city: { city: 'Ashburn', country: 'United States' },
  asn_index_enriched: true, blocks_csv_loaded: true, blocks_csv_count: 500000, cache_note: 'not cached',
}

const input = () => screen.getByLabelText(tr('admin.geoip_lookup_ip'))
const submitButton = () => screen.getByRole('button')
async function lookup(ip: string) {
  type(input(), ip)
  await act(async () => { fireEvent.click(submitButton()) })
}

describe('GeoIPLookupPage', () => {
  it('looks up an address and marks the source that was used', async () => {
    const pending = deferred<object>()
    const { calls } = mockApi({ [LOOKUP]: () => pending.promise })
    const { container } = renderApp(<GeoIPLookupPage />)
    await lookup(' 2001:db8::1 ')
    expect(calls.map(c => c.path)).toEqual(['/api/v1/admin/geoip/lookup?ip=2001%3Adb8%3A%3A1'])
    expect(submitButton().textContent).toBe(tr('admin.geoip_lookup_searching'))
    expect(submitButton()).toHaveProperty('disabled', true)

    await act(async () => { pending.resolve({ data: report }) })
    expect(container.textContent).toContain('AS15169 — Google LLCUS')
    expect(screen.getByText(/Ashburn, United States/)).toBeTruthy()
    expect(container.textContent).toContain((500000).toLocaleString())
    expect(container.textContent).toContain(tr('admin.geoip_lookup_index_enriched'))
    const used = within(screen.getByText(tr('admin.geoip_lookup_used')).closest('tr')!)
    expect(used.getByText(tr('admin.geoip_source_mmdb'))).toBeTruthy()
    expect(used.getByText('8.8.8.0/24')).toBeTruthy()
    expect(screen.getByText(tr('admin.geoip_lookup_skipped'))).toBeTruthy()
  })

  it('shows a result without a match, country or city', async () => {
    const none = { available: true, matched: false }
    mockApi({
      [LOOKUP]: {
        data: { ...report, chosen_source: 'none', result: undefined, blocks: none, mmdb: none, dns: none, city: {}, asn_index_enriched: false, blocks_csv_loaded: false },
      },
    })
    const { container } = renderApp(<GeoIPLookupPage />)
    await lookup('192.0.2.1')
    expect(screen.getByText(tr('admin.geoip_source_none'))).toBeTruthy()
    expect(screen.getAllByText(tr('admin.geoip_lookup_no_match'))).toHaveLength(3)
    expect(container.textContent).toContain(`${tr('admin.geoip_lookup_city')}: —`)
    expect(container.textContent).toContain(tr('admin.geoip_lookup_not_loaded'))
    expect(screen.queryByText(tr('admin.geoip_lookup_used'))).toBeNull()
  })

  it('leaves the city out when there is none', async () => {
    mockApi({ [LOOKUP]: { data: { ...report, city: undefined } } })
    const { container } = renderApp(<GeoIPLookupPage />)
    await lookup('8.8.8.8')
    expect(container.textContent).not.toContain(`${tr('admin.geoip_lookup_city')}:`)
  })

  it('replaces an old result with the error of the next lookup', async () => {
    const { routes } = mockApi({ [LOOKUP]: { data: report } })
    renderApp(<GeoIPLookupPage />)
    await lookup('8.8.8.8')
    routes[LOOKUP] = jsonResponse({ error: 'invalid ip' }, 400)
    await lookup('nonsense')
    expect(screen.getByText('invalid ip')).toBeTruthy()
    expect(screen.queryByText(tr('admin.geoip_lookup_result'))).toBeNull()
    routes[LOOKUP] = () => { throw 'offline' }
    await lookup('nonsense')
    expect(screen.getByText(tr('admin.geoip_lookup_failed'))).toBeTruthy()
  })

  it('does not send an empty address', () => {
    const { calls } = mockApi({})
    const { container } = renderApp(<GeoIPLookupPage />)
    type(input(), '   ')
    expect(submitButton()).toHaveProperty('disabled', true)
    fireEvent.submit(container.querySelector('form')!)
    expect(calls).toHaveLength(0)
  })
})
