import { useState } from 'react'
import { ChevronRight, X, Loader2 } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'

interface ToolCardProps {
  name: string
  input?: string
  output?: string
  status?: 'loading' | 'success' | 'error'
}

export function ToolCard({ name, input, output, status = 'success' }: ToolCardProps) {
  const { t } = useTranslation('markdown')
  const [isInputOpen, setIsInputOpen] = useState(false)
  const [isOutputOpen, setIsOutputOpen] = useState(false)

  return (
    <div className={cn(
      "my-1.5 rounded-lg border overflow-hidden transition-colors duration-200",
      status === 'loading'
        ? "border-primary/20 bg-primary/[0.03]"
        : status === 'error'
          ? "border-destructive/20 bg-destructive/[0.03]"
          : "border-border/60 bg-muted/20"
    )}>
      {/* Header */}
      <div className="flex items-center gap-2 px-3 py-2">
        <div className="flex items-center gap-1.5 flex-shrink-0">
          {status === 'loading' ? (
            <Loader2 className="w-3 h-3 animate-spin text-primary/70" />
          ) : status === 'error' ? (
            <X className="w-3 h-3 text-destructive/70" />
          ) : (
            <div className="w-1.5 h-1.5 rounded-full bg-emerald-500/70" />
          )}
        </div>
        <span className="text-xs font-mono tracking-tight text-muted-foreground">
          {name}
        </span>
      </div>

      {/* Input */}
      {input && (
        <div className="border-t border-border/40">
          <button
            onClick={() => setIsInputOpen(!isInputOpen)}
            className="flex items-center gap-1.5 w-full px-3 py-1.5 text-left hover:bg-muted/30 transition-colors"
          >
            <ChevronRight className={cn(
              "w-3 h-3 text-muted-foreground/40 transition-transform duration-200",
              isInputOpen && "rotate-90"
            )} />
            <span className="text-[10px] font-mono text-muted-foreground/50 uppercase tracking-widest">{t('input')}</span>
          </button>
          {isInputOpen && (
            <pre className="px-3 pb-2 text-[11px] font-mono text-muted-foreground/80 leading-relaxed overflow-x-auto whitespace-pre-wrap break-all bg-muted/30 rounded-md mx-2 mb-2 px-2.5 py-2 border border-border/30">
              {JSON.stringify(JSON.parse(input), null, 2)}
            </pre>
          )}
        </div>
      )}

      {/* Output */}
      {output && (
        <div className="border-t border-border/30">
          <button
            onClick={() => setIsOutputOpen(!isOutputOpen)}
            className="flex items-center gap-1.5 w-full px-3 py-1.5 text-left hover:bg-muted/30 transition-colors"
          >
            <ChevronRight className={cn(
              "w-3 h-3 text-muted-foreground/40 transition-transform duration-200",
              isOutputOpen && "rotate-90"
            )} />
            <span className={cn(
              "text-[10px] font-mono uppercase tracking-widest",
              status === 'error' ? "text-destructive/50" : "text-muted-foreground/50"
            )}>
              {status === 'error' ? t('outputError') : t('output')}
            </span>
          </button>
          {isOutputOpen && (
            <pre className={cn(
              "text-[11px] font-mono leading-relaxed overflow-x-auto whitespace-pre-wrap break-all rounded-md mx-2 mb-2 px-2.5 py-2 border",
              status === 'error'
                ? "text-destructive/80 bg-destructive/[0.04] border-destructive/20"
                : "text-muted-foreground/80 bg-muted/30 border-border/30"
            )}>
              {output.length > 1000 ? output.slice(0, 1000) + '...' : output}
            </pre>
          )}
        </div>
      )}
    </div>
  )
}
