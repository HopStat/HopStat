import { useEffect } from 'react'
import { useSettings } from '@/contexts/settings-context'
import { parseQueryLocation } from '@/lib/query-share'
import { absoluteAssetUrl, upsertJsonLd, upsertLink, upsertMeta } from '@/lib/site-seo'

interface Props {
  /** Include WebSite / Organization JSON-LD (homepage). */
  structuredData?: boolean
  /** Optional page suffix, e.g. "Admin". */
  pageTitle?: string
}

export function SiteDocumentHead({ structuredData = false, pageTitle }: Props) {
  const { settings } = useSettings()

  useEffect(() => {
    const siteName = settings.site_name?.trim() || 'Looking Glass'
    const description = settings.site_description?.trim() || ''
    const logoUrl = settings.logo_path?.trim() ? absoluteAssetUrl(settings.logo_path) : ''

    // iOS ignores an SVG touch icon; the default PNG from index.html stays in that case.
    if (logoUrl && /\.(png|webp|jpe?g)$/i.test(logoUrl.split('?')[0])) upsertLink('apple-touch-icon', logoUrl)

    // A query link arrives with its title and share tags written by the server from the
    // query's last result (internal/sharepreview). Site-wide values would only overwrite them.
    if (!pageTitle && parseQueryLocation(window.location.pathname, window.location.search)) return

    const documentTitle = pageTitle
      ? `${pageTitle} | ${siteName}`
      : description
        ? `${siteName} — ${description}`
        : siteName
    document.title = documentTitle

    upsertMeta('name', 'description', description)
    upsertMeta('property', 'og:type', 'website')
    upsertMeta('property', 'og:title', siteName)
    upsertMeta('property', 'og:description', description)
    upsertMeta('property', 'og:site_name', siteName)
    upsertMeta('property', 'og:url', window.location.origin)
    upsertMeta('name', 'twitter:card', logoUrl ? 'summary' : 'summary')
    upsertMeta('name', 'twitter:title', siteName)
    upsertMeta('name', 'twitter:description', description)

    upsertMeta('name', 'theme-color', settings.header_color)
    upsertMeta('name', 'apple-mobile-web-app-title', siteName)

    if (logoUrl) {
      upsertMeta('property', 'og:image', logoUrl)
      upsertMeta('name', 'twitter:image', logoUrl)
    }

    if (structuredData) {
      upsertJsonLd('hopstat-site-jsonld', {
        '@context': 'https://schema.org',
        '@type': 'WebSite',
        name: siteName,
        description: description || undefined,
        url: window.location.origin,
        publisher: logoUrl
          ? {
              '@type': 'Organization',
              name: siteName,
              logo: {
                '@type': 'ImageObject',
                url: logoUrl,
              },
            }
          : {
              '@type': 'Organization',
              name: siteName,
            },
      })
    } else {
      upsertJsonLd('hopstat-site-jsonld', null)
    }
  }, [settings.site_name, settings.site_description, settings.logo_path, settings.header_color, structuredData, pageTitle])

  return null
}
