import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { saveAppearanceCache } from '@/lib/appearance-cache'
import { jsonResponse, mockApi } from '@/test/mock-api'
import { settingsDefaults, useSettings } from './settings-context'
import { SettingsProvider } from './settings-provider'

const ROUTE = 'GET /api/v1/settings'

async function mount() {
  const { result } = renderHook(() => useSettings(), { wrapper: SettingsProvider })
  const initial = result.current
  await waitFor(() => expect(result.current.loading).toBe(false))
  return { result, initial }
}

describe('SettingsProvider', () => {
  it('starts from the cached appearance, then takes the server settings', async () => {
    saveAppearanceCache({ header_color: '#112233', site_name: 'Cached', site_description: 'Old' }, 'light')
    mockApi({ [ROUTE]: { data: { site_name: 'Server', active_languages: 'de' } } })
    const { result, initial } = await mount()

    expect(initial.loading).toBe(true)
    expect(initial.settings).toEqual({
      ...settingsDefaults, header_color: '#112233', site_name: 'Cached', site_description: 'Old',
    })
    expect(result.current.settings).toEqual({ ...settingsDefaults, site_name: 'Server', active_languages: 'de' })
  })

  it('uses the default languages when the server has none', async () => {
    mockApi({ [ROUTE]: { data: { site_name: 'Server', active_languages: '' } } })
    expect((await mount()).result.current.settings.active_languages).toBe('en,tr')
  })

  it.each([
    ['answers with an error', () => jsonResponse({ error: 'boom' }, 500)],
    ['is unreachable', () => { throw new Error('offline') }],
  ])('keeps the defaults when the server %s', async (_case, handler) => {
    mockApi({ [ROUTE]: handler })
    expect((await mount()).result.current.settings).toEqual(settingsDefaults)
  })

  it('picks up saved changes on reload', async () => {
    const { routes } = mockApi({ [ROUTE]: { data: { site_name: 'Before' } } })
    const { result } = await mount()
    routes[ROUTE] = { data: { site_name: 'After' } }
    act(() => result.current.reload())
    await waitFor(() => expect(result.current.settings.site_name).toBe('After'))
  })

  it('falls back to defaults outside a provider', () => {
    const { result } = renderHook(() => useSettings())
    expect(result.current.settings).toBe(settingsDefaults)
    expect(result.current.loading).toBe(true)
    expect(() => result.current.reload()).not.toThrow()
  })
})
