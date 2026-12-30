import { expect, it, vi } from 'vitest'
import { act, screen } from '@testing-library/react'
import { APPEARANCE_CACHE_KEY, saveAppearanceCache } from '@/lib/appearance-cache'
import { installMode } from '@/lib/install-prompt'
import { mockApi } from '@/test/mock-api'

vi.mock('./App', async () => {
  const { useAuth } = await import('@/contexts/auth-context')
  const { useI18n } = await import('@/contexts/i18n-context')
  const { useSettings } = await import('@/contexts/settings-context')
  const { useTheme } = await import('@/contexts/theme-context')
  return {
    default: function App() {
      const { isAuthenticated } = useAuth()
      const { settings } = useSettings()
      return <p>{[settings.site_name, isAuthenticated ? 'signed in' : 'guest', useI18n().t('cmd.ping'), useTheme().theme].join(', ')}</p>
    },
  }
})

it('starts the app inside its providers and listens for the install prompt', async () => {
  mockApi({ 'GET /api/v1/settings': { data: { site_name: 'Example LG', header_color: '#336699' } }, 'GET /api/v1/auth/session': {} })
  document.head.innerHTML = '<meta name="viewport" content="width=device-width">'
  document.body.innerHTML = '<div id="root"></div>'
  Object.defineProperty(navigator, 'virtualKeyboard', { value: {}, configurable: true })

  await act(async () => { await import('./main') })

  expect(screen.getByText('Example LG, signed in, Ping, light')).toBeTruthy()
  expect(localStorage.getItem(APPEARANCE_CACHE_KEY)).toContain('#336699')
  expect(document.querySelector('meta')!.content).toContain('interactive-widget=overlays-content')
  act(() => { window.dispatchEvent(new Event('beforeinstallprompt')) })
  expect(installMode()).toBe('prompt')
})

it('applies the stored appearance before the app loads', async () => {
  saveAppearanceCache({ header_color: '#336699', site_name: 'Cached LG' }, 'light')
  document.documentElement.removeAttribute('style')
  document.title = 'Looking Glass'
  await import('./appearance-boot')
  expect(document.title).toBe('Cached LG')
  expect(document.documentElement.style.getPropertyValue('--brand')).toBeTruthy()
})
