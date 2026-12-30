import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react'
import { CornerDownLeft, Info, Loader2, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api, ApiError } from '@/lib/api-client'
import { translateQueryError } from '@/lib/query-errors'
import { addressFamilyError, restrictedFamily } from '@/lib/address-family'
import { AddressFamilyBadge } from '@/components/query/address-family-badge'
import { useI18n } from '@/contexts/i18n-context'
import { useSettings } from '@/contexts/settings-context'
import type { Node, QuerySubmitMeta } from '@/types/domain'
import { isCommandSlug, slugifyNodeName, type SharedQuery } from '@/lib/query-share'
import { QueryTargetSuggestions } from '@/components/query/query-target-suggestions'
import { listQueryHistory, deleteQueryHistory, historyKey, type QueryHistoryRecord } from '@/lib/query-history-db'
import { rankQueryHistory, type RankedQueryHistoryRecord } from '@/lib/query-history-search'
import { blurActiveFieldPreservingScroll } from '@/lib/mobile-viewport'
import { QueryErrorAlert } from '@/components/results/query-error-alert'
import { TurnstileSession, watchTurnstileBox, whenTurnstileReady } from '@/lib/turnstile'
const commands = [
  { value: 'ping', labelKey: 'cmd.ping' },
  { value: 'traceroute', labelKey: 'cmd.traceroute' },
  { value: 'bgp_route', labelKey: 'cmd.bgp_route' },
]

export interface QueryFormHandle {
  runQuery: (command: string, target: string, nodeIdOverride?: string) => Promise<void>
  refreshHistory: () => Promise<void>
}

interface Props {
  onQuerySubmit: (meta: QuerySubmitMeta) => void
  onNodesChange?: (nodes: Node[], selectedNodeId: string) => void
  showNodeSelect?: boolean
  showFormHint?: boolean
  /** Query decoded from a shared link — run once as soon as the node list is available. */
  initialQuery?: SharedQuery | null
}

const SPACE_ACTIVATED_SELECTOR =
  'button, a[href], summary, [role="button"], [role="radio"], [role="checkbox"], [role="switch"], [role="tab"], [role="combobox"], [role="option"], [role="menuitem"]'

function isTypingBlocked(el: Element | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable) return true
  const tag = el.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  return el.closest('[data-radix-popper-content-wrapper]') !== null
}

function nodeSupportsCommand(node: Node | undefined, cmd: string): boolean {
  if (!node || !node.enabled_cmds?.length) return true
  return node.enabled_cmds.includes(cmd)
}

/**
 * The command a programmatic run should send to a node: the asked one when the node allows it,
 * otherwise the closest the node does allow — the backend refuses a disabled command outright.
 */
function resolveCommandForNode(node: Node | undefined, cmd: string): string {
  if (nodeSupportsCommand(node, cmd)) return cmd
  const fallbacks = ['traceroute', 'ping', 'bgp_route']
  return fallbacks.find(c => nodeSupportsCommand(node, c)) ?? cmd
}

function pickDefaultNodeId(nodes: Node[]): string {
  if (!nodes.length) return ''
  const marked = nodes.find(n => n.is_default === true)
  if (marked) return String(marked.id)
  return String(nodes[0].id)
}

/** Resolves the node token from a shared link — its slug, or its id as a fallback. */
function resolveLinkedNodeId(nodes: Node[], token: string | null): string {
  if (!token) return pickDefaultNodeId(nodes)
  if (nodes.some(n => String(n.id) === token)) return token

  // An empty slug (a name with no ASCII form) says nothing about which node was meant.
  const slug = slugifyNodeName(token)
  const match = nodes.find(n => slug !== '' && slugifyNodeName(n.name) === slug)
  return match ? String(match.id) : pickDefaultNodeId(nodes)
}

/**
 * Slug used in the shareable link. Null for the default node (keeps the link short) and
 * for anything whose name would be ambiguous — those fall back to the numeric id.
 */
