import { useState } from 'react'
import { motion, AnimatePresence } from 'motion/react'
import { ShieldCheck, Check, X, ChevronRight } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'
import { getPermissionTone } from '@/utils/permissionTone'
import { pathBasename } from '@/utils/pathDisplay'

interface ApprovalBlockProps {
  toolUseId: string
  toolName: string
  args: Record<string, unknown>
  reason: string
  status: 'pending' | 'approved' | 'denied'
  rulePattern?: string
  permissionSource?: string
  permissionProfile?: string
  onResolve: (toolUseId: string, decision: 'allow' | 'allow_session' | 'deny') => void
  className?: string
}

export function ApprovalBlock({
  toolUseId,
  toolName,
  args,
  reason,
  status,
  rulePattern,
  permissionSource,
  permissionProfile,
  onResolve,
  className,
}: ApprovalBlockProps) {
  const { t } = useTranslation('markdown')
  const [isExpanded, setIsExpanded] = useState(false)
  const isPending = status === 'pending'
  const tone = getPermissionTone(permissionProfile)
  const title = permissionSource === 'workspace_boundary'
    ? t('approvalOutsideWorkspaceTitle', { defaultValue: 'Allow tool outside workspace?' })
    : t('approvalTitle', { defaultValue: 'Approval Required' })

  const filePath = (args.file_path || args.filePath) as string | undefined
  const command = (args.command) as string | undefined
  const label = filePath
    ? pathBasename(filePath)
    : command
      ? command.length > 60 ? command.slice(0, 60) + '…' : command
      : null

  if (!isPending) {
    return (
      <div className={cn("my-1.5 flex items-center gap-2 py-1", className)}>
        {status === 'approved' ? (
          <>
            <Check className="w-4 h-4 text-emerald-500/70 flex-shrink-0" />
            <span className="text-[13px] font-mono tracking-tight text-emerald-600/60">
              {toolName}
            </span>
            {label && (
              <span className="text-[12px] font-mono truncate text-emerald-500/40">
                {label}
              </span>
            )}
          </>
        ) : (
          <>
            <X className="w-4 h-4 text-destructive/60 flex-shrink-0" />
            <span className="text-[13px] font-mono tracking-tight text-destructive/60">
              {toolName}
            </span>
            {label && (
              <span className="text-[12px] font-mono truncate text-destructive/40">
                {label}
              </span>
            )}
          </>
        )}
      </div>
    )
  }

  return (
    <motion.div
      initial={{ opacity: 0, y: -6 }}
      animate={{ 
        opacity: 1, 
        y: 0,
        borderColor: [
          tone.pulseBorder[0],
          tone.pulseBorder[1],
          tone.pulseBorder[2],
        ],
        boxShadow: [
          tone.pulseShadow[0],
          tone.pulseShadow[1],
          tone.pulseShadow[2],
        ]
      }}
      exit={{ opacity: 0, y: -4 }}
      transition={{ 
        duration: 0.25, 
        ease: [0.4, 0, 0.2, 1],
        borderColor: {
          duration: 2,
          repeat: Infinity,
          ease: "easeInOut"
        },
        boxShadow: {
          duration: 2,
          repeat: Infinity,
          ease: "easeInOut"
        }
      }}
      className={cn(
        "my-3 overflow-hidden rounded-lg border border-border/45 bg-muted/[0.18] text-card-foreground",
        tone.border,
        className
      )}
    >
      {/* Header */}
      <div className={cn("flex items-start gap-3 px-4 py-3 border-b", tone.borderSubtle)}>
        <div className={cn("mt-0.5 w-8 h-8 rounded-lg flex items-center justify-center flex-shrink-0", tone.bgSoft)}>
          <ShieldCheck className={cn("w-4 h-4", tone.icon)} />
        </div>
        <div className="flex-1 min-w-0">
          <div className="flex items-center gap-2 min-w-0">
            <span className="text-[15px] font-semibold text-sidebar-foreground">
              {title}
            </span>
            <span className={cn("inline-flex items-center rounded-md px-1.5 py-0.5 text-[11px] font-medium", tone.bgSoft, tone.actionText)}>
              {toolName}
            </span>
          </div>
          {label && (
            <div className="mt-1 text-[12px] font-mono text-muted-foreground/55 truncate">
              {label}
            </div>
          )}
        </div>
      </div>

      {/* Main content - Rule Pattern (重点!) */}
      {rulePattern && (
        <div className="px-4 py-3">
          <div className="text-[11px] font-medium text-sidebar-foreground/45 mb-1.5">{t('approvalRule')}</div>
          <code className="text-[12px] font-mono text-sidebar-foreground/75 bg-muted/35 block px-3 py-2.5 rounded-lg border border-border/20 break-all leading-relaxed">
            {rulePattern}
          </code>
        </div>
      )}

      {/* Reason (optional) */}
      {reason && (
        <div className="px-4 pb-3">
          <p className="text-xs text-sidebar-foreground/50 leading-relaxed">
            {reason}
          </p>
        </div>
      )}

      {/* Expandable details - Args */}
      <div className="px-4 pb-3">
        <button
          onClick={() => setIsExpanded(!isExpanded)}
          className="flex items-center gap-1.5 text-[11px] font-medium text-sidebar-foreground/45 hover:text-sidebar-foreground/70 transition-colors"
        >
          <ChevronRight className={cn("w-3.5 h-3.5 transition-transform duration-200", isExpanded && "rotate-90")} />
          {t('approvalDetails', { defaultValue: 'Show arguments' })}
        </button>
        <AnimatePresence>
          {isExpanded && (
            <motion.div
              initial={{ height: 0, opacity: 0 }}
              animate={{ height: 'auto', opacity: 1 }}
              exit={{ height: 0, opacity: 0 }}
              transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
              className="overflow-hidden"
            >
              <div className="mt-2">
                <pre className="text-[12px] font-mono text-sidebar-foreground/70 leading-relaxed overflow-x-auto whitespace-pre-wrap break-all bg-muted/35 rounded-lg px-3 py-2.5 border border-border/20 max-h-36 overflow-y-auto">
                  {JSON.stringify(args, null, 2)}
                </pre>
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>

      {/* Actions */}
      <div className={cn("flex items-center gap-2 px-4 py-3 border-t", tone.borderSubtle, tone.bg)}>
        <button
          onClick={() => onResolve(toolUseId, 'allow')}
          className={cn(
            "flex-1 h-9 px-4 text-[13px] font-semibold rounded-lg transition-all duration-200",
            tone.bgAction,
            tone.shadow,
            "text-white hover:scale-[1.01]",
            "active:scale-[0.98]"
          )}
        >
          {t('approvalAllow', { defaultValue: 'Allow once' })}
        </button>
        <button
          onClick={() => onResolve(toolUseId, 'allow_session')}
          className={cn(
            "flex-1 h-9 px-4 text-[13px] font-medium rounded-lg transition-all duration-200 border",
            "bg-background hover:scale-[1.01]",
            tone.actionText,
            tone.border,
            tone.bgActionSoft,
            "active:scale-[0.98]"
          )}
        >
          {t('approvalAllowSession', { defaultValue: 'Allow session' })}
        </button>
        <button
          onClick={() => onResolve(toolUseId, 'deny')}
          className={cn(
            "h-9 px-3 text-[13px] font-medium rounded-lg transition-all duration-200",
            "text-sidebar-foreground/50 hover:text-destructive hover:bg-destructive/10",
            "active:scale-[0.98]"
          )}
        >
          {t('approvalDeny', { defaultValue: 'Deny' })}
        </button>
      </div>
    </motion.div>
  )
}
