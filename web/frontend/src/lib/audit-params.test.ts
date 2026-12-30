import { describe, expect, it } from 'vitest'
import { commandBadgeLabel, extractAuditTarget, formatAuditParams } from './audit-params'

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

describe('audit params from older versions', () => {
  it.each([
    [undefined, '—', '—'],
    ['{"Target":"9.9.9.9"}', '9.9.9.9', '9.9.9.9'],
    ['{"ping_count":3}', '—', '{"ping_count":3}'],
    ['{"target":"a.example","ping_count":3,"max_hops":20,"protocol":"icmp","size":64,"x":null,"y":" "}',
      'a.example', 'a.example · count 3 · max hops 20 · icmp · size 64'],
    ['{"target":"cut.example","ping', 'cut.example', 'cut.example'],
    ['{broken', '{broken', '{broken'],
  ])('reads %j', (raw, target, formatted) => {
    expect(extractAuditTarget(raw)).toBe(target)
    expect(formatAuditParams(raw)).toBe(formatted)
  })
})

describe('commandBadgeLabel', () => {
  it('falls back to the command name without a translation', () => {
    const t = (key: string) => (key === 'cmd.ping' ? 'Ping' : key)
    expect(commandBadgeLabel('ping', t)).toBe('Ping')
    expect(commandBadgeLabel('mtr', t)).toBe('mtr')
  })
})
