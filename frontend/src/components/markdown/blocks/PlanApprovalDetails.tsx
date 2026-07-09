import { Check, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import { MarkdownRenderer } from '../MarkdownRenderer'
import { pathBasename } from '@/utils/pathDisplay'

interface PlanApprovalDetailsProps {
  status?: string
  planFilePath?: string
  planContent?: string
}

export function PlanApprovalDetails({ status, planFilePath, planContent }: PlanApprovalDetailsProps) {
  const { t } = useTranslation('markdown')
  const approved = status === 'plan_approved' || status === 'approved'
  const rejected = status === 'plan_rejected' || status === 'rejected'
  const planFileName = pathBasename(planFilePath) || planFilePath

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-3">
        <span
          className={cn(
            'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg',
            approved && 'bg-emerald-500/10 text-emerald-600',
            rejected && 'bg-red-500/10 text-red-600',
            !approved && !rejected && 'bg-muted text-muted-foreground'
          )}
        >
          {rejected ? <X className="h-4 w-4" /> : <Check className="h-4 w-4" />}
        </span>
        <div className="min-w-0">
          <div
            className={cn(
              'text-[14px] font-semibold',
              approved && 'text-emerald-700/90',
              rejected && 'text-red-700/90',
              !approved && !rejected && 'text-foreground/80'
            )}
          >
            {approved ? t('planApproved') : rejected ? t('planRejected') : t('planApproval')}
          </div>
          {planFileName && (
            <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground/50">
              {planFileName}
            </div>
          )}
        </div>
      </div>

      {planContent ? (
        <MarkdownRenderer
          content={planContent}
          className="rounded-lg border border-border/40 bg-muted/[0.16] px-4 py-3 text-[13px] leading-relaxed"
        />
      ) : (
        <div className="rounded-lg border border-border/40 bg-muted/[0.16] px-4 py-3 text-[13px] text-muted-foreground/60">
          {t('planNoContent', { defaultValue: 'No plan content available.' })}
        </div>
      )}
    </div>
  )
}
