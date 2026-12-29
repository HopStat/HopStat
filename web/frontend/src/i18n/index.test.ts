import { describe, expect, it, vi } from 'vitest'
import i18n, {
  detectSystemLocale,
  parseActiveLanguages,
  persistLocale,
  readPersistedLocale,
  resolveInitialLocale,
  SUPPORTED_LOCALES,
} from './index'
import de from './de.json'
import en from './en.json'
import fr from './fr.json'
import ru from './ru.json'
import tr from './tr.json'
import { translateBgpRawMessage } from '@/lib/query-errors'

const STORAGE_KEY = 'hopstat-locale'

function browser(languages: string[] | undefined, language = '') {
  vi.stubGlobal('navigator', { languages, language })
}

function flatten(node: object, prefix = ''): Record<string, string> {
  return Object.assign({}, ...Object.entries(node).map(([key, value]) =>
    typeof value === 'string' ? { [prefix + key]: value } : flatten(value as object, `${prefix}${key}.`)))
}

const placeholders = (text: string) => (text.match(/\{\{?\w+\}?\}/g) ?? []).sort()

describe('translation files', () => {
  const base = flatten(en)

  it.each(Object.entries({ de, fr, ru, tr }))('%s has the same keys and placeholders as English', (_code, file) => {
    const other = flatten(file)
    expect(Object.keys(other).sort()).toEqual(Object.keys(base).sort())
    for (const [key, text] of Object.entries(base)) {
      expect(other[key].trim(), key).not.toBe('')
      expect(placeholders(other[key]), key).toEqual(placeholders(text))
    }
  })

  it.each(SUPPORTED_LOCALES)('names the target of an empty BGP lookup in %s', locale => {
    expect(translateBgpRawMessage(i18n.getFixedT(locale), 'no BGP data for 1.1.1.0/24')).toContain('1.1.1.0/24')
  })
})

describe('parseActiveLanguages', () => {
  it('keeps the known languages in order', () => {
    expect(parseActiveLanguages(' DE, xx,tr ')).toEqual(['de', 'tr'])
  })

  it.each([undefined, '  ', 'xx,yy'])('falls back to English and Turkish for %j', raw => {
    expect(parseActiveLanguages(raw)).toEqual(['en', 'tr'])
  })
})

describe('detectSystemLocale', () => {
  it('takes the first browser language that is active', () => {
    browser(['fr-CA', 'DE-at', 'en'])
    expect(detectSystemLocale(['en', 'de'])).toBe('de')
    browser(undefined, 'tr')
    expect(detectSystemLocale(['en', 'tr'])).toBe('tr')
  })

  it('falls back to English, then to the first active language', () => {
    browser(['ja'])
    expect(detectSystemLocale(['tr', 'en'])).toBe('en')
    expect(detectSystemLocale(['tr', 'de'])).toBe('tr')
    expect(detectSystemLocale([])).toBe('en')
  })

  it('assumes English without a navigator', () => {
    vi.stubGlobal('navigator', undefined)
    expect(detectSystemLocale(['tr', 'en'])).toBe('en')
  })
})

describe('saved language', () => {
  it('wins over the browser while it is active', () => {
    browser(['fr'])
    persistLocale('de')
    expect(resolveInitialLocale(['fr', 'de'])).toBe('de')
    expect(resolveInitialLocale(['fr', 'en'])).toBe('fr')
  })

  it('is ignored when it is not a known language', () => {
    localStorage.setItem(STORAGE_KEY, 'xx')
    expect(readPersistedLocale()).toBeNull()
  })

  it('is optional when storage is blocked', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('denied') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('denied') })
    expect(() => persistLocale('de')).not.toThrow()
    expect(readPersistedLocale()).toBeNull()
  })

  it('is neither read nor written without a window', () => {
    localStorage.setItem(STORAGE_KEY, 'de')
    vi.stubGlobal('window', undefined)
    persistLocale('fr')
    expect(readPersistedLocale()).toBeNull()
    expect(localStorage.getItem(STORAGE_KEY)).toBe('de')
  })
})

describe('startup', () => {
  it.each([
    ['the saved language', 'fr', 'fr'],
    ['the browser language', null, 'ru'],
  ])('starts in %s', async (_case, saved, expected) => {
    if (saved) localStorage.setItem(STORAGE_KEY, saved)
    browser(['ru-RU'])
    vi.resetModules()
    const fresh = await import('./index')
    expect(fresh.default.language).toBe(expected)
  })
})
