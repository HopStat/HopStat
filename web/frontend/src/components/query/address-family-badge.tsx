import { useI18n } from '@/contexts/i18n-context'
import { restrictedFamily } from '@/lib/address-family'
import type { Node } from '@/types/domain'

export function AddressFamilyBadge({ node }: { node: Pick<Node, 'address_family'> }) {
  const { t } = useI18n()
  const family = restrictedFamily(node)
  if (!family) return null
  return <span className="address-family-badge">{t(`family.${family}_only`)}</span>
}
