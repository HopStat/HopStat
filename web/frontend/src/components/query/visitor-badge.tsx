import { useEffect, useState } from 'react'
import { MapPin } from 'lucide-react'
import { api } from '@/lib/api-client'
import { compactAsMapName } from '@/lib/as-info'
import { CountryFlag } from '@/components/ui/country-flag'
import { cn } from '@/lib/utils'
import type { AddressFamily, MyIPResult } from '@/types/domain'
import { addressFamilyError } from '@/lib/address-family'
import { useI18n } from '@/contexts/i18n-context'

interface Props {
  onTraceroute: (ip: string) => void
  className?: string
  addressFamily?: AddressFamily
}

function displayISP(info: MyIPResult): string {
  return compactAsMapName(info.asn_short ?? '') || compactAsMapName(info.asn_org ?? '')
}

export function VisitorBadge({ onTraceroute, className, addressFamily }: Props) {
  const { t } = useI18n()
  const [info, setInfo] = useState<MyIPResult | null>(null)

  useEffect(() => {
    api.get<MyIPResult>('/myip').then(setInfo).catch(() => {})
  }, [])

  if (!info?.ip) return null

  const isp = displayISP(info)
  const city = info.city?.trim() ?? ''
  const cc = info.country_code?.trim().toLocaleUpperCase('en-US') ?? ''
  const familyError = addressFamilyError({ address_family: addressFamily }, info.ip)
  const titleParts = [info.ip, isp, city, info.country?.trim() || cc, familyError && t(familyError)].filter(Boolean)

  return (
    <button
      type="button"
      aria-disabled={familyError ? true : undefined}
      onClick={() => { if (!familyError) onTraceroute(info.ip) }}
      title={titleParts.join(' • ')}
      className={cn(
        'visitor-ip-badge inline-flex w-fit max-w-full h-7 items-center justify-center gap-1.5 rounded-md px-2.5 text-xs font-semibold leading-none',
        className,
      )}
    >
      <MapPin className="visitor-ip-badge__icon w-3.5 h-3.5 shrink-0" />
      <span className="inline-flex min-w-0 items-center justify-center gap-x-1 font-mono">
        <span className="visitor-ip-badge__ip shrink-0 whitespace-nowrap">{info.ip}</span>
        {(isp || city) && (
          <span className="visitor-ip-badge__meta hidden sm:inline-flex items-center gap-x-1">
            {isp && <span className="whitespace-nowrap">{isp}</span>}
            {isp && city && <span className="shrink-0">•</span>}
            {city && <span className="whitespace-nowrap">{city}</span>}
          </span>
        )}
      </span>
      {cc && (
        <CountryFlag
          code={cc}
          width={16}
          height={11}
          className="visitor-ip-badge__flag rounded-[1px] shadow-none shrink-0 w-[1.35em] h-[0.95em] object-cover"
        />
      )}
    </button>
  )
}
