import { memo, useEffect, useMemo, useState } from 'react'
import type { StreamBlock, ToolCallStreamBlock, TextStreamBlock, ApprovalStreamBlock, AutoReviewStreamBlock, ContextCompactionStreamBlock, PlanApprovalStreamBlock, AskUserStreamBlock, LLMRetryStreamBlock, GuidanceAppliedStreamBlock, Question } from '@/services/types'
import { ErrorBoundary } from '../ErrorBoundary'
import { MarkdownRenderer } from './MarkdownRenderer'
import { StreamingContext } from './StreamingContext'
import { StreamingMarkdown } from './StreamingMarkdown'

// Memoized so already-rendered (settled) text blocks don't re-parse markdown on
// every streaming frame — only blocks whose content actually changes re-render.
const MemoMarkdown = memo(MarkdownRenderer)
import { ToolGroupBlock, ProcessedGroupBlock, ApprovalBlock, PlanApprovalBlock, PlanApprovalDetails, AskUserBlock, AskUserDetails, BackgroundCommandBlock } from './blocks'
import { useTranslation } from 'react-i18next'
import { ToolDetailsModal } from './blocks/ToolDetailsModal'
import { getToolDisplayLabel } from './blocks/toolDisplay'
import { AlertTriangle, CheckCircle2, Loader2 } from 'lucide-react'
import { cn } from '@/utils/cn'

interface ChatRendererEngineProps {
  blocks: StreamBlock[]
  isStreaming?: boolean
  processingDurationMs?: number
  permissionProfile?: string
  renderText?: (content: string) => React.ReactNode
  onResolveApproval?: (toolUseId: string, decision: 'allow' | 'allow_session' | 'deny') => void
  onApprovePlan?: (id: string) => void
  onRejectPlan?: (id: string) => void
  onResolveAskUser?: (id: string, answers: Record<string, string>) => void
  onOpenFile?: (path: string) => void
  onOpenSubAgent?: (agentId: string, info?: { agentType?: string; description?: string; status?: string }) => void
  subAgentStatuses?: Record<string, string | undefined>
  processedOpen?: boolean
  onProcessedOpenChange?: (open: boolean) => void
  disableProcessedGrouping?: boolean
  className?: string
}

interface TextRendererProps {
  content: string
  renderContent?: (content: string) => React.ReactNode
  live?: boolean
}

function TextRenderer({ content, renderContent, live }: TextRendererProps) {
  const { t } = useTranslation('markdown')
  if (!content) return null

  // The actively-streaming block renders live markdown incrementally: finished
  // sub-blocks are parsed once (memoized), only the trailing in-progress block
  // re-parses each frame — live formatting without re-parsing the whole message.
  if (live) {
    return <StreamingMarkdown content={content} />
  }

  return (
    <ErrorBoundary
      fallback={
        <div className="text-sm text-muted-foreground italic">
          {t('renderError')}
        </div>
      }
    >
      {renderContent ? renderContent(content) : <MemoMarkdown content={content} />}
    </ErrorBoundary>
  )
}

interface AskUserDetailData {
  questions: Question[]
  answers: Record<string, string>
}

interface PlanApprovalDetailData {
  status?: string
  planFilePath?: string
  planContent?: string
}

function parsePlanApprovalResult(result?: string): PlanApprovalDetailData | null {
  if (!result) return null
  try {
    const parsed = JSON.parse(result) as {
      status?: string
      plan_file_path?: string
      plan_content?: string
    }
    if (parsed.status || parsed.plan_file_path || parsed.plan_content) {
      return {
        status: parsed.status,
        planFilePath: parsed.plan_file_path,
        planContent: parsed.plan_content,
      }
    }
  } catch {
    return null
  }
  return null
}

function retryErrorDisplay(error?: string): { status?: string; body: string } {
  if (!error) return { body: '' }
  const trimmed = error.trim()
  const statusMatch = trimmed.match(/^HTTP\s+(\d{3})\b/)
  const status = statusMatch ? `HTTP ${statusMatch[1]}` : undefined

  const bodyMarker = ': body: '
  const bodyIndex = trimmed.indexOf(bodyMarker)
  if (bodyIndex >= 0) {
    let body = trimmed.slice(bodyIndex + bodyMarker.length).trim()
    const causeIndex = body.indexOf(': cause:')
    if (causeIndex >= 0) {
      body = body.slice(0, causeIndex).trim()
    }
    return { status, body }
  }

  let body = trimmed
  const urlIndex = body.indexOf(': url:')
  if (urlIndex >= 0) {
    body = body.slice(0, urlIndex).trim()
  }
  if (status) {
    body = body.replace(/^HTTP\s+\d{3}:\s*/, '').trim()
  }
  return { status, body }
}

