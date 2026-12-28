import type { AddressFamily, Node } from '@/types/domain'

export type RestrictedFamily = Exclude<AddressFamily, 'dual'>

export function restrictedFamily(node: Pick<Node, 'address_family'> | undefined): RestrictedFamily | null {
  const family = node?.address_family
  return family === 'ipv4' || family === 'ipv6' ? family : null
}

const IPV4_RE = /^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/

/** The family of a literal IP or prefix, or null for anything else such as a hostname. */
export function targetFamily(target: string): RestrictedFamily | null {
  const host = target.trim().split('/')[0]
  if (IPV4_RE.test(host)) return 'ipv4'
  if (!host.includes(':') || !/^[0-9a-f:.]+$/i.test(host)) return null
  try {
    const parsed = new URL(`http://[${host}]/`).hostname
    return parsed.startsWith('[::ffff:') && /^\[::ffff:[0-9a-f]+:[0-9a-f]+\]$/.test(parsed) ? 'ipv4' : 'ipv6'
  } catch {
    return null
  }
}

/** The error key for a target the node cannot query, or null when it is allowed. */
export function addressFamilyError(node: Pick<Node, 'address_family'> | undefined, target: string): string | null {
  const allowed = restrictedFamily(node)
  if (!allowed) return null
  const family = targetFamily(target)
  if (!family || family === allowed) return null
  return `error.${allowed}_only`
}
