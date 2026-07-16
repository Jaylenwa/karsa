import { useState } from 'react'
import { diffLines, type Change } from 'diff'
import { Check, Code2, Copy, Minus, Plus } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'

interface DiffBlockProps {
  oldContent?: string
  newContent?: string
  rawDiff?: string
  language?: string
  className?: string
}

export function DiffBlock({
  oldContent,
  newContent,
  rawDiff,
  language = 'diff',
  className,
}: DiffBlockProps) {
  const { t } = useTranslation('markdown')
  const [copied, setCopied] = useState(false)

  const handleCopy = async () => {
    const text = rawDiff || [oldContent, newContent].filter(Boolean).join('\n')
    await navigator.clipboard.writeText(text)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  let changes: Change[] = []
  if (rawDiff) {
    // Parse unified diff format
    changes = diffLines(rawDiff, '')
  } else if (oldContent !== undefined && newContent !== undefined) {
    changes = diffLines(oldContent, newContent)
  }

  const hasContent = changes.length > 0 || rawDiff

  return (
    <div dir="ltr" className={cn("not-prose group relative my-3 overflow-hidden rounded-lg border border-border/45 bg-muted/[0.18] text-card-foreground", className)}>
      <div className="flex h-8 items-center justify-between gap-2.5 border-b border-border/25 px-3">
        <div className="flex min-w-0 items-center gap-2">
          <Code2 className="h-3.5 w-3.5 flex-shrink-0 text-muted-foreground" />
          <span className="truncate text-[13px] font-medium text-foreground/85">
            {language}
          </span>
        </div>
        <button
          onClick={handleCopy}
          className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-background/70 hover:text-foreground"
          aria-label={t('copyDiff')}
        >
          {copied ? (
            <Check className="h-3.5 w-3.5 text-emerald-600" />
          ) : (
            <Copy className="h-3.5 w-3.5" />
          )}
        </button>
      </div>

      <div className="overflow-x-auto px-3 pb-3 pt-2 text-sm">
        {hasContent ? (
          <div className="font-mono">
            {rawDiff ? (
              <pre className="whitespace-pre-wrap text-emerald-700">{rawDiff}</pre>
            ) : (
              changes.map((part, index) => {
                if (part.added) {
                  return (
                    <div key={index} className="flex bg-emerald-500/[0.08]">
                      <span className="w-6 shrink-0 select-none text-emerald-600">
                        <Plus className="inline h-3 w-3" />
                      </span>
                      <span className="text-emerald-700">{part.value}</span>
                    </div>
                  )
                } else if (part.removed) {
                  return (
                    <div key={index} className="flex bg-red-500/[0.08]">
                      <span className="w-6 shrink-0 select-none text-red-600">
                        <Minus className="inline h-3 w-3" />
                      </span>
                      <span className="text-red-700">{part.value}</span>
                    </div>
                  )
                } else {
                  return (
                    <div key={index} className="flex">
                      <span className="w-6 shrink-0 select-none text-muted-foreground/35" />
                      <span className="text-foreground/70">{part.value}</span>
                    </div>
                  )
                }
              })
            )}
          </div>
        ) : (
          <pre className="text-muted-foreground">{t('noChanges')}</pre>
        )}
      </div>
    </div>
  )
}
