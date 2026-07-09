import { useState } from 'react'
import { ChevronRight, ShieldCheck, ShieldEllipsis, ShieldX } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { AutoReviewStatus, AutoReviewStreamBlock } from '@/services/types'
import { cn } from '@/utils/cn'
import { AnimatedCollapse } from './AnimatedCollapse'

interface AutoReviewStatusRowProps {
  review?: AutoReviewStreamBlock
  className?: string
  detailClassName?: string
}

export function AutoReviewStatusRow({ review, className, detailClassName }: AutoReviewStatusRowProps) {
  const { t } = useTranslation('markdown')
  const [isOpen, setIsOpen] = useState(false)
  if (!review) return null

  const status = normalizeAutoReviewStatus(review.status)
  const reason = formatAutoReviewReason(t, review.reason)
  const detail = status === 'reviewing'
    ? t('autoReview.reviewingDetail')
    : status === 'allowed'
      ? reason || t('autoReview.allowedDetail')
      : reason || t('autoReview.deniedDetail')
  const tone = status === 'denied'
    ? 'text-orange-600 dark:text-orange-400'
    : status === 'allowed'
      ? 'text-muted-foreground/70'
      : 'text-muted-foreground/65'
  const Icon = status === 'reviewing' ? ShieldEllipsis : status === 'allowed' ? ShieldCheck : ShieldX

  return (
    <div className={cn('mt-1', className)}>
      <button
        type="button"
        onClick={() => setIsOpen((open) => !open)}
        aria-expanded={isOpen}
        className={cn('flex min-w-0 items-center gap-2 rounded-md text-left transition-colors hover:text-foreground', tone)}
      >
        <span className="grid h-4 w-4 shrink-0 place-items-center">
          <Icon className={cn('h-3.5 w-3.5', status === 'reviewing' && 'karsa-reviewing-shield')} />
        </span>
        <span className={cn('text-[13px] font-medium leading-6', status === 'reviewing' && 'karsa-running-text')}>
          {t(`autoReview.${status}`)}
        </span>
        <ChevronRight className={cn('h-3.5 w-3.5 shrink-0 text-muted-foreground/40 transition-transform', isOpen && 'rotate-90')} />
      </button>
      <AnimatedCollapse open={isOpen} innerClassName={cn('pt-0.5', detailClassName)}>
        <div className="max-w-2xl text-[13px] leading-5 text-muted-foreground/70">
          {detail}
        </div>
      </AnimatedCollapse>
    </div>
  )
}

function normalizeAutoReviewStatus(status: AutoReviewStatus): 'reviewing' | 'allowed' | 'denied' {
  if (status === 'allowed') return 'allowed'
  if (status === 'reviewing') return 'reviewing'
  return 'denied'
}

function formatAutoReviewReason(t: ReturnType<typeof useTranslation<'markdown'>>['t'], reason?: string) {
  if (!reason) return ''
  switch (reason) {
    case 'reviewer returned no response':
      return t('autoReview.emptyResponse')
    case 'reviewer returned an unreadable response':
      return t('autoReview.unreadableResponse')
    case 'reviewer returned an unknown decision':
      return t('autoReview.unknownDecision')
    case 'reviewer unavailable':
      return t('autoReview.unavailable')
    default:
      return reason
  }
}
