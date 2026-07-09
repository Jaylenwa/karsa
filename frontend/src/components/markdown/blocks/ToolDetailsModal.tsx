import type { ReactNode } from 'react'
import { X } from 'lucide-react'
import { motion, AnimatePresence } from 'motion/react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

interface ToolDetailsModalProps {
  open: boolean
  title: string
  args: Record<string, unknown>
  result?: string
  isError?: boolean
  children?: ReactNode
  onClose: () => void
}

function stringifyJson(value: unknown, fallback = '') {
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return fallback
  }
}

function formatParsedOutput(parsed: unknown, fallback: string) {
  if (typeof parsed === 'string') return parsed
  return stringifyJson(parsed, fallback)
}

function formatDetailsOutput(result?: string) {
  if (!result) return ''
  const trimmed = result.trim()
  if (!trimmed) return result

  try {
    return formatParsedOutput(JSON.parse(trimmed), result)
  } catch {
    return result
  }
}

export function ToolDetailsModal({ open, title, args, result, isError, children, onClose }: ToolDetailsModalProps) {
  const { t } = useTranslation('markdown')
  if (typeof document === 'undefined') return null
  const inputText = stringifyJson(args || {}, '{}')
  const outputText = formatDetailsOutput(result)

  return createPortal(
    <AnimatePresence>
      {open && (
        <motion.div
          className="fixed inset-0 z-[9999] flex items-center justify-center bg-background/70 p-4 backdrop-blur-sm md:p-8"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          onClick={onClose}
        >
          <motion.div
            className="flex h-[min(760px,82vh)] w-[min(980px,92vw)] flex-col overflow-hidden rounded-lg border border-border bg-background shadow-2xl"
            initial={{ opacity: 0, scale: 0.98, y: 8 }}
            animate={{ opacity: 1, scale: 1, y: 0 }}
            exit={{ opacity: 0, scale: 0.98, y: 8 }}
            transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
            onClick={(event) => event.stopPropagation()}
          >
            <div className="flex h-11 shrink-0 items-center justify-between border-b border-border px-4">
              <div className="min-w-0 truncate text-sm font-medium text-foreground/80">
                {title}
              </div>
              <button
                type="button"
                onClick={onClose}
                className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                aria-label="Close details"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden p-4">
              {children ? (
                children
              ) : (
                <>
                  <div className="mb-4">
                    <div className="mb-1.5 text-[11px] font-mono uppercase tracking-widest text-muted-foreground/45">
                      {t('input')}
                    </div>
                    <pre className="max-h-[26vh] overflow-auto whitespace-pre-wrap break-words rounded-md border border-border/50 bg-muted/30 px-3 py-2.5 font-mono text-[12px] leading-relaxed text-muted-foreground/80">{inputText}</pre>
                  </div>

                  {outputText && (
                    <div>
                      <div className="mb-1.5 text-[11px] font-mono uppercase tracking-widest text-muted-foreground/45">
                        {t('output')}
                      </div>
                      <pre className={`max-h-[42vh] overflow-auto whitespace-pre-wrap break-words rounded-md border px-3 py-2.5 font-mono text-[12px] leading-relaxed ${
                        isError
                          ? 'border-destructive/25 bg-destructive/[0.04] text-destructive/80'
                          : 'border-border/50 bg-muted/30 text-muted-foreground/80'
                      }`}>{outputText}</pre>
                    </div>
                  )}
                </>
              )}
            </div>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>,
    document.body
  )
}