function retryDelaySeconds(delayMs?: number): number {
  if (typeof delayMs !== 'number' || !Number.isFinite(delayMs) || delayMs <= 0) return 0
  return Math.max(1, Math.ceil(delayMs / 1000))
}

function RetryCountdown({ delayMs, resetKey }: { delayMs?: number; resetKey?: string | number }) {
  const initialSeconds = retryDelaySeconds(delayMs)
  const [remainingSeconds, setRemainingSeconds] = useState(initialSeconds)

  useEffect(() => {
    if (!initialSeconds) {
      setRemainingSeconds(0)
      return
    }

    const startedAt = Date.now()
    const tick = () => {
      const elapsedMs = Date.now() - startedAt
      const next = Math.max(0, Math.ceil(((delayMs || 0) - elapsedMs) / 1000))
      setRemainingSeconds(next)
    }

    setRemainingSeconds(initialSeconds)
    const timer = window.setInterval(tick, 250)
    return () => window.clearInterval(timer)
  }, [delayMs, initialSeconds, resetKey])

  if (!initialSeconds) return null

  return (
    <span className="text-xs font-medium text-amber-700/70 dark:text-amber-300/75">
      {remainingSeconds > 0 ? `Retrying again in ${remainingSeconds}s` : 'Retrying now'}
    </span>
  )
}

function parseAskUserResult(result?: string): AskUserDetailData | null {
  if (!result) return null
  try {
    const parsed = JSON.parse(result) as {
      questions?: Question[]
      answers?: Record<string, string>
    }
    if (Array.isArray(parsed.questions) && parsed.answers && typeof parsed.answers === 'object') {
      return {
        questions: parsed.questions,
        answers: parsed.answers,
      }
    }
  } catch {
    return null
  }
  return null
}

function findPlanApprovalDetails(tool: ToolCallStreamBlock | undefined, blocks: StreamBlock[]): PlanApprovalDetailData | null {
  if (!tool || tool.name !== 'PlanSubmit') return null

  const fromResult = parsePlanApprovalResult(tool.result)
  if (fromResult) return fromResult

  const argsPlanFilePath = typeof tool.args?.plan_file_path === 'string' ? tool.args.plan_file_path : undefined
  const argsPlanContent = typeof tool.args?.plan_content === 'string' ? tool.args.plan_content : undefined
  const resolvedBlock = blocks.find((block): block is PlanApprovalStreamBlock => {
    if (block.type !== 'plan_approval_request' || block.status === 'pending') return false
    if (block.id === tool.id) return true
    return Boolean(argsPlanFilePath && block.planFilePath === argsPlanFilePath)
  })

  if (resolvedBlock) {
    return {
      status: resolvedBlock.status,
      planFilePath: resolvedBlock.planFilePath || argsPlanFilePath,
      planContent: resolvedBlock.content || argsPlanContent,
    }
  }

  return argsPlanFilePath || argsPlanContent
    ? { planFilePath: argsPlanFilePath, planContent: argsPlanContent }
    : null
}

function findAskUserDetails(tool: ToolCallStreamBlock | undefined, blocks: StreamBlock[]): AskUserDetailData | null {
  if (!tool || tool.name !== 'AskUser') return null

  const fromResult = parseAskUserResult(tool.result)
  if (fromResult) return fromResult

  const argsQuestions = Array.isArray(tool.args?.questions) ? tool.args.questions as Question[] : []
  const argsQuestionSet = new Set(argsQuestions.map((question) => question.question))
  const answeredBlock = blocks.find((block): block is AskUserStreamBlock => {
    if (block.type !== 'ask_user' || block.status !== 'answered' || !block.answers) return false
    if (block.id === tool.id) return true
    return argsQuestionSet.size > 0 && block.questions.some((question) => argsQuestionSet.has(question.question))
  })

  if (answeredBlock) {
    return {
      questions: answeredBlock.questions.length > 0 ? answeredBlock.questions : argsQuestions,
      answers: answeredBlock.answers || {},
    }
  }

  return argsQuestions.length > 0 ? { questions: argsQuestions, answers: {} } : null
}

