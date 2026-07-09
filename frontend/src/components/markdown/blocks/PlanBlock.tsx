import { useState } from 'react'
import { motion } from 'motion/react'
import { MapPin, ChevronDown, FileText } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import { MarkdownRenderer } from '../MarkdownRenderer'

interface PlanBlockProps {
  planFilePath: string
  content?: string
  className?: string
}

export function PlanBlock({ planFilePath, content, className }: PlanBlockProps) {
  const { t } = useTranslation('markdown')
  const [isExpanded, setIsExpanded] = useState(false)

  return (
    <motion.div
      initial={{ opacity: 0, y: -6 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.25, ease: [0.4, 0, 0.2, 1] }}
      className={cn(
        "my-2.5 rounded-xl border border-indigo-500/20 bg-gradient-to-b from-indigo-500/[0.06] to-transparent overflow-hidden shadow-sm",
        className
      )}
    >
      <div className="flex items-center gap-2.5 px-4 py-3">
        <div className="w-7 h-7 rounded-lg bg-indigo-500/10 flex items-center justify-center flex-shrink-0">
          <MapPin className="w-4 h-4 text-indigo-600/80" />
        </div>
        <div className="flex-1 min-w-0">
          <span className="text-[13px] font-semibold text-indigo-700/80">
            {t('planModeActive')}
          </span>
          <div className="flex items-center gap-1.5 mt-0.5">
            <FileText className="w-3 h-3 text-indigo-600/40 flex-shrink-0" />
            <span className="text-[12px] font-mono text-indigo-600/60 truncate">
              {planFilePath}
            </span>
          </div>
        </div>
        {content && (
          <button
            onClick={() => setIsExpanded(!isExpanded)}
            className="flex items-center gap-1 text-[11px] font-mono text-indigo-600/40 hover:text-indigo-600/60 transition-colors"
          >
            <ChevronDown className={cn(
              "w-3 h-3 transition-transform duration-200",
              isExpanded && "rotate-180"
            )} />
          </button>
        )}
      </div>

      {content && isExpanded && (
        <div className="px-4 pb-3 border-t border-indigo-500/10 bg-indigo-500/[0.02]">
          <div className="mt-2 max-h-64 overflow-y-auto">
            <MarkdownRenderer content={content} />
          </div>
        </div>
      )}
    </motion.div>
  )
}