import { useState, useEffect, ReactNode } from 'react'
import { Check, Code2, Copy } from 'lucide-react'
import { cn } from '@/utils/cn'
import { highlightCode, type HighlightResult } from '@/utils/shiki'
import { useTranslation } from 'react-i18next'
import { useIsStreaming } from '../StreamingContext'

interface CodeBlockProps {
  children: ReactNode
  codeString: string
  language?: string
  showLineNumbers?: boolean
  className?: string
}

export function CodeBlock({
  children,
  codeString,
  language,
  showLineNumbers = false,
  className,
}: CodeBlockProps) {
  const { t } = useTranslation('markdown')
  const isStreaming = useIsStreaming()
  const [copied, setCopied] = useState(false)
  const [highlighted, setHighlighted] = useState<HighlightResult | null>(null)
  const displayLanguage = (highlighted?.lang || language || 'text').toLowerCase()

  const handleCopy = async () => {
    await navigator.clipboard.writeText(codeString)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  useEffect(() => {
    // While the message is still streaming, skip the (CPU-heavy) Shiki highlight
    // and render the plain-text fallback. Highlight once streaming completes.
    if (isStreaming) return

    let cancelled = false
    const lang = language || 'text'

    highlightCode(codeString, lang).then((result) => {
      if (!cancelled) {
        setHighlighted(result)
      }
    })

    return () => {
      cancelled = true
    }
  }, [codeString, language, isStreaming])

  const lines = codeString.split('\n')

  return (
    <div dir="ltr" className={cn("not-prose group relative my-3 max-w-full min-w-0 overflow-hidden rounded-lg border border-border/45 bg-muted/[0.18] text-card-foreground", className)}>
      <div className="flex h-8 items-center justify-between gap-2.5 px-3">
        <div className="flex min-w-0 items-center gap-2">
          <Code2 className="h-3.5 w-3.5 flex-shrink-0 text-muted-foreground" />
          <span className="truncate text-[13px] font-medium text-foreground/85">
            {displayLanguage}
          </span>
        </div>
        <button
          onClick={handleCopy}
          className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-background/70 hover:text-foreground"
          aria-label={t('copyCode')}
        >
          {copied ? (
            <Check className="h-3.5 w-3.5 text-emerald-600" />
          ) : (
            <Copy className="h-3.5 w-3.5" />
          )}
        </button>
      </div>

      {highlighted ? (
        showLineNumbers ? (
          <div className="flex min-w-0 max-w-full">
            <div className="select-none border-r border-border/30 px-2.5 pb-3 pt-2 text-right font-mono text-xs leading-6 text-muted-foreground/60">
              {lines.map((_, i) => (
                <div key={i}>{i + 1}</div>
              ))}
            </div>
            <div
              className="shiki-wrapper min-w-0 flex-1 overflow-x-auto overflow-y-hidden text-sm [&>pre]:m-0 [&>pre]:max-w-full [&>pre]:bg-transparent! [&>pre]:px-3 [&>pre]:pb-3 [&>pre]:pt-2 [&>pre]:whitespace-pre-wrap [&>pre]:break-words [&>pre]:[overflow-wrap:anywhere]"
              dangerouslySetInnerHTML={{ __html: highlighted.html }}
            />
          </div>
        ) : (
          <div
            className="shiki-wrapper max-w-full overflow-x-auto overflow-y-hidden text-sm [&>pre]:m-0 [&>pre]:max-w-full [&>pre]:bg-transparent! [&>pre]:px-3 [&>pre]:pb-3 [&>pre]:pt-2 [&>pre]:whitespace-pre-wrap [&>pre]:break-words [&>pre]:[overflow-wrap:anywhere]"
            dangerouslySetInnerHTML={{ __html: highlighted.html }}
          />
        )
      ) : (
        <pre className={cn("max-w-full overflow-x-auto overflow-y-hidden whitespace-pre-wrap break-words px-3 pb-3 pt-2 text-sm [overflow-wrap:anywhere]", showLineNumbers && "flex")}>
          {showLineNumbers && (
            <div className="min-w-8 select-none pr-3 text-right font-mono text-xs leading-6 text-muted-foreground/60">
              {lines.map((_, i) => (
                <div key={i}>{i + 1}</div>
              ))}
            </div>
          )}
          <code className="min-w-0 font-mono text-foreground">{children}</code>
        </pre>
      )}
    </div>
  )
}
