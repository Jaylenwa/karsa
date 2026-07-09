import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import type { AutoReviewStreamBlock, ToolCallStreamBlock } from '@/services/types'
import { ToolBlock, parseViewImageImages } from './ToolBlock'
import { getIconForKind, getToolGroupIconKind } from './toolIcons'
import { AnimatedCollapse } from './AnimatedCollapse'
import { ImagePreview } from '@/components/ui/ImagePreview'

interface ToolGroupBlockProps {
  tools: ToolCallStreamBlock[]
  collapsed?: boolean
  defaultOpen?: boolean
  compact?: boolean
  className?: string
  subAgentStatuses?: Record<string, string | undefined>
  autoReviewsByToolId?: Map<string, AutoReviewStreamBlock>
  onOpenFile?: (path: string) => void
  onOpenSubAgent?: (agentId: string, info?: { agentType?: string; description?: string; status?: string }) => void
  onToolDetailsOpenChange?: (toolId: string, open: boolean) => void
}

function getToolFilePath(tool: ToolCallStreamBlock): string | undefined {
  const args = tool.args || {}
  return (args.file_path || args.filePath || args.path) as string | undefined
}

function compactParts(parts: Array<string | null | undefined>) {
  return parts.filter((part): part is string => Boolean(part))
}

function stringValue(value: unknown) {
  return typeof value === 'string' && value.trim() ? value : undefined
}

function parseAgentID(tool: ToolCallStreamBlock) {
  const metadataID = stringValue(tool.metadata?.agent_id) || stringValue(tool.metadata?.agentId)
  if (metadataID) return metadataID

  if (!tool.result) return undefined
  try {
    const parsed = JSON.parse(tool.result.trim())
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const payload = parsed as Record<string, unknown>
      return stringValue(payload.id) || stringValue(payload.agent_id) || stringValue(payload.agentId)
    }
  } catch {
    return undefined
  }
  return undefined
}

