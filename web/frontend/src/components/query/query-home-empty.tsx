import { useEffect, useState } from 'react'
import { Activity, CornerDownLeft, GitBranch, Route } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useI18n } from '@/contexts/i18n-context'
import { listQueryHistory, type QueryHistoryRecord } from '@/lib/query-history-db'
import { dedupeQueryHistory } from '@/lib/query-history-search'
import type { Node, QuickQuery } from '@/types/domain'
import { addressFamilyError } from '@/lib/address-family'

/** Recent queries carry no description, so more of them fit than quick-start cards. */
const RECENT_LIMIT = 8

interface Props {
  onQuickStart: (command: string, target: string, nodeId?: number | null) => void
  nodes?: Node[]
  selectedNodeId?: string
}

const iconByCommand: Record<string, LucideIcon> = {
  ping: Activity,
  traceroute: Route,
  bgp_route: GitBranch,
}

const descKeyByCommand: Record<string, string> = {
  ping: 'query.home_ping_hint',
  traceroute: 'query.home_traceroute_hint',
  bgp_route: 'query.home_bgp_hint',
}

const commandLabelKeys: Record<string, string> = {
  ping: 'cmd.ping',
  traceroute: 'cmd.traceroute',
  bgp_route: 'cmd.bgp_route',
}

export function QueryHomeEmpty({ onQuickStart, nodes = [], selectedNodeId = '' }: Props) {
  const { t } = useI18n()
  const [allItems, setItems] = useState<QuickQuery[]>([])
  const [allRecent, setRecent] = useState<QueryHistoryRecord[]>([])
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    fetch('/api/v1/quick-queries')
      .then(res => res.json())
      .then(json => setItems(json.data ?? []))
      .catch(() => setItems([]))
      .finally(() => setLoading(false))
  }, [])

  useEffect(() => {
    listQueryHistory()
      .then(setRecent)
      .catch(() => setRecent([]))
  }, [])

  const allowed = (target: string, nodeId?: number | null) => {
    const node = nodes.find(n => n.id === nodeId) ?? nodes.find(n => String(n.id) === selectedNodeId)
    return !addressFamilyError(node, target)
  }
  const items = allItems.filter(item => allowed(item.target, item.node_id))
  // Filtered before the limit, so entries that cannot run do not crowd out those that can.
  const recent = dedupeQueryHistory(allRecent.filter(entry => allowed(entry.target, entry.nodeId)), RECENT_LIMIT)

  if (loading || (items.length === 0 && recent.length === 0)) {
    return null
  }

  return (
    <section className="query-home-empty" aria-label={t('query.home_title')}>
      <div className="query-home-empty__intro">
        <h2 className="query-home-empty__title">{t('query.home_title')}</h2>
        <p className="query-home-empty__lead">{t('query.home_lead')}</p>
      </div>

      {items.length > 0 && (
      <ul className="query-home-empty__grid">
        <li className="query-home-empty__head" aria-hidden="true">
          <span>{t('query.field_target')}</span>
          <span>{t('query.field_command')}</span>
        </li>
        {items.map(item => {
          const Icon = iconByCommand[item.command] ?? Activity
          const descKey = descKeyByCommand[item.command]
          const titleKey = commandLabelKeys[item.command]
          return (
            <li key={item.id}>
              <button
                type="button"
                className="query-home-card"
                onClick={() => onQuickStart(item.command, item.target, item.node_id ?? null)}
              >
                <span className="query-home-card__icon" aria-hidden>
                  <Icon className="w-4 h-4" />
                </span>
                <span className="query-home-card__body">
                  <span className="query-home-card__title">{titleKey ? t(titleKey) : item.command}</span>
                  {descKey && <span className="query-home-card__desc">{t(descKey)}</span>}
                </span>
                <span className="query-home-card__target-wrap">
                  <span className="query-home-card__target">{item.target}</span>
                  {item.name && (
                    <span className="query-home-card__target-label">{item.name}</span>
                  )}
                </span>
                <CornerDownLeft className="query-home-card__run" aria-hidden />
              </button>
            </li>
          )
        })}
      </ul>
      )}

      {recent.length > 0 && (
        <>
          <h3 className="query-home-empty__subtitle">{t('query.home_recent')}</h3>
          <ul className="query-home-empty__grid query-home-empty__grid--dense">
            {recent.map(entry => {
              const Icon = iconByCommand[entry.command] ?? Activity
              const titleKey = commandLabelKeys[entry.command]
              return (
                <li key={entry.key}>
                  <button
                    type="button"
                    className="query-home-card query-home-card--compact"
                    onClick={() => onQuickStart(entry.command, entry.target, entry.nodeId || null)}
                  >
                    <span className="query-home-card__icon" aria-hidden>
                      <Icon className="w-4 h-4" />
                    </span>
                    <span className="query-home-card__body">
                      <span className="query-home-card__target">{entry.target}</span>
                      <span className="query-home-card__desc">
                        {[titleKey ? t(titleKey) : entry.command, entry.nodeName].filter(Boolean).join(' · ')}
                      </span>
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
        </>
      )}
    </section>
  )
}
