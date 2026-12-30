import { useEffect, useRef } from 'react'
import { useLocation } from 'react-router-dom'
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
  const { pathname, search } = useLocation()
  const linked = parseQueryLocation(pathname, search)
  const linkedKey = linked && `${linked.command}|${linked.target}`
  // The query whose tags the server wrote, until this component has replaced them.
  const servedKeyRef = useRef(linkedKey)

  useEffect(() => {
    const siteName = settings.site_name?.trim() || 'Looking Glass'
    const description = settings.site_description?.trim() || ''
    const logoUrl = settings.logo_path?.trim() ? absoluteAssetUrl(settings.logo_path) : ''

    // iOS ignores an SVG touch icon; the default PNG from index.html stays in that case.
    if (logoUrl && /\.(png|webp|jpe?g)$/i.test(logoUrl.split('?')[0])) upsertLink('apple-touch-icon', logoUrl)

    // A query link arrives with its title and share tags written by the server from the
    // query's last result (internal/sharepreview). Site-wide values would only overwrite them,
    // but once the visitor moves on, those tags describe a page that is no longer shown.
    if (!pageTitle && linkedKey !== null && linkedKey === servedKeyRef.current) return
    servedKeyRef.current = null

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
    upsertMeta('name', 'twitter:card', 'summary')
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
  }, [settings.site_name, settings.site_description, settings.logo_path, settings.header_color, structuredData, pageTitle, linkedKey])

  return null
}
