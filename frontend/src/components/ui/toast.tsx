import { useEffect } from 'react'
import { motion, AnimatePresence } from 'framer-motion'
import { X, AlertCircle, CheckCircle, Info, AlertTriangle } from 'lucide-react'
import { cn } from '@/utils/cn'

export type ToastType = 'error' | 'success' | 'warning' | 'info'

export interface Toast {
  id: string
  message: string
  type: ToastType
  action?: {
    label: string
    onClick: () => void
  }
}

interface ToastItemProps {
  toast: Toast
  onRemove: (id: string) => void
}

const icons = {
  error: AlertCircle,
  success: CheckCircle,
  warning: AlertTriangle,
  info: Info,
}

// Background tints (no more left accent stripe): the whole card carries a
// subtle status hue, while the icon keeps the saturated color so the type
// stays unmistakable. The previous border-l-4 stripe read as a hard visual
// rail that fought with the rest of the UI. We use the opaque -50 swatches
// (not alpha overlays) so the tint is visible regardless of whatever the
// toast floats over — alpha tints like /[0.07] disappeared behind the
// titlebar gradient and made the card look unstyled.
const surfaceStyles = {
  error: 'bg-red-50',
  success: 'bg-emerald-50',
  warning: 'bg-amber-50',
  info: 'bg-blue-50',
}

const iconStyles = {
  error: 'text-destructive',
  success: 'text-emerald-600',
  warning: 'text-amber-600',
  info: 'text-blue-600',
}

function ToastItem({ toast, onRemove }: ToastItemProps) {
  const Icon = icons[toast.type]

  useEffect(() => {
    const timer = setTimeout(() => {
      onRemove(toast.id)
    }, 4000)
    return () => clearTimeout(timer)
  }, [toast.id, onRemove])

  return (
    <motion.div
      initial={{ opacity: 0, x: 100, scale: 0.95 }}
      animate={{ opacity: 1, x: 0, scale: 1 }}
      exit={{ opacity: 0, x: 100, scale: 0.95 }}
      transition={{ type: 'spring', damping: 25, stiffness: 300 }}
      className={cn(
        'flex items-center gap-3 px-4 py-3 rounded-xl border border-border/40 shadow-lg max-w-sm',
        surfaceStyles[toast.type]
      )}
    >
      <Icon className={cn('w-5 h-5 flex-shrink-0', iconStyles[toast.type])} />
      <p className="flex-1 text-sm font-medium text-foreground">{toast.message}</p>
      {toast.action ? (
        <div className="flex items-center gap-2">
          <button
            onClick={() => {
              toast.action?.onClick()
              onRemove(toast.id)
            }}
            className="px-3 py-1.5 text-xs font-medium bg-destructive text-white rounded-lg hover:bg-destructive/90 transition-colors"
          >
            {toast.action.label}
          </button>
          <button
            onClick={() => onRemove(toast.id)}
            className="p-1 hover:bg-black/5 rounded-lg transition-colors"
          >
            <X className="w-4 h-4 text-muted-foreground" />
          </button>
        </div>
      ) : (
        <button
          onClick={() => onRemove(toast.id)}
          className="p-1 hover:bg-black/5 rounded-lg transition-colors"
        >
          <X className="w-4 h-4 text-muted-foreground" />
        </button>
      )}
    </motion.div>
  )
}

interface ToastContainerProps {
  toasts: Toast[]
  onRemove: (id: string) => void
}

export function ToastContainer({ toasts, onRemove }: ToastContainerProps) {
  return (
    <div className="fixed top-4 right-4 z-[100] flex flex-col gap-2 pointer-events-none">
      <AnimatePresence mode="popLayout">
        {toasts.map((toast) => (
          <div key={toast.id} className="pointer-events-auto">
            <ToastItem toast={toast} onRemove={onRemove} />
          </div>
        ))}
      </AnimatePresence>
    </div>
  )
}
