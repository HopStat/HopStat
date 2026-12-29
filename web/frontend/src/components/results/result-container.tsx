import { useMemo, useEffect, useRef } from 'react'
import { useQueryStream } from '@/hooks/use-sse'
import { useI18n } from '@/contexts/i18n-context'
import { saveSuccessfulQuery } from '@/lib/query-history-db'
import { OutputTerminal } from './output-terminal'
import { ResultBGP } from './result-bgp'
import { ResultPing } from './result-ping'
import { QueryErrorAlert } from './query-error-alert'
import { ResultShareBar } from './result-share-bar'
import { NetworkMap } from './network-map'
import { buildBgpMapAsPath, extractASPathFromBGP, extractASPathFromLines, parsePingFromLines, mergePingResult, isPingOutputComplete, bestBGPRoute, shouldShowBgpAsPathMap } from '@/lib/result-parse'
import { translateQueryError, translateBgpRawMessage } from '@/lib/query-errors'
import { buildResultText } from '@/lib/result-export'
import type { BGPResult, NodeASPath, PingResult } from '@/types/domain'

interface Props {
  queryId: string | null
  command?: string
  historyContext?: {
    target: string
    nodeId: number
    nodeName: string
  }
  shareUrl?: string
  onHistorySaved?: () => void
  /** Re-runs the query on another node, from the network map. */
  onNodeSelect?: (nodeId: number) => void
}

/** The label the query form shows for a command, so the result names it the same way the
 *  user picked it rather than echoing the API's identifier. */
function commandLabel(t: (key: string) => string, command: string): string {
  const key = `cmd.${command}`
  const label = t(key)
  return label === key ? command : label
}

