import { applyBrandColor } from '@/lib/brand-color'
import { parseQueryLocation } from '@/lib/query-share'
import {
  applyAppearanceCache,
  applyThemeClass,
  getInitialTheme,
  readAppearanceCache,
  saveAppearanceCache,
  type AppearanceSettings,
} from '@/lib/appearance-cache'

declare global {
  interface Window {
    __HOPSTAT_BOOTSTRAP__?: Partial<AppearanceSettings>
  }
}

function applyDocumentTitle(siteName?: string) {
  // A shared query link arrives with its own title from the server.
  if (parseQueryLocation(window.location.pathname, window.location.search)) return
  const name = siteName?.trim()
  if (name) document.title = name
}

function loadSettingsSync(): Partial<AppearanceSettings> | null {
  try {
    const xhr = new XMLHttpRequest()
    xhr.open('GET', '/api/v1/settings', false)
    xhr.send()
    if (xhr.status < 200 || xhr.status >= 300) return null
    const json = JSON.parse(xhr.responseText) as { data?: Partial<AppearanceSettings> }
    return json.data ?? null
  } catch {
    return null
  }
}

/** Asks for the data the public page opens with while its script is still downloading. The
 *  attributes have to match the later fetch, or the browser would ask twice. */
function preloadPublicData() {
  if (window.location.pathname.startsWith('/admin')) return
  for (const [path, crossOrigin] of [
    ['/settings', 'anonymous'],
    ['/nodes', 'use-credentials'],
  ]) {
    const link = document.createElement('link')
    link.rel = 'preload'
    link.as = 'fetch'
    link.crossOrigin = crossOrigin
    link.href = `/api/v1${path}`
    document.head.append(link)
  }
}

export function runAppearanceBoot() {
  preloadPublicData()
  const theme = getInitialTheme()
  applyThemeClass(theme)

  const cached = readAppearanceCache()
  if (cached) {
    applyAppearanceCache(cached)
    applyDocumentTitle(cached.site_name)
    return
  }

  const bootstrap = window.__HOPSTAT_BOOTSTRAP__
  if (bootstrap?.header_color) {
    applyBrandColor(bootstrap.header_color, theme)
    applyDocumentTitle(bootstrap.site_name)
    saveAppearanceCache(
      {
        header_color: bootstrap.header_color,
        site_name: bootstrap.site_name ?? 'Looking Glass',
        site_description: bootstrap.site_description,
        logo_path: bootstrap.logo_path,
      },
      theme,
    )
    return
  }

  const settings = loadSettingsSync()
  if (!settings?.header_color) return

  applyBrandColor(settings.header_color, theme)
  applyDocumentTitle(settings.site_name)
  saveAppearanceCache(
    {
      header_color: settings.header_color,
      site_name: settings.site_name ?? 'Looking Glass',
      site_description: settings.site_description,
      logo_path: settings.logo_path,
    },
    theme,
  )
}