function stringValue(value: unknown) {
  return typeof value === 'string' && value.trim() ? value : undefined
}

function bashIdForTool(tool: ToolCallStreamBlock) {
  return stringValue(tool.metadata?.bash_id) || stringValue(tool.args?.bash_id)
}

function isForegroundUIOnlyCommand(tool: ToolCallStreamBlock) {
  if (tool.metadata?.requires_follow_up === true) return false
  return tool.metadata?.ui_only === true || tool.metadata?.foreground === true
}

function isBackgroundBashLaunch(tool: ToolCallStreamBlock) {
  return (tool.name === 'Bash' || tool.name === 'PowerShell') && Boolean(bashIdForTool(tool)) && !isForegroundUIOnlyCommand(tool)
}

function isBackgroundCommandFollower(tool: ToolCallStreamBlock, bashId: string) {
  if (tool.name !== 'BashOutput' && tool.name !== 'KillBash') return false
  return bashIdForTool(tool) === bashId
}

function isHiddenStandaloneTool(tool: ToolCallStreamBlock) {
  return tool.name === 'BashOutput' || tool.name === 'AgentResult'
}

function backgroundCommandText(tool: ToolCallStreamBlock) {
  return stringValue(tool.metadata?.command) || stringValue(tool.args?.command) || ''
}