export function ResultContainer({ queryId, command, historyContext, shareUrl, onHistorySaved, onNodeSelect }: Props) {
  const { t } = useI18n()
  const { result, lines, error, outputComplete } = useQueryStream(queryId)
  const savedHistoryRef = useRef<string | null>(null)

  useEffect(() => {
    if (!queryId || !command || !historyContext) return
    if (result?.status !== 'done') return
    if (error || result.error_msg || result.error_code) return
    if (savedHistoryRef.current === queryId) return

    savedHistoryRef.current = queryId
    saveSuccessfulQuery({
      target: historyContext.target,
      command,
      nodeId: historyContext.nodeId,
      nodeName: historyContext.nodeName,
    })
      .then(() => onHistorySaved?.())
      .catch(() => {})
  }, [queryId, command, historyContext, result, error, onHistorySaved])

  const pingParsed = command === 'ping' ? (result?.parsed as PingResult | null | undefined) : null
  const rawLines = result?.raw?.split('\n').filter(line => line.length > 0) ?? []
  const displayLines = lines.length > 0 ? lines : rawLines

  const pingDisplay = useMemo(
    () => (command === 'ping' ? mergePingResult(parsePingFromLines(displayLines), pingParsed) : {}),
    [command, displayLines, pingParsed],
  )

  const bgpParsed = result?.parsed as BGPResult | null | undefined

  const asPathFromParsed = extractASPathFromBGP(bgpParsed)
  const asPathFromResult = result?.as_path ?? []
  const asPathFromLines = extractASPathFromLines(lines)
  const asPath = asPathFromResult.length > 0
    ? asPathFromResult
    : asPathFromParsed.length > 0
      ? asPathFromParsed
      : asPathFromLines

  const targetAS = bgpParsed?.target_as ?? null
  const enrichedBase = result?.as_path_enriched ?? []
  const hasRouteAsPath = asPath.length > 0
  const enrichedForDisplay = hasRouteAsPath || !targetAS?.asn || enrichedBase.some(entry => entry.asn === targetAS.asn)
    ? enrichedBase
    : [...enrichedBase, targetAS]
  const mapAsPath = buildBgpMapAsPath(asPath, targetAS?.asn)

  if (!queryId) return null

  const hasBgpRoutes = Boolean(bgpParsed?.routes?.length)

  // Output or routes that arrived before the stream was lost stay up, with the error below.
  if (error && displayLines.length === 0 && !hasBgpRoutes) {
    return (
      <QueryErrorAlert
        message={translateQueryError(t, undefined, error)}
        className="mb-2"
      />
    )
  }

  const isRunning = !error && (!result || result.status === 'pending' || result.status === 'running')
  const isError = result?.status === 'error'

  const hasNodePaths = command === 'bgp_route' &&
    Boolean(result?.as_path_nodes?.some(entry => !entry.no_route && entry.as_path?.length))
  const showNetworkMap = hasNodePaths || shouldShowBgpAsPathMap(command, mapAsPath, {
    hasBgpRoutes,
    hasServerAsPath: asPathFromResult.length > 0,
  })

  const selectedRoute = bestBGPRoute(bgpParsed?.routes)

  const showBgpRoutes = Boolean(command === 'bgp_route' && hasBgpRoutes)
  const showBgpRawMessage = Boolean(
    command === 'bgp_route' &&
    !showBgpRoutes &&
    (result?.raw?.trim() || displayLines.length > 0)
  )
  const bgpRawMessage = translateBgpRawMessage(
    t,
    result?.raw?.trim() || displayLines.join('\n').trim(),
  )
  const showPingStats = command === 'ping'
  const pingOutputComplete = command === 'ping' && isPingOutputComplete(displayLines)
  const pingRunning = isRunning && !pingOutputComplete
  const tracerouteOutputComplete = command === 'traceroute' && outputComplete
  const commandOutputComplete = pingOutputComplete || tracerouteOutputComplete
  const terminalRunning = isRunning && !commandOutputComplete
  const errorMessage = isError && result
    ? translateQueryError(t, result.error_code, result.error_msg)
    : error
      ? translateQueryError(t, undefined, error)
      : null

  // Without a per-node map — a node answering from its own router, or a target only GeoIP
  // could place — fall back to the single path the result already carries.
  const mapPrefix = result?.as_path_prefix?.trim() || selectedRoute?.prefix?.trim() || ''
  const mapEntries: NodeASPath[] | undefined = hasNodePaths
    ? result?.as_path_nodes
    : historyContext && mapAsPath.length > 0
      ? [{
          node_id: historyContext.nodeId,
          node_name: historyContext.nodeName,
          prefix: mapPrefix,
          as_path: mapAsPath,
          best: true,
          via_default_route: selectedRoute?.via_default_route,
        }]
      : undefined

  const copyResultText = () => buildResultText({
    command: command ?? '',
    target: historyContext?.target ?? '',
    nodeName: historyContext?.nodeName,
    shareUrl,
    lines: displayLines,
    bgp: command === 'bgp_route' ? bgpParsed : null,
    nodePaths: command === 'bgp_route' ? result?.as_path_nodes : null,
  })

  const shareContext = command && historyContext && shareUrl ? { command, shareUrl, ...historyContext } : null

  return (
    <div className="space-y-3 pb-1">
      {shareContext && (
        <ResultShareBar
          command={commandLabel(t, shareContext.command)}
          target={shareContext.target}
          nodeName={shareContext.nodeName}
          shareUrl={shareContext.shareUrl}
        />
      )}

      {showNetworkMap && (
        <NetworkMap
          entries={mapEntries}
          enriched={enrichedForDisplay}
          queriedNodeId={historyContext?.nodeId}
          onNodeSelect={onNodeSelect}
        />
      )}

      {showPingStats && (
        <ResultPing result={pingDisplay} running={pingRunning} />
      )}

      {showBgpRoutes && bgpParsed && (
        <ResultBGP result={bgpParsed} enriched={enrichedForDisplay} copyText={copyResultText} />
      )}

      {showBgpRawMessage && bgpRawMessage && (
        <div className="result-surface px-4 py-3 text-sm text-muted-foreground font-data animate-fade-up">
          {bgpRawMessage}
        </div>
      )}

      {((displayLines.length > 0) || (terminalRunning && !showBgpRawMessage)) && command !== 'bgp_route' && (
        <OutputTerminal
          lines={displayLines}
          isRunning={terminalRunning}
          failed={isError || Boolean(error)}
          animateHops={command === 'traceroute'}
          copyText={copyResultText}
        />
      )}

      {errorMessage && (
        <QueryErrorAlert message={errorMessage} className="mt-1 mb-2" />
      )}
    </div>
  )
}
