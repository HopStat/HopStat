import { describe, expect, it } from 'vitest'
import { asCountryCode, asTooltipLines, compactAsMapName, displayAsName } from './as-info'
import type { ASInfo } from '@/types/domain'

describe('compactAsMapName', () => {
  it('keeps short multi-word names whole', () => {
    expect(compactAsMapName('DGN Teknoloji')).toBe('DGN TEKNOLOJI')
  })

  it('uses only whole words that fit within 15 chars', () => {
    expect(compactAsMapName('Euronet Telekomunikasyon')).toBe('EURONET')
  })

  it('adds second word when both fit', () => {
    expect(compactAsMapName('Türk Telekom')).toBe('TÜRK TELEKOM')
  })

  it('does not append ellipsis when truncating by words', () => {
    expect(compactAsMapName('International Business Machines')).toBe('INTERNATIONAL')
    expect(compactAsMapName('International Business Machines')).not.toContain('...')
  })

  it('strips legal suffixes before fitting words', () => {
    expect(compactAsMapName('Acme Fiber LLC')).toBe('ACME FIBER')
  })
})

describe('asTooltipLines', () => {
  const info: ASInfo = {
    asn: 43260,
    org_name: 'AS43260 - DGN TEKNOLOJI A.S.',
    short_name: 'DGN',
    country_code: 'TR',
    flag_emoji: '🇹🇷',
  }

  it('shows full AS name and country on a single line', () => {
    expect(asTooltipLines(info, 43260, 1, 'en')).toEqual(['DGN TEKNOLOJI A.S. - Türkiye'])
  })

  it('shows name only when country is unavailable', () => {
    expect(asTooltipLines({ ...info, country_code: '' }, 43260)).toEqual(['DGN TEKNOLOJI A.S.'])
  })

  it('shows country only when name is unavailable', () => {
    expect(asTooltipLines({ ...info, org_name: '', short_name: '' }, 43260, 1, 'en')).toEqual(['Türkiye'])
  })

  it('returns no tooltip text when enrichment is missing', () => {
    expect(asTooltipLines(undefined, 43260)).toEqual([])
  })
})

describe('AS names from registry data', () => {
  it.each([
    ['GOOGLE - Google LLC', 'GOOGLE'],
    ['AS13335 - Cloudflare, Inc.', 'CLOUDFLARE'],
    ['Supercalifragilistic', 'SUPERCALIFRAGIL'],
    ['  ', ''],
    ['L.L.C.', ''],
  ])('compacts %j to %j', (raw, label) => {
    expect(compactAsMapName(raw)).toBe(label)
  })

  const info = { asn: 1, org_name: '', short_name: '', country_code: ' us ', flag_emoji: '' }

  it('prefers the organisation over the short name', () => {
    expect(displayAsName({ ...info, org_name: 'Acme', short_name: 'AC' })).toBe('ACME')
    expect(displayAsName({ ...info, short_name: 'ac net' })).toBe('AC NET')
    expect(displayAsName(info)).toBe('')
    expect(displayAsName(undefined)).toBe('')
  })

  it('normalises the country code', () => {
    expect(asCountryCode(info)).toBe('US')
    expect(asCountryCode(undefined)).toBe('')
  })

  it.each(['Acme Net, US', 'Acme Net - us'])('does not repeat the country of %j', org_name => {
    expect(asTooltipLines({ ...info, org_name }, 1, 1, 'en')).toEqual(['Acme Net - United States'])
  })

  it('uses the short name when the organisation is only a country', () => {
    expect(asTooltipLines({ ...info, org_name: 'US', short_name: 'ACME' }, 1)).toEqual(['ACME - United States'])
  })

  it('survives a bad locale or country code', () => {
    expect(asTooltipLines({ ...info, org_name: 'Acme' }, 1, 1, 'not a locale')).toEqual(['Acme - United States'])
    expect(asTooltipLines({ ...info, country_code: '?' }, 1, 1, 'tr')).toEqual(['?'])
  })
})