export function ChatRendererEngine({ blocks, isStreaming, processingDurationMs, permissionProfile, renderText, onResolveApproval, onApprovePlan, onRejectPlan, onResolveAskUser, onOpenFile, onOpenSubAgent, subAgentStatuses, processedOpen, onProcessedOpenChange, disableProcessedGrouping = false, className }: ChatRendererEngineProps) {
  const { t } = useTranslation('markdown')
  const [openToolDetailsId, setOpenToolDetailsId] = useState<string | null>(null)
  const autoReviewsByToolId = useMemo(() => {
    const reviews = new Map<string, AutoReviewStreamBlock>()
    for (const block of blocks) {
      if (block.type !== 'auto_review_update') continue
      const rawId = block.toolUseId || (block.id.startsWith('auto-review-') ? block.id.slice('auto-review-'.length) : block.id)
      if (rawId) reviews.set(rawId, block)
    }
    return reviews
  }, [blocks])
  const visibleToolIds = useMemo(() => {
    const ids = new Set<string>()
    for (const block of blocks) {
      if (block.type === 'tool_call' && !isHiddenStandaloneTool(block)) ids.add(block.id)
    }
    return ids
  }, [blocks])

  const currentOpenToolDetailsId = openToolDetailsId && visibleToolIds.has(openToolDetailsId)
    ? openToolDetailsId
    : null
  const openToolDetailsBlock = currentOpenToolDetailsId
    ? blocks.find((block): block is ToolCallStreamBlock => block.type === 'tool_call' && block.id === currentOpenToolDetailsId)
    : undefined
  const askUserDetails = findAskUserDetails(openToolDetailsBlock, blocks)
  const planApprovalDetails = findPlanApprovalDetails(openToolDetailsBlock, blocks)
  const detailsContent = askUserDetails ? (
    <AskUserDetails
      questions={askUserDetails.questions}
      answers={askUserDetails.answers}
    />
  ) : planApprovalDetails ? (
    <PlanApprovalDetails
      status={planApprovalDetails.status}
      planFilePath={planApprovalDetails.planFilePath}
      planContent={planApprovalDetails.planContent}
    />
  ) : undefined
  const handleToolDetailsOpenChange = (toolId: string, open: boolean) => {
    setOpenToolDetailsId((current) => {
      if (open) return toolId
      return current === toolId ? null : current
    })
  }

  if (blocks.length === 0) return null
  // The last block while streaming is the live one (text still arriving). Only it
  // uses the lightweight typewriter renderer; everything else uses memoized markdown.
  const lastBlock = blocks[blocks.length - 1]
  const liveTextBlockId = isStreaming && lastBlock?.type === 'text' ? lastBlock.id : null
  const renderBlockSequence = (sequence: StreamBlock[], keyPrefix = 'block', options?: { compactToolGroups?: boolean }): React.ReactNode[] => {
    const renderedBlocks: React.ReactNode[] = []
    const consumedToolIds = new Set<string>()

    for (let idx = 0; idx < sequence.length; idx++) {
      const block = sequence[idx]
      const key = `${keyPrefix}-${idx}`

      if (block.type === 'tool_call') {
        const firstTool = block as ToolCallStreamBlock
        if (consumedToolIds.has(firstTool.id)) {
          continue
        }
        if (isHiddenStandaloneTool(firstTool)) {
          consumedToolIds.add(firstTool.id)
          continue
        }
        if (isBackgroundBashLaunch(firstTool)) {
          const bashId = bashIdForTool(firstTool) || ''
          const tools: ToolCallStreamBlock[] = [firstTool]
          for (let cursor = idx + 1; cursor < sequence.length; cursor++) {
            const nextBlock = sequence[cursor]
            if (nextBlock.type !== 'tool_call') continue
            const nextTool = nextBlock as ToolCallStreamBlock
            if (!isBackgroundCommandFollower(nextTool, bashId)) continue
            tools.push(nextTool)
            consumedToolIds.add(nextTool.id)
          }

          renderedBlocks.push(
            <BackgroundCommandBlock
              key={key}
              bashId={bashId}
              command={backgroundCommandText(firstTool)}
              steps={tools}
              autoReviewsByToolId={autoReviewsByToolId}
            />
          )
          continue
        }

        const tools: ToolCallStreamBlock[] = []
        let cursor = idx
        while (cursor < sequence.length && sequence[cursor].type === 'tool_call') {
          const nextTool = sequence[cursor] as ToolCallStreamBlock
          if (consumedToolIds.has(nextTool.id) || isBackgroundBashLaunch(nextTool)) break
          if (isHiddenStandaloneTool(nextTool)) {
            consumedToolIds.add(nextTool.id)
            cursor++
            continue
          }
          tools.push(nextTool)
          cursor++
        }

        if (tools.length === 0) {
          idx = cursor - 1
          continue
        }

        // Collapse a tool run into a "Used N tools" header when it is followed by
        // more content, OR once streaming has finished — so a trailing run (e.g.
        // result-collection calls at the tail of the processed section) also folds
        // instead of sitting expanded. While still streaming, keep a trailing run
        // expanded so in-progress tool calls stay visible live.
        const containsAgent = tools.some((tool) => tool.name === 'Agent')
        const hasAutoReview = tools.some((tool) => autoReviewsByToolId.has(tool.id))
        const shouldCollapse = !containsAgent && !hasAutoReview && (cursor < sequence.length || !isStreaming)
        renderedBlocks.push(
          <ToolGroupBlock
            key={key}
            tools={tools}
            collapsed={shouldCollapse}
            compact={options?.compactToolGroups}
            subAgentStatuses={subAgentStatuses}
            autoReviewsByToolId={autoReviewsByToolId}
            onOpenFile={onOpenFile}
            onOpenSubAgent={onOpenSubAgent}
            onToolDetailsOpenChange={handleToolDetailsOpenChange}
          />
        )
        idx = cursor - 1
        continue
      }

      switch (block.type) {
        case 'thinking': {
          const tb = block as { content: string }
          renderedBlocks.push(
            <ErrorBoundary
              key={key}
              fallback={
                <div className="text-sm text-muted-foreground italic">
                  {t('renderError')}
                </div>
              }
            >
              <div className="min-w-0 max-w-full overflow-x-hidden text-sm leading-[22px] text-foreground">
                <TextRenderer content={tb.content} renderContent={renderText} />
              </div>
            </ErrorBoundary>
          )
          break
        }
        case 'approval_request': {
          const ab = block as ApprovalStreamBlock
          const toolUseId = ab.id.startsWith('approval-') ? ab.id.slice('approval-'.length) : ab.id
          renderedBlocks.push(
            <ApprovalBlock
              key={key}
              toolUseId={toolUseId}
              toolName={ab.toolName}
              args={ab.args}
              reason={ab.reason}
              status={ab.status}
              rulePattern={ab.rulePattern}
              permissionSource={ab.permissionSource}
              permissionProfile={permissionProfile}
              onResolve={onResolveApproval || (() => {})}
            />
          )
          break
        }
        case 'auto_review_update': {
          break
        }
        case 'guidance_applied': {
          const gb = block as GuidanceAppliedStreamBlock
          renderedBlocks.push(
            <div key={key} className="my-2 flex max-w-full items-start gap-2 rounded-md border border-emerald-500/15 bg-emerald-500/[0.04] px-3 py-2 text-sm leading-5 text-emerald-800 dark:text-emerald-300">
              <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" strokeWidth={2} />
              <div className="min-w-0 flex-1">
                <div className="font-medium">{t('guidanceApplied')}</div>
                {gb.content?.trim() && (
                  <div className="mt-1 line-clamp-2 break-words text-xs leading-5 text-emerald-800/75 dark:text-emerald-300/75">
                    {gb.content.trim()}
                  </div>
                )}
              </div>
            </div>
          )
          break
        }
        case 'context_compaction': {
          const cb = block as ContextCompactionStreamBlock
          renderedBlocks.push(
            <div key={key} className="my-3 flex w-full items-center gap-3 text-muted-foreground/70">
              <div className="h-px min-w-6 flex-1 bg-border/60" />
              <span className="shrink-0 text-xs leading-5">
                {cb.content || t(cb.status === 'completed' ? 'contextCompacted' : 'contextCompaction')}
              </span>
              <div className="h-px min-w-6 flex-1 bg-border/60" />
            </div>
          )
          break
        }
        case 'plan_enter':
        case 'plan_exit':
        case 'plan_content_update':
          break
        case 'plan_approval_request': {
          const pab = block as PlanApprovalStreamBlock
          if (pab.status === 'approved' || pab.status === 'rejected' || pab.status === 'cancelled') {
            break
          }
          renderedBlocks.push(
            <PlanApprovalBlock
              key={key}
              id={pab.id}
              planFilePath={pab.planFilePath || ''}
              content={pab.content}
              status={pab.status}
              permissionProfile={permissionProfile}
              onApprove={onApprovePlan}
              onReject={onRejectPlan}
            />
          )
          break
        }
        case 'ask_user': {
          const aq = block as AskUserStreamBlock
          if (aq.status === 'answered') {
            break
          }
          renderedBlocks.push(
            <AskUserBlock
              key={key}
              id={aq.id}
              questions={aq.questions}
              status={aq.status}
              answers={aq.answers}
              agentId={aq.agentId}
              permissionProfile={permissionProfile}
              onResolve={onResolveAskUser || (() => {})}
            />
          )
          break
        }
        case 'llm_retry': {
          const rb = block as LLMRetryStreamBlock
          const retryError = retryErrorDisplay(rb.error)
          if (rb.status === 'recovered') {
            break
          }
          renderedBlocks.push(
            <div
              key={key}
              className={`my-2 rounded-md border px-3 py-2 text-sm ${
                rb.status === 'exhausted'
                  ? 'border-red-500/20 bg-red-500/[0.04] text-red-700 dark:text-red-300'
                  : 'border-amber-500/20 bg-amber-500/[0.04] text-amber-800 dark:text-amber-300'
              }`}
            >
              {rb.status === 'retrying' && (
                <>
                  <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 font-medium leading-5">
                    <Loader2 className="h-4 w-4 shrink-0 animate-spin text-amber-600 dark:text-amber-400" />
                    <span>Retrying {rb.attempt ?? '?'}/{rb.max ?? '?'}</span>
                    {retryError.status && (
                      <span className="rounded border border-amber-500/25 px-1.5 py-0.5 text-xs font-semibold leading-4 text-amber-700 dark:text-amber-300">
                        {retryError.status}
                      </span>
                    )}
                    <RetryCountdown delayMs={rb.delayMs} resetKey={rb.attempt} />
                  </div>
                  {retryError.body && (
                    <div className="mt-2 break-all text-xs leading-5 text-amber-700/85 dark:text-amber-300/85">
                      {retryError.body}
                    </div>
                  )}
                </>
              )}
              {rb.status === 'exhausted' && (
                <>
                  <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 font-medium leading-5">
                    <AlertTriangle className="h-4 w-4 shrink-0 text-red-500" />
                    <span>Retries exhausted{rb.max ? ` after ${rb.max}` : ''}</span>
                    {retryError.status && (
                      <span className="rounded border border-red-500/25 px-1.5 py-0.5 text-xs font-semibold leading-4 text-red-600 dark:text-red-300">
                        {retryError.status}
                      </span>
                    )}
                  </div>
                  {retryError.body && (
                    <div className="mt-2 break-all text-xs leading-5 text-red-600/85 dark:text-red-300/85">
                      {retryError.body}
                    </div>
                  )}
                </>
              )}
            </div>
          )
          break
        }
        case 'text': {
          const tb = block as TextStreamBlock
          renderedBlocks.push(
            <ErrorBoundary
              key={key}
              fallback={
                <div className="text-sm text-muted-foreground italic">
                  {t('renderError')}
                </div>
              }
            >
              <div className="min-w-0 max-w-full overflow-x-hidden text-sm leading-[22px] text-foreground">
                <TextRenderer content={tb.content} renderContent={renderText} live={tb.id === liveTextBlockId} />
              </div>
            </ErrorBoundary>
          )
          break
        }
      }
    }
    return renderedBlocks
  }

  const findFinalResponseIndex = () => {
    for (let idx = blocks.length - 1; idx >= 0; idx--) {
      const block = blocks[idx]
      if (block.type === 'text' && block.content.trim() && (block.textKind === 'response' || !block.textKind)) {
        return idx
      }
    }
    return -1
  }

  let renderedBlocks: React.ReactNode[]
  const finalResponseIndex = !isStreaming && !disableProcessedGrouping ? findFinalResponseIndex() : -1
  if (finalResponseIndex > 0) {
    const preFinalBlocks = blocks.slice(0, finalResponseIndex)
    const processedBlocks = preFinalBlocks.filter((block) => !(block.type === 'tool_call' && (block.name === 'Agent' || isHiddenStandaloneTool(block))))
    const agentBlocks = preFinalBlocks.filter((block) => block.type === 'tool_call' && block.name === 'Agent')
    const processedNodes = renderBlockSequence(processedBlocks, 'processed-block')
    const agentNodes = renderBlockSequence(agentBlocks, 'agent-block', { compactToolGroups: true })
    const hasAgentNodes = agentNodes.length > 0
    renderedBlocks = [
      processedNodes.length > 0 ? (
        <div key="processed-and-agents" className="space-y-0.5">
          <ProcessedGroupBlock
            durationMs={processingDurationMs}
            open={processedOpen}
            onOpenChange={onProcessedOpenChange}
            compact={hasAgentNodes}
          >
            {processedNodes}
          </ProcessedGroupBlock>
          {agentNodes}
        </div>
      ) : hasAgentNodes ? (
        <div key="agent-blocks" className="space-y-0.5">
          {agentNodes}
        </div>
      ) : null,
      ...renderBlockSequence(blocks.slice(finalResponseIndex), 'final-block'),
    ].filter(Boolean) as React.ReactNode[]
  } else {
    renderedBlocks = renderBlockSequence(blocks)
  }

  return (
    <StreamingContext.Provider value={!!isStreaming}>
    <div className={cn('min-w-0 max-w-full overflow-x-hidden', className)}>
      <div className="min-w-0 max-w-full space-y-2 overflow-x-hidden">
        {renderedBlocks}
      </div>
      <ToolDetailsModal
        open={Boolean(openToolDetailsBlock)}
        title={openToolDetailsBlock ? getToolDisplayLabel(t, openToolDetailsBlock.name, openToolDetailsBlock.args || {}) || t('tool') : t('tool')}
        args={openToolDetailsBlock?.args || {}}
        result={openToolDetailsBlock?.result}
        isError={openToolDetailsBlock?.isError}
        onClose={() => {
          if (currentOpenToolDetailsId) handleToolDetailsOpenChange(currentOpenToolDetailsId, false)
        }}
      >
        {detailsContent}
      </ToolDetailsModal>
    </div>
    </StreamingContext.Provider>
  )
}
