import { useEffect, useMemo, useRef, useState } from 'react'
import { CheckCircle2, ChevronRight, Loader2, OctagonX, SquareTerminal, XCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import type { AutoReviewStreamBlock } from '@/services/types'
import { readBackgroundCommandOutput } from '@/services/api'
import { AnimatedCollapse } from './AnimatedCollapse'
import { AutoReviewStatusRow } from './AutoReviewStatusRow'

export interface BackgroundCommandStep {
  id: string
  name: string
  args: Record<string, unknown>
  result?: string
  status: 'pending' | 'completed' | 'cancelled'
  isError?: boolean
  metadata?: Record<string, unknown>
}

interface BackgroundCommandBlockProps {
  bashId: string
  command: string
  steps: BackgroundCommandStep[]
  autoReviewsByToolId?: Map<string, AutoReviewStreamBlock>
}

function commandStatus(steps: BackgroundCommandStep[]) {
  const latest = [...steps].reverse().find((step) => step.metadata?.status || step.name === 'KillBash')
  if (latest?.name === 'KillBash') return 'stopped'
  if (latest?.isError) return 'failed'
  const status = latest?.metadata?.status
  if (status === 'completed') return 'completed'
  if (status === 'failed') return 'failed'
  if (steps.some((step) => step.name === 'Bash' || step.name === 'PowerShell') && steps.every((step) => step.status === 'completed')) {
    return 'completed'
  }
  if (steps.some((step) => step.status === 'pending')) return 'running'
  return 'running'
}

function terminalStatus(status?: string) {
  if (status === 'completed' || status === 'failed' || status === 'stopped') return status
  return 'running'
}

function joinedOutput(steps: BackgroundCommandStep[]) {
  return steps
    .filter((step) => step.name === 'BashOutput' && typeof step.result === 'string' && step.result.length > 0)
    .map((step) => step.result)
    .join('')
}

function isForegroundUICommand(steps: BackgroundCommandStep[]) {
  return steps.some((step) => step.metadata?.requires_follow_up !== true && (step.metadata?.ui_only === true || step.metadata?.foreground === true))
}

function formatCommand(command: string) {
  const trimmed = command.trim()
  return trimmed.length > 140 ? `${trimmed.slice(0, 140)}...` : trimmed
}

function StatusIcon({ status }: { status: string }) {
  if (status === 'completed') return <CheckCircle2 className="h-4 w-4 text-emerald-500" />
  if (status === 'failed') return <XCircle className="h-4 w-4 text-destructive/75" />
  if (status === 'stopped') return <OctagonX className="h-4 w-4 text-amber-500" />
  return <Loader2 className="h-4 w-4 animate-spin text-primary/65" />
}

export function BackgroundCommandBlock({ bashId, command, steps, autoReviewsByToolId }: BackgroundCommandBlockProps) {
  const { t } = useTranslation('markdown')
  const [isOpen, setIsOpen] = useState(false)
  const initialStatus = commandStatus(steps)
  const initialOutput = useMemo(() => joinedOutput(steps), [steps])
  const [liveStatus, setLiveStatus] = useState(initialStatus)
  const [liveOutput, setLiveOutput] = useState('')
  const [refreshCount, setRefreshCount] = useState(0)
  const [lost, setLost] = useState(false)
  const lastBashIdRef = useRef(bashId)

  useEffect(() => {
    if (lastBashIdRef.current !== bashId) {
      lastBashIdRef.current = bashId
      setLiveStatus(initialStatus)
      setLiveOutput('')
      setRefreshCount(0)
      setLost(false)
    } else {
      setLiveStatus((current) => terminalStatus(initialStatus) !== 'running' || initialStatus === 'stopped' || terminalStatus(current) === 'running' ? initialStatus : current)
    }
  }, [bashId, initialStatus])

  useEffect(() => {
    if (terminalStatus(liveStatus) !== 'running' || lost) return
    let cancelled = false
    let timer: number | undefined

    const refresh = async () => {
      let shouldContinue = true
      try {
        const update = await readBackgroundCommandOutput(bashId, 1000)
        if (cancelled) return
        if (!update.found) {
          setLost(true)
          setLiveStatus('stopped')
          shouldContinue = false
          return
        }
        setLiveOutput(update.output || '')
        if (update.status === 'completed' || update.status === 'failed') {
          setLiveStatus(update.status)
          shouldContinue = false
        } else if (update.exited) {
          setLiveStatus(update.error ? 'failed' : 'completed')
          shouldContinue = false
        } else {
          setLiveStatus('running')
        }
        setRefreshCount((count) => count + 1)
      } catch {
        if (!cancelled) setRefreshCount((count) => count + 1)
      } finally {
        if (!cancelled && shouldContinue) {
          timer = window.setTimeout(refresh, 3000)
        }
      }
    }

    timer = window.setTimeout(refresh, 1200)
    return () => {
      cancelled = true
      if (timer !== undefined) window.clearTimeout(timer)
    }
  }, [bashId, liveStatus, lost])

  const status = terminalStatus(liveStatus)
  const output = liveOutput.length >= initialOutput.length ? liveOutput : initialOutput
  const pollCount = steps.filter((step) => step.name === 'BashOutput').length + refreshCount
  const hasDetails = output || steps.length > 0
  const titleKey = isForegroundUICommand(steps) ? 'commandTitle' : 'backgroundCommandTitle'
  const autoReview = steps.map((step) => autoReviewsByToolId?.get(step.id)).find(Boolean)

  return (
    <div className="my-2 overflow-hidden rounded-lg border border-border/45 bg-muted/25">
      <button
        type="button"
        onClick={() => setIsOpen((open) => !open)}
        disabled={!hasDetails}
        aria-expanded={isOpen}
        className="flex w-full min-w-0 items-center gap-3 px-3 py-2 text-left disabled:cursor-default"
      >
        <span className="grid h-6 w-6 shrink-0 place-items-center rounded-md bg-background/80 text-muted-foreground">
          <SquareTerminal className="h-4 w-4" />
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex min-w-0 items-center gap-2">
            <span className="text-[13px] font-medium leading-5 text-foreground/85">
              {t(titleKey)}
            </span>
            <span className="shrink-0 text-[12px] leading-5 text-muted-foreground/65">
              {t(`backgroundCommandStatus.${status}`)}
            </span>
          </span>
          <span className="block truncate font-mono text-[12px] leading-5 text-muted-foreground/80">
            {formatCommand(command)}
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          {pollCount > 0 && (
            <span className="hidden text-[11px] leading-5 text-muted-foreground/55 sm:inline">
              {t('backgroundCommandPolls', { count: pollCount })}
            </span>
          )}
          <StatusIcon status={status} />
          {hasDetails && (
            <ChevronRight className={cn('h-4 w-4 text-muted-foreground/45 transition-transform', isOpen && 'rotate-90')} />
          )}
        </span>
      </button>
      <AutoReviewStatusRow review={autoReview} className="mt-0 px-3 pb-2" />

      <AnimatedCollapse open={isOpen}>
        <div className="border-t border-border/40 px-3 py-3">
          <div className="mb-2 flex min-w-0 items-center justify-between gap-3 text-[11px] leading-4 text-muted-foreground/60">
            <span className="truncate font-mono">{bashId}</span>
            <span>{t('backgroundCommandLog')}</span>
          </div>
          <pre dir="ltr" className="max-h-[360px] overflow-auto whitespace-pre-wrap break-words rounded-md border border-border/35 bg-background/80 p-3 font-mono text-[12px] leading-5 text-foreground/80">
            {output || t('backgroundCommandNoOutput')}
          </pre>
        </div>
      </AnimatedCollapse>
    </div>
  )
}
