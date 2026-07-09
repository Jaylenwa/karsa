import { useState } from 'react'
import { CheckCircle2, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { AnimatePresence, motion } from 'motion/react'
import { collapseContentMotion, collapseTransition } from './animations'
import { cn } from '@/utils/cn'

interface ProcessedGroupBlockProps {
  durationMs?: number
  children: React.ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
  compact?: boolean
}

function formatDuration(durationMs?: number) {
  if (!durationMs || durationMs < 1000) return null
  const totalSeconds = Math.max(1, Math.round(durationMs / 1000))
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  if (minutes <= 0) return `${seconds}s`
  if (seconds <= 0) return `${minutes}m`
  return `${minutes}m ${seconds}s`
}

export function ProcessedGroupBlock({ durationMs, children, open, onOpenChange, compact = false }: ProcessedGroupBlockProps) {
  const { t } = useTranslation('markdown')
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const isOpen = open ?? uncontrolledOpen
  const duration = formatDuration(durationMs)
  const setIsOpen = (nextOpen: boolean) => {
    if (onOpenChange) {
      onOpenChange(nextOpen)
      return
    }
    setUncontrolledOpen(nextOpen)
  }

  return (
    <div className={cn(
      'border-b border-border/60',
      compact ? 'mb-1 pb-1' : 'mb-3 pb-2'
    )}>
      <button
        type="button"
        onClick={() => setIsOpen(!isOpen)}
        className={cn(
          'flex items-center text-left text-muted-foreground/70 transition-colors hover:text-muted-foreground',
          compact ? 'h-7 gap-1.5' : 'h-8 gap-2'
        )}
      >
        <span className="grid h-4 w-4 shrink-0 place-items-center">
          <CheckCircle2 className="h-4 w-4 text-muted-foreground/55" />
        </span>
        <span className={cn(
          'font-medium',
          compact ? 'text-[14px] leading-7' : 'text-[15px] leading-8'
        )}>
          {duration
            ? t('processedWithDuration', { duration })
            : t('processed')}
        </span>
        <span className="grid h-4 w-4 shrink-0 place-items-center">
          <motion.span
            animate={{ rotate: isOpen ? 90 : 0 }}
            transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
            className="inline-flex"
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </motion.span>
        </span>
      </button>

      <AnimatePresence initial={false}>
        {isOpen && (
          <motion.div
            key="processed-content"
            {...collapseContentMotion}
            transition={collapseTransition}
            className="overflow-hidden"
          >
            <div className={cn(compact ? 'space-y-1.5 pt-0.5' : 'space-y-2 pt-1')}>
              {children}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
