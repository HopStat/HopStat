import { describe, expect, it } from 'vitest'
import { extractAuditTarget, formatAuditParams } from './audit-params'

describe('extractAuditTarget', () => {
  it('drops the extras from formatted params', () => {
    expect(extractAuditTarget('1.1.1.1 · count 10')).toBe('1.1.1.1')
    expect(extractAuditTarget('2001:db8::1 · max hops 20 · icmp')).toBe('2001:db8::1')
  })

  it('keeps a plain target', () => {
    expect(extractAuditTarget(' 8.8.8.8 ')).toBe('8.8.8.8')
  })

  it('reads legacy JSON params', () => {
    expect(extractAuditTarget('{"target":"9.9.9.9","ping_count":3}')).toBe('9.9.9.9')
  })

  it('returns a dash when empty', () => {
    expect(extractAuditTarget('')).toBe('—')
  })
})

describe('formatAuditParams', () => {
  it('leaves formatted params intact', () => {
    expect(formatAuditParams('1.1.1.1 · count 10')).toBe('1.1.1.1 · count 10')
  })
})