function shareSlugForNode(nodes: Node[], node: Node): string | null {
  const nodeId = String(node.id)
  if (nodeId === pickDefaultNodeId(nodes)) return null

  const slug = slugifyNodeName(node.name)
  if (!slug || isCommandSlug(slug)) return nodeId
  // A numeric name that equals another node's id would be read back as that id.
  if (slug !== nodeId && nodes.some(n => String(n.id) === slug)) return nodeId
  const sameSlug = nodes.filter(n => slugifyNodeName(n.name) === slug)
  return sameSlug.length === 1 ? slug : nodeId
}

export const QueryForm = forwardRef<QueryFormHandle, Props>(function QueryForm(
  { onQuerySubmit, onNodesChange, showNodeSelect = false, showFormHint = true, initialQuery = null },
  ref,
) {
  const { t } = useI18n()
  const { settings, loading: settingsLoading } = useSettings()
  const [nodes, setNodes] = useState<Node[]>([])
  const [nodesLoaded, setNodesLoaded] = useState(false)
  const [nodesFailed, setNodesFailed] = useState(false)
  const [nodeId, setNodeId] = useState('')
  const [command, setCommand] = useState('bgp_route')
  const [target, setTarget] = useState('')
  const selectedNodeId = useMemo(() => {
    if (nodeId && nodes.some(n => String(n.id) === nodeId)) return nodeId
    return pickDefaultNodeId(nodes)
  }, [nodeId, nodes])
  const selectedNode = nodes.find(n => String(n.id) === selectedNodeId)
  useEffect(() => {
    onNodesChange?.(nodes, selectedNodeId)
  }, [onNodesChange, nodes, selectedNodeId])
  const availableCmds = useMemo(() => commands.filter(c => {
    if (!selectedNodeId) return true
    return nodeSupportsCommand(nodes.find(n => String(n.id) === selectedNodeId), c.value)
  }), [selectedNodeId, nodes])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [history, setHistory] = useState<QueryHistoryRecord[]>([])
  const [suggestionsOpen, setSuggestionsOpen] = useState(false)
  const [activeSuggestion, setActiveSuggestion] = useState(-1)
  const [suggestionKeyboardNav, setSuggestionKeyboardNav] = useState(false)
  // The query whose result is on screen. Offering it again as a suggestion only covers the
  // result, so it is left out of the history list while that result is shown.
  const [shownQueryKey, setShownQueryKey] = useState<string | null>(null)
  const nodeSelectRef = useRef<HTMLButtonElement>(null)
  const commandSelectRef = useRef<HTMLButtonElement>(null)
  const targetInputRef = useRef<HTMLInputElement>(null)
  const targetAnchorRef = useRef<HTMLDivElement>(null)
  const showNodeRef = useRef(false)
  const initialQueryRanRef = useRef(false)

  const pingCount = parseInt(settings.ping_count as string) || 5
  const maxHops = parseInt(settings.max_hops as string) || 30
  const turnstileSiteKey = (settings.turnstile_site_key || '').trim()
  const turnstileBoxRef = useRef<HTMLDivElement>(null)
  const turnstileSessionRef = useRef<TurnstileSession | null>(null)
  const [turnstileAttempt, setTurnstileAttempt] = useState(0)

  useEffect(() => {
    const box = turnstileBoxRef.current
    if (!box) return
    const stopWatch = watchTurnstileBox(box)
    const session = new TurnstileSession()
    turnstileSessionRef.current = session
    let cancelled = false
    whenTurnstileReady()
      .then(api => {
        if (cancelled) return
        session.mount(api, box, turnstileSiteKey)
      })
      .catch(() => {
        session.deliver(null)
      })
    return () => {
      cancelled = true
      stopWatch()
      session.remove(window.turnstile)
      turnstileSessionRef.current = null
    }
  }, [turnstileSiteKey, turnstileAttempt])

  useEffect(() => {
    api.get<Node[]>('/nodes').then(loaded => {
      setNodes(loaded)
      setNodeId(pickDefaultNodeId(loaded))
      setNodesLoaded(true)
    }).catch(() => setNodesFailed(true))
  }, [])

  useEffect(() => {
    listQueryHistory()
      .then(setHistory)
      .catch(() => {})
  }, [])

  const activeQueryKey = showFormHint ? null : shownQueryKey
  const rankVisible = useCallback(
    (entries: QueryHistoryRecord[], query: string) =>
      rankQueryHistory(
        entries.filter(e => {
          if (e.key === activeQueryKey) return false
          const node = nodes.find(n => n.id === e.nodeId) ?? selectedNode
          return !addressFamilyError(node, e.target)
        }),
        query,
        command,
      ),
    [activeQueryKey, command, nodes, selectedNode],
  )

  const showingThisTarget =
    activeQueryKey !== null &&
    historyKey({ command, nodeId: parseInt(selectedNodeId), target }) === activeQueryKey

  const suggestions = useMemo(
    () => rankVisible(history, target),
    [rankVisible, history, target],
  )

  // Only a highlight the user can see counts: the list may have closed since it was set.
  const highlighted = suggestionsOpen && suggestionKeyboardNav ? suggestions[activeSuggestion] : undefined

  useEffect(() => {
    setActiveSuggestion(-1)
    setSuggestionKeyboardNav(false)
  }, [target, command])

  useEffect(() => {
    if (!suggestionsOpen) return
    function onPointerDown(e: MouseEvent) {
      const target = e.target
      if (target instanceof Element && target.closest('[data-query-target-root], #query-target-suggestions')) return
      setSuggestionsOpen(false)
    }
    document.addEventListener('mousedown', onPointerDown)
    return () => document.removeEventListener('mousedown', onPointerDown)
  }, [suggestionsOpen])

  const refreshHistory = useCallback(async () => {
    try {
      const entries = await listQueryHistory()
      setHistory(entries)
      return entries
    } catch {
      return []
    }
  }, [])

  async function applySuggestion(entry: RankedQueryHistoryRecord) {
    if (loading) return
    // The entry's node may have been removed or disabled since it was recorded.
    const entryNode = showNodeRef.current ? nodes.find(n => n.id === entry.nodeId) : undefined
    const nextNodeId = entryNode ? String(entryNode.id) : selectedNodeId
    const nextCommand = resolveCommandForNode(nodes.find(n => String(n.id) === nextNodeId), entry.command)
    setTarget(entry.target)
    setCommand(nextCommand)
    if (entryNode) {
      setNodeId(nextNodeId)
    }
    setSuggestionsOpen(false)
    blurActiveFieldPreservingScroll()
    await submitQuery(nextCommand, entry.target, nextNodeId)
  }

  function handleTargetChange(value: string) {
    setTarget(value)
    setSuggestionKeyboardNav(false)
    setActiveSuggestion(-1)
    if (document.activeElement === targetInputRef.current) {
      setSuggestionsOpen(rankVisible(history, value).length > 0)
    }
  }

  async function handleTargetFocus(e: React.FocusEvent<HTMLInputElement>) {
    const input = e.currentTarget
    if (showingThisTarget) {
      // Typing then replaces the shown query's target instead of appending to it. Deferred:
      // a tap's own mouseup would otherwise collapse the selection on iOS.
      const shownValue = input.value
      requestAnimationFrame(() => {
        // The value may already have been replaced or cleared by the time this runs.
        if (input.value === shownValue) input.setSelectionRange(0, input.value.length)
      })
    }
    const entries = await refreshHistory()
    // The field may have been left (a submit, a click elsewhere) while the history was read;
    // opening the list then would cover the result.
    if (showingThisTarget || document.activeElement !== input) return
    // Read the live value: clearing the field focuses it before the new state is rendered.
    setSuggestionsOpen(rankVisible(entries, input.value).length > 0)
  }

  function clearTarget() {
    setTarget('')
    setError('')
    setSuggestionKeyboardNav(false)
    setActiveSuggestion(-1)
    targetInputRef.current?.focus({ preventScroll: true })
    setSuggestionsOpen(rankVisible(history, '').length > 0)
  }

  function handleTargetKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'ArrowDown' && suggestionsOpen && suggestions.length > 0) {
      e.preventDefault()
      setSuggestionKeyboardNav(true)
      setActiveSuggestion(index => {
        if (index < suggestions.length - 1) return index + 1
        return 0
      })
      return
    }
    if (e.key === 'ArrowUp' && suggestionsOpen && suggestions.length > 0) {
      e.preventDefault()
      setSuggestionKeyboardNav(true)
      setActiveSuggestion(index => {
        if (index <= 0) return suggestions.length - 1
        return index - 1
      })
      return
    }
    if (e.key === 'Enter') {
      if (highlighted) {
        e.preventDefault()
        void applySuggestion(highlighted)
      }
      return
    }
    if (e.key === 'Escape' && suggestionsOpen) {
      e.preventDefault()
      setSuggestionsOpen(false)
      setSuggestionKeyboardNav(false)
      setActiveSuggestion(-1)
    }
  }

  async function handleDeleteHistory(key: string) {
    try {
      await deleteQueryHistory(key)
      const entries = await refreshHistory()
      const nextSuggestions = rankVisible(entries, target)
      setSuggestionsOpen(nextSuggestions.length > 0)
      setSuggestionKeyboardNav(false)
      setActiveSuggestion(-1)
    } catch {
      /* ignore */
    }
  }

  useEffect(() => {
    if (!availableCmds.some(c => c.value === command)) {
      setCommand(availableCmds[0]?.value ?? '')
    }
  }, [selectedNodeId, command, availableCmds])

  // Both close over refs only, so they are stable and can be listed as effect deps
  // without re-subscribing the key handler on every render.
  const queryTabFields = useCallback((): HTMLElement[] => {
    return [nodeSelectRef.current, commandSelectRef.current, targetInputRef.current]
      .filter(field => field !== null)
  }, [])

  const focusQueryTabField = useCallback((backwards: boolean) => {
    const fields = queryTabFields()
    // -1 when focus is outside the fields: forwards then starts at the first, backwards at the last.
    const idx = fields.indexOf(document.activeElement as HTMLElement)
    const last = fields.length - 1
    const next = backwards ? (idx <= 0 ? last : idx - 1) : (idx === last ? 0 : idx + 1)
    fields[next].focus()
  }, [queryTabFields])

  function handleFormKeyDown(e: React.KeyboardEvent<HTMLFormElement>) {
    if (e.key !== 'Tab' || e.defaultPrevented) return
    if (!queryTabFields().includes(document.activeElement as HTMLElement)) return

    e.preventDefault()
    focusQueryTabField(e.shiftKey)
  }

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return

      const active = document.activeElement
      if (active?.closest('[role="dialog"]')) return

      if (e.key === 'Escape') {
        if (suggestionsOpen) {
          setSuggestionsOpen(false)
          setSuggestionKeyboardNav(false)
          setActiveSuggestion(-1)
          e.preventDefault()
          return
        }
        setTarget('')
        setError('')
        targetInputRef.current?.focus()
        setSuggestionKeyboardNav(false)
        setActiveSuggestion(-1)
        setSuggestionsOpen(rankVisible(history, '').length > 0)
        e.preventDefault()
        return
      }

      if (e.key === 'Tab' && active === document.body) {
        e.preventDefault()
        focusQueryTabField(e.shiftKey)
        return
      }

      if (isTypingBlocked(active) && active !== targetInputRef.current) return

      if (e.key.length === 1 && !loading) {
        if (active !== targetInputRef.current) {
          // Space activates the focused control.
          if (e.key === ' ' && active?.closest(SPACE_ACTIVATED_SELECTOR)) return
          e.preventDefault()
          targetInputRef.current?.focus()
          setTarget(prev => {
            const next = showingThisTarget ? e.key : prev + e.key
            setSuggestionKeyboardNav(false)
            setActiveSuggestion(-1)
            setSuggestionsOpen(rankVisible(history, next).length > 0)
            return next
          })
        }
      }
    }

    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [loading, suggestionsOpen, history, rankVisible, focusQueryTabField, showingThisTarget])

  const submitQuery = useCallback(async (cmd: string, tgt: string, nodeIdOverride?: string) => {
    const trimmed = tgt.trim()
    const node = nodes.find(n => String(n.id) === (nodeIdOverride ?? selectedNodeId))
    if (!node || !cmd || !trimmed || loading) return
    const familyError = addressFamilyError(node, trimmed)
    if (familyError) {
      setSuggestionsOpen(false)
      setError(t(familyError))
      return
    }
    setLoading(true)
    setError('')
    setSuggestionsOpen(false)
    let turnstileToken = ''
    if (turnstileSiteKey) {
      const session = turnstileSessionRef.current
      try {
        turnstileToken = await session!.getToken(window.turnstile)
      } catch {
        session?.reset(window.turnstile)
        // The script never arrived, so no widget can answer: load it again for the next try.
        if (!window.turnstile) setTurnstileAttempt(attempt => attempt + 1)
        setError(t('error.turnstile'))
        setLoading(false)
        return
      }
    }
    try {
      const options: Record<string, number> = {}
      if (cmd === 'ping') options.ping_count = pingCount
      if (cmd === 'traceroute') options.max_hops = maxHops

      const res = await api.post<{ query_id: string }>('/query', {
        node_id: node.id,
        command: cmd,
        target: trimmed,
        options,
        ...(turnstileToken ? { 'cf-turnstile-response': turnstileToken } : {}),
      })
      setShownQueryKey(historyKey({ command: cmd, nodeId: node.id, target: trimmed }))
      onQuerySubmit({
        queryId: res.query_id,
        command: cmd,
        bgpActive: node.bgp_active ?? false,
        target: trimmed,
        nodeId: node.id,
        nodeName: node.name,
        nodeSlug: shareSlugForNode(nodes, node),
      })
    } catch (err: unknown) {
      const code = err instanceof ApiError ? err.code : undefined
      const raw = err instanceof Error ? err.message : ''
      setError(translateQueryError(t, code, raw || undefined))
    } finally {
      setLoading(false)
      turnstileSessionRef.current?.reset(window.turnstile)
    }
  }, [selectedNodeId, loading, pingCount, maxHops, nodes, onQuerySubmit, t, turnstileSiteKey])

  // A shared link must not run before /settings says whether Turnstile is on — a first-time
  // visitor has no cached site key, and a query sent without a token is refused.
  useEffect(() => {
    if (!initialQuery || initialQueryRanRef.current || !nodesLoaded || settingsLoading) return
    initialQueryRanRef.current = true

    const linkedNodeId = resolveLinkedNodeId(nodes, initialQuery.node)
    if (!linkedNodeId) return

    setCommand(initialQuery.command)
    setTarget(initialQuery.target)
    setNodeId(linkedNodeId)
    void submitQuery(initialQuery.command, initialQuery.target, linkedNodeId)
  }, [initialQuery, nodesLoaded, settingsLoading, nodes, submitQuery])

  useImperativeHandle(ref, () => ({
    runQuery: async (requested: string, tgt: string, nodeIdOverride?: string) => {
      // submitQuery would refuse it, leaving the form naming a query that never ran.
      if (loading) return
      // A quick query can outlive its node; run it on the selected one instead.
      const override = nodeIdOverride && nodes.some(n => String(n.id) === nodeIdOverride)
        ? nodeIdOverride
        : undefined
      const runNodeId = override ?? selectedNodeId
      const runNode = nodes.find(n => String(n.id) === runNodeId)
      const familyError = addressFamilyError(runNode, tgt)
      if (familyError) {
        setError(t(familyError))
        return
      }
      const cmd = resolveCommandForNode(runNode, requested)
      setCommand(cmd)
      setTarget(tgt)
      if (override) {
        setNodeId(override)
      }
      blurActiveFieldPreservingScroll()
      await submitQuery(cmd, tgt, override)
    },
    refreshHistory: () => refreshHistory().then(() => undefined),
  }), [submitQuery, refreshHistory, selectedNodeId, nodes, t, loading])

  // Radix Select echoes onValueChange('') while its item list is still empty; letting that
  // through would wipe a node picked from a shared link right after we set it.
  function handleNodeChange(value: string) {
    if (!value) return
    setNodeId(value)
  }

  function handleCommandChange(value: string) {
    setCommand(value)
    targetInputRef.current?.focus({ preventScroll: true })
  }

  // The commands are a radio group: arrows move between them, the way a native one behaves.
  function handleCommandKeyDown(e: React.KeyboardEvent<HTMLButtonElement>) {
    const step = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0
    if (!step) return
    e.preventDefault()
    const idx = availableCmds.findIndex(c => c.value === command)
    const next = availableCmds[(idx + step + availableCmds.length) % availableCmds.length]
    setCommand(next.value)
    window.setTimeout(() => commandSelectRef.current?.focus(), 0)
  }

  function blurFocusedField() {
    blurActiveFieldPreservingScroll()
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    blurFocusedField()
    await submitQuery(command, target)
  }

  const family = restrictedFamily(selectedNode)
  const targetPlaceholder = family === 'ipv6'
    ? '2001:4860::8888'
    : command === 'bgp_route'
      ? '8.8.8.8 or 1.1.1.0/24'
      : t('query.target_placeholder')

  // Shown from the start, so the form does not move when the node list arrives.
  const showNode = showNodeSelect && (!nodesLoaded || nodes.length > 0)
  showNodeRef.current = showNode && nodesLoaded

  const querySelectFocusClass =
    'shadow-none focus:shadow-none focus:ring-0 focus-visible:ring-0 focus-visible:ring-offset-0 focus:outline-none focus-visible:outline-none'
  const submitDisabled = !selectedNodeId || !command || !target.trim() || loading

  const commandSegments = (
    <div className="query-line__commands" role="radiogroup" aria-labelledby="query-field-command">
      {availableCmds.map(c => {
        const checked = c.value === command
        return (
          <button
            key={c.value}
            ref={checked ? commandSelectRef : undefined}
            type="button"
            role="radio"
            aria-checked={checked}
            tabIndex={checked ? 0 : -1}
            className="query-line__command"
            onClick={() => handleCommandChange(c.value)}
            onKeyDown={handleCommandKeyDown}
          >
            {t(c.labelKey)}
          </button>
        )
      })}
    </div>
  )

  const targetField = (
    <div ref={targetAnchorRef} className="relative min-w-0 flex-1" data-query-target-root>
      <Input
        ref={targetInputRef}
        value={target}
        onChange={e => handleTargetChange(e.target.value)}
        onFocus={handleTargetFocus}
        onKeyDown={handleTargetKeyDown}
        placeholder={targetPlaceholder}
        role="combobox"
        aria-expanded={suggestionsOpen && suggestions.length > 0}
        aria-controls="query-target-suggestions"
        aria-activedescendant={
          highlighted
            ? `query-target-suggestions-item-${activeSuggestion}`
            : undefined
        }
        aria-autocomplete="list"
        autoComplete="off"
        inputMode="url"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        enterKeyHint="go"
        id="query-field-target"
        className="query-line__input h-auto w-full rounded-none border-0 bg-transparent px-0 py-1 font-mono text-[1.125rem] sm:text-[1.25rem] font-semibold leading-tight shadow-none! focus-visible:border-0 focus-visible:ring-0 focus-visible:ring-offset-0"
      />
    </div>
  )

  const clearButton = target && !loading ? (
    <button
      type="button"
      className="query-line__clear"
      aria-label={t('query.clear_target')}
      title={t('query.clear_target')}
      onMouseDown={e => e.preventDefault()}
      onClick={clearTarget}
    >
      <X className="h-4 w-4" aria-hidden />
    </button>
  ) : null

  const historySuggestions = (
    <QueryTargetSuggestions
      anchorRef={targetAnchorRef}
      open={suggestionsOpen && suggestions.length > 0}
      query={target}
      suggestions={suggestions}
      activeIndex={activeSuggestion}
      keyboardNavActive={suggestionKeyboardNav}
      onSelect={entry => { void applySuggestion(entry) }}
      onDelete={key => { void handleDeleteHistory(key) }}
    />
  )

  const submitButton = (
    <Button
      type="submit"
      disabled={submitDisabled}
      aria-label={t('query.submit')}
      className="query-form-submit query-line__submit h-9 w-9 p-0 sm:w-auto sm:px-6 shrink-0 flex items-center justify-center font-semibold bg-brand text-brand-foreground hover:bg-brand/90 disabled:opacity-100"
    >
      {loading ? (
        <Loader2 className="w-4 h-4 animate-spin" />
      ) : (
        <>
          <CornerDownLeft className="w-4 h-4 sm:hidden" aria-hidden />
          <span className="hidden sm:inline">{t('query.submit')}</span>
        </>
      )}
    </Button>
  )

  return (
    <form onSubmit={handleSubmit} onKeyDown={handleFormKeyDown} className="query-form-controls">
      <div className="query-line">
        <div className="query-line__params">
          {showNode && (
            <div className="query-line__field query-line__field--node">
              <div className="query-line__node-head">
                <span className="query-line__label" id="query-field-node">{t('query.field_node')}</span>
                {family && (
                  <span className="address-family-badge">{t(`family.${family}_only`)}</span>
                )}
              </div>
              <Select value={selectedNodeId} onValueChange={handleNodeChange} disabled={!nodesLoaded}>
                <SelectTrigger
                  ref={nodeSelectRef}
                  aria-labelledby="query-field-node"
                  className={`query-line__node h-8 w-full sm:w-40 lg:w-56 min-w-0 gap-3 rounded-none border-0 bg-transparent px-0 py-0 text-sm font-semibold shadow-none! ${querySelectFocusClass} [&>span]:truncate`}
                >
                  <SelectValue placeholder={t('query.select_node')}>{selectedNode?.name}</SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {nodes.map(n => (
                    <SelectItem key={n.id} value={String(n.id)} textValue={n.name}>{n.name}<AddressFamilyBadge node={n} /></SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="query-line__field">
            <span className="query-line__label" id="query-field-command">{t('query.field_command')}</span>
            <div className="flex">
              {commandSegments}
              {/* Hold the width of the commands this node lacks, so the next field stays put. */}
              {commands.filter(c => !availableCmds.includes(c)).map(c => (
                <span key={c.value} className="query-line__command query-line__command--absent" aria-hidden="true">{t(c.labelKey)}</span>
              ))}
            </div>
          </div>
        </div>

        <div className="query-line__field query-line__field--target">
          <label className="query-line__label" htmlFor="query-field-target">{t('query.field_target')}</label>
          <div className="query-line__target">
            {targetField}
            {clearButton}
            {submitButton}
          </div>
        </div>
      </div>

      {turnstileSiteKey ? <div ref={turnstileBoxRef} className="query-form-turnstile" /> : null}

      {showFormHint && (
        <p className="query-form-hint">
          <Info className="query-form-hint__icon" aria-hidden="true" />
          <span>{t('query.form_hint')}</span>
        </p>
      )}

      {(error || nodesFailed) && (
        <div className="query-form-error">
          <QueryErrorAlert message={error || t('error.nodes_unavailable')} />
        </div>
      )}

      {historySuggestions}
    </form>
  )
})
