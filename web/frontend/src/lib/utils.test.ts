import { describe, expect, it } from 'vitest'
import { cn, formatLoss, formatRTT } from './utils'

describe('utils', () => {
  it('lets a later class win over a conflicting one', () => {
    expect(cn('p-2 text-sm', undefined, 'p-4')).toBe('text-sm p-4')
  })

  it('formats round-trip times', () => {
    expect(formatRTT(0.25)).toBe('250.0µs')
    expect(formatRTT(12.5)).toBe('12.50ms')
    for (const missing of [null, undefined, NaN]) expect(formatRTT(missing)).toBe('—')
  })

  it('formats packet loss', () => {
    expect(formatLoss(0)).toBe('0.0%')
    expect(formatLoss(33.333)).toBe('33.3%')
    for (const missing of [null, undefined, Infinity]) expect(formatLoss(missing)).toBe('—')
  })
})
