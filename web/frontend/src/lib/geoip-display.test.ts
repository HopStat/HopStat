import { describe, expect, it } from 'vitest'
import type { ASInfo, GeoIPLookupReport } from '@/types/domain'
import { formatAS, formatSourceStatus, geoipSourceLabel, looksLikeIP, sourceBadgeVariant } from './geoip-display'

const t = (key: string) => key
const google = { asn: 15169, org_name: 'Google', short_name: 'GOOG' } as ASInfo

describe('geoip display', () => {
  it.each(['8.8.8.8', ' 2001:db8::1 ', '::ffff:8.8.8.8'])('takes %j as an address', value => {
    expect(looksLikeIP(value)).toBe(true)
  })

  it.each([undefined, null, '', '—', 'example.com', 'host:80', 'AS15169'])('does not take %j as an address', value => {
    expect(looksLikeIP(value)).toBe(false)
  })

  it('labels an AS with the best name it has', () => {
    expect(formatAS(google)).toBe('AS15169 — Google')
    expect(formatAS({ ...google, org_name: '' })).toBe('AS15169 — GOOG')
    expect(formatAS({ ...google, org_name: '', short_name: '' })).toBe('AS15169')
    expect(formatAS(undefined)).toBe('—')
    expect(formatAS({ ...google, asn: 0 })).toBe('—')
  })

  it.each([
    ['blocks', 'default', 'admin.geoip_source_blocks'],
    ['mmdb', 'default', 'admin.geoip_source_mmdb'],
    ['dns', 'secondary', 'admin.geoip_source_dns'],
    ['none', 'outline', 'admin.geoip_source_none'],
  ] as const)('styles and names the %s source', (source, variant, label) => {
    expect(sourceBadgeVariant(source)).toBe(variant)
    expect(geoipSourceLabel(source, t)).toBe(label)
  })

  it.each([
    [{ available: false }, 'admin.geoip_lookup_not_loaded'],
    [{ available: true, skipped: true }, 'admin.geoip_lookup_skipped'],
    [{ available: true, error: 'corrupt file' }, 'corrupt file'],
    [{ available: true, matched: true, info: google }, 'AS15169 — Google'],
    [{ available: true, matched: false }, 'admin.geoip_lookup_no_match'],
  ])('describes the lookup %j', (candidate, text) => {
    expect(formatSourceStatus(candidate as GeoIPLookupReport['blocks'], t)).toBe(text)
  })
})
