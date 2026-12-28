import { describe, expect, it } from 'vitest'
import { translateQueryError } from './query-errors'

const t = (key: string) => key

describe('translateQueryError', () => {
  it('reports a driver failure as an unavailable node', () => {
    expect(translateQueryError(t, 'DRIVER_ERROR', 'node is unavailable')).toBe('error.node_unavailable')
  })

  it('keeps internal errors internal', () => {
    expect(translateQueryError(t, 'INTERNAL_ERROR')).toBe('error.internal')
  })
})
