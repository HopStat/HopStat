import { describe, expect, it } from 'vitest'
import { addressFamilyError, restrictedFamily, targetFamily } from './address-family'

describe('address family', () => {
  it('detects literal targets', () => {
    expect(targetFamily('8.8.8.8')).toBe('ipv4')
    expect(targetFamily(' 1.1.1.0/24 ')).toBe('ipv4')
    expect(targetFamily('2001:4860::/32')).toBe('ipv6')
    expect(targetFamily('::ffff:8.8.8.8')).toBe('ipv4')
    expect(targetFamily('example.com')).toBeNull()
    expect(targetFamily('999.1.1.1')).toBeNull()
    expect(targetFamily('1::2::3')).toBeNull()
  })

  it('reads the node restriction', () => {
    expect(restrictedFamily(undefined)).toBeNull()
    expect(restrictedFamily({ address_family: 'dual' })).toBeNull()
    expect(restrictedFamily({ address_family: 'ipv6' })).toBe('ipv6')
  })

  it('rejects only the other family', () => {
    expect(addressFamilyError({ address_family: 'ipv6' }, '8.8.8.8')).toBe('error.ipv6_only')
    expect(addressFamilyError({ address_family: 'ipv4' }, '2001:db8::1')).toBe('error.ipv4_only')
    expect(addressFamilyError({ address_family: 'ipv6' }, '2001:db8::1')).toBeNull()
    expect(addressFamilyError({ address_family: 'ipv6' }, 'example.com')).toBeNull()
    expect(addressFamilyError({}, '8.8.8.8')).toBeNull()
  })
})