export function ToolGroupBlock({ tools, collapsed = true, defaultOpen = false, compact = false, className, subAgentStatuses, autoReviewsByToolId, onOpenFile, onOpenSubAgent, onToolDetailsOpenChange }: ToolGroupBlockProps) {
  const { t } = useTranslation('markdown')
  const visibleTools = useMemo(() => tools.filter((tool) => tool.name !== 'BashOutput' && tool.name !== 'AgentResult'), [tools])
  const [isOpen, setIsOpen] = useState(defaultOpen)
  const [previewImage, setPreviewImage] = useState<{ src: string; name: string } | null>(null)

  useEffect(() => {
    if (collapsed) setIsOpen(false)
  }, [collapsed])

  const summary = useMemo(() => {
    const editedFiles = new Set<string>()
    const exploredFiles = new Set<string>()
    let searches = 0
    let commands = 0
    let otherTools = 0

    for (const tool of visibleTools) {
      const name = tool.name
      const filePath = getToolFilePath(tool)

      if (name === 'Write' || name === 'Edit') {
        if (filePath) editedFiles.add(filePath)
        else otherTools++
        continue
      }

      if (name === 'Read') {
        if (filePath) exploredFiles.add(filePath)
        else otherTools++
        continue
      }

      if (name === 'Grep' || name === 'Glob' || name === 'WebSearch') {
        searches++
        continue
      }

      if (name === 'Bash') {
        commands++
        continue
      }

      otherTools++
    }

    return compactParts([
      editedFiles.size > 0 ? t('toolGroupEditedFiles', { count: editedFiles.size }) : null,
      exploredFiles.size > 0 ? t('toolGroupExploredFiles', { count: exploredFiles.size }) : null,
      searches > 0 ? t('toolGroupSearches', { count: searches }) : null,
      commands > 0 ? t('toolGroupCommands', { count: commands }) : null,
      otherTools > 0 ? t('toolGroupTools', { count: otherTools }) : null,
    ]).join(' ')
  }, [visibleTools, t])

  const hasPending = visibleTools.some((tool) => tool.status === 'pending')
  const label = summary || t('toolGroupTools', { count: visibleTools.length })
  const Icon = getIconForKind(getToolGroupIconKind(visibleTools.map((tool) => tool.name)))

  const renderToolBlock = (tool: ToolCallStreamBlock) => (
    <ToolBlock
      key={tool.id}
      id={tool.id}
      name={tool.name}
      args={tool.args}
      result={tool.result}
      status={tool.status}
      isError={tool.isError}
      metadata={tool.metadata}
      autoReview={autoReviewsByToolId?.get(tool.id)}
      subAgentStatus={tool.name === 'Agent' ? subAgentStatuses?.[parseAgentID(tool) || ''] : undefined}
      className={compact ? 'my-0' : undefined}
      onOpenFile={onOpenFile}
      onOpenSubAgent={onOpenSubAgent}
      onDetailsOpenChange={(open) => onToolDetailsOpenChange?.(tool.id, open)}
    />
  )

  // Render the ordered tool list, merging runs of consecutive ViewImage calls
  // into a single flex-wrap thumbnail row so the images sit side by side
  // (wrapping only at the conversation width). A pending ViewImage shows a
  // placeholder square in the same run so the layout doesn't jump from a tool
  // row to a thumbnail once it completes. Any other tool — or a failed/empty
  // ViewImage — renders as a normal ToolBlock and breaks the run.
  type ThumbSlot =
    | { kind: 'image'; toolId: string; dataUrl: string; name: string }
    | { kind: 'pending'; toolId: string }

  const renderToolItems = (list: ToolCallStreamBlock[]) => {
    const items: React.ReactNode[] = []
    let run: ThumbSlot[] = []

    const flushRun = () => {
      if (run.length === 0) return
      const slots = run
      items.push(
        <div key={`viewimage-${slots[0].toolId}`} className={cn('flex flex-wrap gap-2', compact ? 'my-0.5' : 'my-1.5')}>
          {slots.map((slot, index) =>
            slot.kind === 'image' ? (
              <button
                key={`${slot.toolId}-${index}`}
                type="button"
                onClick={() => setPreviewImage({ src: slot.dataUrl, name: slot.name })}
                className="h-28 w-28 shrink-0 overflow-hidden rounded-2xl border border-border bg-muted/30 shadow-sm transition-opacity hover:opacity-90"
              >
                <img src={slot.dataUrl} alt={slot.name} className="h-full w-full object-cover" />
              </button>
            ) : (
              <div
                key={`${slot.toolId}-${index}`}
                className="h-28 w-28 shrink-0 animate-pulse rounded-2xl border border-border bg-muted/30 shadow-sm"
              />
            )
          )}
        </div>
      )
      run = []
    }

    for (const tool of list) {
      if (tool.name === 'ViewImage' && !tool.isError) {
        if (tool.status === 'completed') {
          const thumbs = parseViewImageImages(tool.metadata)
          if (thumbs.length > 0) {
            for (const thumb of thumbs) {
              run.push({ kind: 'image', toolId: tool.id, dataUrl: thumb.dataUrl, name: thumb.name })
            }
            continue
          }
          // completed but no image metadata → fall through to the normal row
        } else {
          run.push({ kind: 'pending', toolId: tool.id })
          continue
        }
      }
      flushRun()
      items.push(renderToolBlock(tool))
    }
    flushRun()
    return items
  }

  if (visibleTools.length === 0) return null

  if (!collapsed) {
    return (
      <div className={cn(compact ? 'my-0.5' : 'my-1.5', className)}>
        {renderToolItems(visibleTools)}
        {previewImage && (
          <ImagePreview src={previewImage.src} alt={previewImage.name} onClose={() => setPreviewImage(null)} />
        )}
      </div>
    )
  }

  return (
    <div className={cn(compact ? 'my-0.5' : 'my-1.5', className)}>
      <div className="flex h-7 items-center gap-2">
        <button
          type="button"
          onClick={() => setIsOpen((open) => !open)}
          className="flex h-7 min-w-0 items-center gap-2 text-left text-muted-foreground/65 transition-colors hover:text-muted-foreground"
        >
          {!hasPending && (
            <span className="grid h-4 w-4 shrink-0 place-items-center">
              <Icon className="h-4 w-4 text-muted-foreground/55" />
            </span>
          )}
          <span className={cn("text-[15px] font-medium leading-7", hasPending && "karsa-running-text")}>
            {label}
          </span>
        </button>
      </div>

      <AnimatedCollapse open={isOpen} innerClassName="pt-1">
        {renderToolItems(visibleTools)}
      </AnimatedCollapse>
      {previewImage && (
        <ImagePreview src={previewImage.src} alt={previewImage.name} onClose={() => setPreviewImage(null)} />
      )}
    </div>
  )
}
