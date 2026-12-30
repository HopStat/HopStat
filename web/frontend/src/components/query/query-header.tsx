import { Sun, Moon } from 'lucide-react'
import { InstallAppButton } from '@/components/query/install-app-button'
import { LocaleSwitcher } from '@/components/query/locale-switcher'
import { useMyIP } from '@/hooks/use-my-ip'
import { VisitorBadge } from '@/components/query/visitor-badge'
import { Button } from '@/components/ui/button'
import { useI18n } from '@/contexts/i18n-context'
import { useTheme } from '@/contexts/theme-context'
import { cn } from '@/lib/utils'
import type { AddressFamily } from '@/types/domain'

interface Props {
  siteName: string
  siteDescription?: string
  logoPath?: string
  onTraceroute: (ip: string) => void
  onHomeClick: () => void
  addressFamily?: AddressFamily
}

export function QueryHeader({ siteName, siteDescription, logoPath, onTraceroute, onHomeClick, addressFamily }: Props) {
  const { theme, toggleTheme } = useTheme()
  const { t } = useI18n()
  // Read once here: the badge is rendered twice, for the desktop and the mobile layout.
  const visitor = useMyIP()
  const hasLogo = Boolean(logoPath?.trim())

  const themeButton = (
    <Button
      variant="outline"
      size="icon"
      className="query-header__theme h-7 w-7 rounded-md shrink-0"
      aria-label={t('nav.toggle_theme')}
      onClick={toggleTheme}
    >
      {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
    </Button>
  )

  const headerToolbar = (
    <>
      <InstallAppButton />
      <LocaleSwitcher />
      {themeButton}
    </>
  )

  return (
    <header
      className={cn('query-header relative bg-transparent', hasLogo && 'query-header--has-logo')}
      itemScope
      itemType="https://schema.org/Organization"
    >
      <div className="query-header__layout">
        <div className="query-header__brand">
          {hasLogo && (
            <button
              type="button"
              onClick={onHomeClick}
              title={siteName}
              className="query-header__logo query-header__home shrink-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand-accent-ui"
            >
              <img
                key={logoPath}
                src={logoPath}
                alt={siteName}
                itemProp="logo"
                className="h-11 w-11 sm:h-14 sm:w-14 object-contain"
              />
            </button>
          )}

          <div className="query-header__content min-w-0">
            <h1
              className="query-header__title font-display text-left truncate"
              itemProp="name"
            >
              <button type="button" onClick={onHomeClick} className="query-header__home">
                {siteName}
              </button>
            </h1>

            <div className="query-header__line-row">
              <span className="query-header__rule-lead" aria-hidden="true" />
              <div className="query-header__line-end">
                <VisitorBadge info={visitor} onTraceroute={onTraceroute} addressFamily={addressFamily} className="query-header__rule-ip shrink-0" />
                <div className="query-header__toolbar query-header__toolbar--desktop">
                  {headerToolbar}
                </div>
              </div>
            </div>

            {siteDescription ? (
              <p className="query-header__subtitle truncate" itemProp="description">
                <button type="button" onClick={onHomeClick} className="query-header__home">
                  {siteDescription}
                </button>
              </p>
            ) : (
              <span className="query-header__subtitle-spacer" aria-hidden="true" />
            )}
          </div>

          <div className="query-header__toolbar query-header__toolbar--mobile">
            {headerToolbar}
          </div>
        </div>

        <div className="query-header__visitor-mobile">
          <VisitorBadge info={visitor} onTraceroute={onTraceroute} addressFamily={addressFamily} className="max-w-full" />
        </div>
      </div>
    </header>
  )
}
