import { describe, expect, it } from 'vitest'
import { translateBgpRawMessage, translateQueryError } from './query-errors'

const t = (key: string) => key

describe('translateQueryError', () => {
  it('reports a driver failure as an unavailable node', () => {
    expect(translateQueryError(t, 'DRIVER_ERROR', 'node is unavailable')).toBe('error.node_unavailable')
  })

  it('keeps internal errors internal', () => {
    expect(translateQueryError(t, 'INTERNAL_ERROR')).toBe('error.internal')
  })
})

describe('translateQueryError fallbacks', () => {
  it.each([
    ['SOMETHING_NEW', ' Command Timed Out ', 'error.timeout'],
    [undefined, ' disk is full ', 'disk is full'],
    ['SOMETHING_NEW', '  ', 'query.failed'],
    [undefined, undefined, 'query.failed'],
  ])('translates code %j with message %j', (code, message, expected) => {
    expect(translateQueryError(t, code, message)).toBe(expected)
  })
})

describe('translateBgpRawMessage', () => {
  it('translates only the lines that report a missing route', () => {
    const translate = () => 'Keine Route: {{target}}'
    expect(translateBgpRawMessage(translate, 'header\n  No matching BGP routes for 1.1.1.0/24\n tail'))
      .toBe('header\nKeine Route: 1.1.1.0/24\n tail')
  })
})
