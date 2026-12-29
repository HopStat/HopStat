import { act, render, renderHook, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n, { SUPPORTED_LOCALES } from '@/i18n/index'
import { getLocaleLabelKey, useI18n } from './i18n-context'
import { I18nProvider } from './i18n-provider'
import { SettingsContext, settingsDefaults } from './settings-context'

const STORAGE_KEY = 'hopstat-locale'
let ctx: ReturnType<typeof useI18n>

function Probe() {
  const value = useI18n()
  return <p ref={() => { ctx = value }}>{value.t('query.failed')}</p>
}

const tree = (languages: string, loading = false) => (
  <SettingsContext.Provider value={{ settings: { ...settingsDefaults, active_languages: languages }, loading, reload: () => {} }}>
    <I18nProvider><Probe /></I18nProvider>
  </SettingsContext.Provider>
)

const mount = async (languages: string, loading = false) => {
  const view = render(tree(languages, loading))
  await act(async () => {})
  return view
}

const text = (locale: string) => i18n.getFixedT(locale)('query.failed')

beforeEach(async () => {
  await i18n.changeLanguage('en')
  document.documentElement.lang = ''
})

describe('I18nProvider', () => {
  it('shows real text, never raw keys, while the settings load', async () => {
    await mount('en,tr', true)
    expect(screen.getByText(text('en'))).toBeTruthy()
    expect(ctx).toMatchObject({ locale: 'en', activeLocales: ['en'], ready: false })
    act(() => ctx.setLocale('en'))
    expect(localStorage.getItem(STORAGE_KEY)).toBeNull()
  })

  it('opens in the saved language', async () => {
    localStorage.setItem(STORAGE_KEY, 'tr')
    await mount('en,tr')
    expect(ctx).toMatchObject({ locale: 'tr', activeLocales: ['en', 'tr'], ready: true })
    expect(screen.getByText(text('tr'))).toBeTruthy()
    expect(document.documentElement.lang).toBe('tr')
  })

  // The provider used to correct an inactive language in a second effect that ran after the
  // saved choice was applied, so the first active language won over the one the user picked.
  it('keeps the saved language when English is not offered', async () => {
    localStorage.setItem(STORAGE_KEY, 'de')
    const { rerender } = await mount('en,tr', true)
    rerender(tree('tr,de'))
    await act(async () => {})
    expect(ctx.locale).toBe('de')
    expect(i18n.language).toBe('de')
    expect(document.documentElement.lang).toBe('de')
  })

  it('switches and remembers an active language, and ignores an inactive one', async () => {
    await mount('en,tr')
    await act(async () => ctx.setLocale('tr'))
    expect(ctx.locale).toBe('tr')
    expect(screen.getByText(text('tr'))).toBeTruthy()
    expect(document.documentElement.lang).toBe('tr')
    expect(localStorage.getItem(STORAGE_KEY)).toBe('tr')

    await act(async () => ctx.setLocale('fr'))
    expect(ctx.locale).toBe('tr')
    expect(localStorage.getItem(STORAGE_KEY)).toBe('tr')
  })

  it('still switches when storage is blocked', async () => {
    await mount('en,tr')
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('denied') })
    await act(async () => ctx.setLocale('tr'))
    expect(ctx.locale).toBe('tr')
  })

  it('moves to an offered language when the current one is turned off', async () => {
    localStorage.setItem(STORAGE_KEY, 'tr')
    const { rerender } = await mount('en,tr')
    rerender(tree('fr'))
    expect(ctx.locale).toBe('fr')
    await act(async () => {})
    expect(ctx.locale).toBe('fr')
    expect(screen.getByText(text('fr'))).toBeTruthy()
    expect(document.documentElement.lang).toBe('fr')
  })

  it('does not finish the language switch after it is unmounted', async () => {
    localStorage.setItem(STORAGE_KEY, 'tr')
    render(tree('en,tr')).unmount()
    await act(async () => {})
    expect(document.documentElement.lang).toBe('')
  })
})

describe('i18n context', () => {
  it('refuses to be used outside its provider', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(() => renderHook(() => useI18n())).toThrow('useI18n must be used within I18nProvider')
  })

  it('has a translated label for every language', () => {
    for (const locale of SUPPORTED_LOCALES) {
      expect(i18n.exists(getLocaleLabelKey(locale))).toBe(true)
    }
  })
})
