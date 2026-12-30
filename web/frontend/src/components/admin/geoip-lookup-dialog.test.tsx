import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useState } from 'react'
import { ClickableIP, GeoIPLookupDialog } from './geoip-lookup-dialog'
import { deferred, tr } from '@/test/admin-form'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { renderApp } from '@/test/render'

const LOOKUP = 'GET /api/v1/admin/geoip/lookup'
const google = { asn: 15169, org_name: 'Google LLC', short_name: 'Google', country_code: 'US', flag_emoji: '' }
const reportFor = (ip: string, change: object = {}) => ({
  data: {
    ip, chosen_source: 'blocks', result: google, blocks: { available: true, matched: true, network: '8.8.8.0/24', info: google },
    mmdb: { available: false, matched: false }, dns: { available: true, matched: false, skipped: true },
    city: { city: 'Ashburn', country: 'United States' }, asn_index_enriched: false, blocks_csv_loaded: true, blocks_csv_count: 1,
    cache_note: '', ...change,
  },
})

/** Reports are cached per address for the session, so each test uses addresses of its own. */
function Harness({ ips }: { ips: string[] }) {
  const [ip, setIp] = useState<string | null>(null)
  return (
    <>
      {ips.map(v => <button key={v} data-testid={v} onClick={() => setIp(v)} />)}
      <button data-testid="close" onClick={() => setIp(null)} />
      <GeoIPLookupDialog ip={ip ?? ''} open={ip !== null} onOpenChange={open => { if (!open) setIp(null) }} />
    </>
  )
}
async function renderHarness(ips: string[]) {
  renderApp(<Harness ips={ips} />)
  await act(async () => {}) // the i18n provider settles
}
const press = async (id: string) => { await act(async () => { fireEvent.click(screen.getByTestId(id)) }) }

describe('GeoIPLookupDialog', () => {
  it('shows the sources for an address, and reads them once only', async () => {
    const pending = deferred<object>()
    const { calls } = mockApi({ [LOOKUP]: () => pending.promise })
    await renderHarness(['2001:db8::8'])
    expect(calls).toHaveLength(0)
    await press('2001:db8::8')
    expect(calls.map(c => c.path)).toEqual(['/api/v1/admin/geoip/lookup?ip=2001%3Adb8%3A%3A8'])
    expect(screen.getByText(tr('admin.geoip_lookup_searching'))).toBeTruthy()
    await act(async () => { pending.resolve(reportFor('2001:db8::8')) })

    const dialog = within(screen.getByRole('dialog', { name: '2001:db8::8' }))
    expect(dialog.getByText(/Ashburn, United States/)).toBeTruthy()
    expect(dialog.getByText('US')).toBeTruthy()
    const used = within(dialog.getByText(tr('admin.geoip_lookup_used')).closest('tr')!)
    expect(used.getByText('8.8.8.0/24')).toBeTruthy()
    expect(dialog.getByText(tr('admin.geoip_lookup_not_loaded'))).toBeTruthy()

    await press('close')
    expect(screen.queryByRole('dialog')).toBeNull()
    await press('2001:db8::8')
    expect(screen.getByText(/Ashburn, United States/)).toBeTruthy()
    expect(calls).toHaveLength(1)
  })

  it('shows a report without a result, country or city name', async () => {
    mockApi({ [LOOKUP]: reportFor('192.0.2.1', { chosen_source: 'none', result: undefined, city: {} }) })
    await renderHarness(['192.0.2.1'])
    await press('192.0.2.1')
    expect(screen.getByText(tr('admin.geoip_source_none'))).toBeTruthy()
    expect(screen.getByText(`${tr('admin.geoip_lookup_city')}: —`)).toBeTruthy()
  })

  it('leaves the city out when there is none', async () => {
    mockApi({ [LOOKUP]: reportFor('192.0.2.2', { city: undefined }) })
    await renderHarness(['192.0.2.2'])
    await press('192.0.2.2')
    expect(screen.getByText('US')).toBeTruthy()
    expect(screen.queryByText(new RegExp(`${tr('admin.geoip_lookup_city')}:`))).toBeNull()
  })

  it('shows an error and tries again when reopened', async () => {
    const { calls, routes } = mockApi({ [LOOKUP]: jsonResponse({ error: 'geoip not available' }, 503) })
    await renderHarness(['192.0.2.3'])
    await press('192.0.2.3')
    expect(screen.getByText('geoip not available')).toBeTruthy()
    await press('close')
    routes[LOOKUP] = () => { throw 'offline' }
    await press('192.0.2.3')
    expect(screen.getByText(tr('admin.geoip_lookup_failed'))).toBeTruthy()
    expect(calls).toHaveLength(2)
  })

  it('ignores late answers and failures for an address already left', async () => {
    const slow = { '192.0.2.4': deferred<object>(), '192.0.2.5': deferred<object>() }
    mockApi({
      [LOOKUP]: call => {
        const ip = new URL(call.path, 'http://x').searchParams.get('ip')!
        return ip in slow ? slow[ip as keyof typeof slow].promise : reportFor(ip, { city: { city: 'Paris' } })
      },
    })
    await renderHarness(['192.0.2.4', '192.0.2.5', '192.0.2.6'])
    await press('192.0.2.4')
    await press('192.0.2.5')
    await press('192.0.2.6')
    await act(async () => {
      slow['192.0.2.4'].resolve(reportFor('192.0.2.4'))
      slow['192.0.2.5'].reject(new Error('gone'))
    })
    expect(screen.getByText(/Paris/)).toBeTruthy()
    expect(screen.queryByText(/Ashburn/)).toBeNull()
    expect(screen.queryByText('gone')).toBeNull()
  })
})

describe('ClickableIP', () => {
  it('makes an address clickable', () => {
    const onSelect = vi.fn()
    render(<ClickableIP value=" 8.8.8.8 " onSelect={onSelect} />)
    fireEvent.click(screen.getByRole('button', { name: '8.8.8.8' }))
    expect(onSelect).toHaveBeenCalledWith('8.8.8.8')
  })

  it.each([['example.com', 'example.com'], [null, '—'], ['  ', '—']])('shows %s as plain text', (value, text) => {
    render(<ClickableIP value={value} onSelect={() => {}} />)
    expect(screen.getByText(text)).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })
})
