import { describe, expect, it, vi } from 'vitest'
import { compareVersions, getLastSeenVersion, setLastSeenVersion, shouldShowPostUpdateWhatsNew } from './version-seen'

describe('version-seen', () => {
  it('compares semver parts', () => {
    expect(compareVersions('v2.1.63', 'v2.1.62')).toBeGreaterThan(0)
    expect(compareVersions('v2.1.62', 'v2.1.63')).toBeLessThan(0)
    expect(compareVersions('v2.1.62', 'v2.1.62')).toBe(0)
  })

  it('shows post-update when current is newer than last seen', () => {
    localStorage.setItem('hopstat_admin_last_seen_version', 'v2.1.62')
    expect(shouldShowPostUpdateWhatsNew('v2.1.63')).toBe(true)
    expect(shouldShowPostUpdateWhatsNew('v2.1.62')).toBe(false)
    localStorage.removeItem('hopstat_admin_last_seen_version')
  })

  it('skips post-update when no baseline version exists', () => {
    localStorage.removeItem('hopstat_admin_last_seen_version')
    expect(shouldShowPostUpdateWhatsNew('v2.1.63')).toBe(false)
  })
})

describe('last seen version', () => {
  it('treats missing parts as zero', () => {
    expect(compareVersions('2', '2.0.0')).toBe(0)
    expect(compareVersions('', '0.0.1')).toBe(-1)
  })

  it('remembers the version it was given', () => {
    expect(getLastSeenVersion()).toBe('')
    setLastSeenVersion(' v2.2.0 ')
    expect(getLastSeenVersion()).toBe('v2.2.0')
  })

  it('does without storage when it is blocked', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('denied') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('denied') })
    expect(() => setLastSeenVersion('v2.2.0')).not.toThrow()
    expect(shouldShowPostUpdateWhatsNew('v9.0.0')).toBe(false)
  })
})
