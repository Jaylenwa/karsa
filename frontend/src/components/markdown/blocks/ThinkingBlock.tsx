import { useState, useEffect } from 'react'
import { motion, AnimatePresence } from 'motion/react'
import { Brain } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'

interface ThinkingBlockProps {
  content: string
  isStreaming?: boolean
  className?: string
}

export function ThinkingBlock({ content, isStreaming, className }: ThinkingBlockProps) {
  const { t } = useTranslation('markdown')
  const [isOpen, setIsOpen] = useState(false)

  useEffect(() => {
    if (isStreaming) {
      setIsOpen(true)
    } else if (isOpen) {
      setIsOpen(false)
    }
  }, [isStreaming])

  if (!content) return null

  return (
    <div className={cn("group/think my-1.5", className)}>
      <button
        onClick={() => setIsOpen(!isOpen)}
        className="flex items-center gap-2 w-full text-left py-1"
      >
        <motion.div
          animate={isStreaming ? {
            scale: [1, 1.1, 1],
            opacity: [0.6, 1, 0.6],
          } : { scale: 1, opacity: 0.6 }}
          transition={isStreaming ? {
            duration: 1.5,
            repeat: Infinity,
            ease: "easeInOut",
          } : { duration: 0.3 }}
        >
          <Brain className="w-4 h-4 text-muted-foreground/60 flex-shrink-0" />
        </motion.div>
        <span className="text-[13px] font-medium text-muted-foreground/70 tracking-wide">
          {t('thinking')}
        </span>
      </button>

      <AnimatePresence>
        {isOpen && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
            className="overflow-hidden relative"
          >
            <div className="text-[13px] text-muted-foreground/80 leading-relaxed whitespace-pre-wrap font-mono py-1.5 pr-2">
              {content}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
