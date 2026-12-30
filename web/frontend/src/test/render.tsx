import type { ReactNode } from 'react'
import { render } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { AuthContext } from '@/contexts/auth-context'
import { I18nProvider } from '@/contexts/i18n-provider'
import { SettingsContext, settingsDefaults, type SiteSettings } from '@/contexts/settings-context'
import { ThemeProvider } from '@/contexts/theme-provider'

interface Options {
  route?: string
  settings?: Partial<SiteSettings>
  auth?: Partial<NonNullable<React.ContextType<typeof AuthContext>>>
  reload?: () => void
}

/** Renders inside the app's providers, with settings and auth supplied by the test. */
export function renderApp(ui: ReactNode, { route = '/', settings, auth, reload = () => {} }: Options = {}) {
  return render(
    <MemoryRouter initialEntries={[route]}>
      <SettingsContext.Provider value={{ settings: { ...settingsDefaults, ...settings }, loading: false, reload }}>
        <ThemeProvider>
          <I18nProvider>
            <AuthContext.Provider
              value={{ isAuthenticated: true, ready: true, login: async () => {}, logout: async () => {}, ...auth }}
            >
              {ui}
            </AuthContext.Provider>
          </I18nProvider>
        </ThemeProvider>
      </SettingsContext.Provider>
    </MemoryRouter>,
  )
}
