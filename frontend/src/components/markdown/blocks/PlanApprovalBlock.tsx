import { useState, useEffect, useCallback } from 'react'
import { motion, AnimatePresence } from 'motion/react'
import { Check, X, ChevronRight, FileCheck2, Maximize2, Minimize2 } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'
import { MarkdownRenderer } from '../MarkdownRenderer'
import { Tooltip } from '@/components/ui/tooltip'
import { readLocalFile } from '@/services/api'
import { getPermissionTone } from '@/utils/permissionTone'
import { pathBasename } from '@/utils/pathDisplay'
import type { Components } from 'react-markdown'
import { createPortal } from 'react-dom'

interface PlanApprovalBlockProps {
  id: string
  planFilePath: string
  content?: string
  status: 'pending' | 'approved' | 'rejected' | 'cancelled'
  permissionProfile?: string
  onApprove?: (id: string) => void
  onReject?: (id: string) => void
  className?: string
}

export function PlanApprovalBlock({
  id,
  planFilePath,
  content,
  status,
  permissionProfile,
  onApprove,
  onReject,
  className,
}: PlanApprovalBlockProps) {
  const { t } = useTranslation('markdown')
  const isResolved = status === 'approved' || status === 'rejected' || status === 'cancelled'
  const [collapsed, setCollapsed] = useState(isResolved)
  const [planContent, setPlanContent] = useState<string | null>(content || null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [fullScreenOpen, setFullScreenOpen] = useState(false)
  const tone = getPermissionTone(permissionProfile)
  const planFileName = pathBasename(planFilePath) || planFilePath
  const previewComponents: Components = {
    h1: ({ children }) => <h1 className="mb-3 text-[20px] font-semibold leading-tight text-sidebar-foreground">{children}</h1>,
    h2: ({ children }) => <h2 className="mb-2 mt-4 text-[16px] font-semibold leading-snug text-sidebar-foreground">{children}</h2>,
    h3: ({ children }) => <h3 className="mb-1.5 mt-3 text-[14px] font-semibold leading-snug text-sidebar-foreground">{children}</h3>,
    p: ({ children }) => <p className="my-2 text-[13px] leading-6 text-sidebar-foreground/78">{children}</p>,
    ul: ({ children }) => <ul className="my-2 list-disc space-y-1 pl-5 text-[13px] leading-6 text-sidebar-foreground/78">{children}</ul>,
    ol: ({ children }) => <ol className="my-2 list-decimal space-y-1 pl-5 text-[13px] leading-6 text-sidebar-foreground/78">{children}</ol>,
    li: ({ children }) => <li className="pl-1">{children}</li>,
  }
  const fullScreenComponents: Components = {
    h1: ({ children }) => <h1 className="mb-5 text-[28px] font-semibold leading-tight text-sidebar-foreground">{children}</h1>,
    h2: ({ children }) => <h2 className="mb-3 mt-8 text-[21px] font-semibold leading-snug text-sidebar-foreground">{children}</h2>,
    h3: ({ children }) => <h3 className="mb-2 mt-6 text-[17px] font-semibold leading-snug text-sidebar-foreground">{children}</h3>,
    p: ({ children }) => <p className="my-3 text-[15px] leading-8 text-sidebar-foreground/80">{children}</p>,
    ul: ({ children }) => <ul className="my-3 list-disc space-y-1.5 pl-6 text-[15px] leading-8 text-sidebar-foreground/80">{children}</ul>,
    ol: ({ children }) => <ol className="my-3 list-decimal space-y-1.5 pl-6 text-[15px] leading-8 text-sidebar-foreground/80">{children}</ol>,
    li: ({ children }) => <li className="pl-1.5">{children}</li>,
  }
  const openFullScreen = () => {
    setFullScreenOpen(true)
  }
  const stopScrollPropagation = (event: React.UIEvent | React.WheelEvent | React.TouchEvent) => {
    event.stopPropagation()
  }

  const ensurePlanContent = useCallback(() => {
    if (planContent !== null || loading || error || !planFilePath) return
    setLoading(true)
    readLocalFile(planFilePath)
      .then((res) => {
        if (res.success && res.content) {
          setPlanContent(res.content)
        } else {
          setError(res.error || t('planReadError'))
        }
      })
      .catch((err) => setError(err.message || t('planReadError')))
      .finally(() => setLoading(false))
  }, [planContent, loading, error, planFilePath, t])

  useEffect(() => {
    if (isResolved) setCollapsed(true)
  }, [isResolved])

  useEffect(() => {
    if (content) {
      setPlanContent(content)
      setError(null)
    }
  }, [content])

  useEffect(() => {
    if (!collapsed) {
      ensurePlanContent()
    }
  }, [collapsed, ensurePlanContent])

  useEffect(() => {
    if (!fullScreenOpen) return
    ensurePlanContent()

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setFullScreenOpen(false)
    }

    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    document.addEventListener('keydown', handleKeyDown)

    return () => {
      document.body.style.overflow = previousOverflow
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [fullScreenOpen, ensurePlanContent])

  return (
    <motion.div
      initial={{ opacity: 0, y: -6 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.25, ease: [0.4, 0, 0.2, 1] }}
      className={cn(
        'my-3 overflow-hidden rounded-lg border border-border/45 bg-muted/[0.18] text-card-foreground',
        status === 'approved' && 'border-emerald-500/20 bg-emerald-500/[0.025]',
        status === 'rejected' && 'border-red-500/20 bg-red-500/[0.025]',
        status === 'pending' && tone.border,
        className
      )}
    >
      <div className="group flex w-full items-center gap-2 px-4 py-3 transition-colors hover:bg-sidebar-accent/20">
        <button
          onClick={() => setCollapsed(!collapsed)}
          className="flex min-w-0 flex-1 items-center gap-3 text-left"
        >
          <div className={cn(
            'flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg',
            status === 'approved' && 'bg-emerald-500/10',
            status === 'rejected' && 'bg-red-500/10',
            status === 'pending' && tone.bgSoft,
          )}>
            {status === 'approved' && <Check className="w-4 h-4 text-emerald-600/80" />}
            {status === 'rejected' && <X className="w-4 h-4 text-red-600/80" />}
            {status === 'pending' && <FileCheck2 className={cn("w-4 h-4", tone.icon)} />}
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span className={cn(
                'text-[13px] font-semibold',
                status === 'approved' && 'text-emerald-700/80',
                status === 'rejected' && 'text-red-700/80',
                status === 'pending' && tone.text,
              )}>
                {status === 'approved' && t('planApproved')}
                {status === 'rejected' && t('planRejected')}
                {status === 'pending' && t('planApprovalTitle', { defaultValue: 'Approve implementation plan?' })}
              </span>
              {status === 'pending' && (
                <span className={cn('rounded-md px-1.5 py-0.5 text-[11px] font-medium', tone.bgSoft, tone.actionText)}>
                  Plan
                </span>
              )}
            </div>
            <div className="mt-0.5 truncate text-[11px] font-mono text-muted-foreground/50">
              {planFileName}
            </div>
          </div>
        </button>
        <Tooltip content={t('planFullScreen', { defaultValue: '全屏查看计划' })} position="top" containerClassName="flex-shrink-0">
          <button
            onClick={openFullScreen}
            className={cn(
              "flex h-7 items-center gap-1.5 rounded-md px-2 text-[11px] font-medium transition-colors",
              "text-muted-foreground/55",
              "hover:bg-slate-500/10 hover:text-slate-600/80"
            )}
            aria-label={t('planFullScreen', { defaultValue: '全屏查看计划' })}
          >
            <Maximize2 className="h-3.5 w-3.5" />
            <span>{t('planFullScreenShort', { defaultValue: '全屏查看' })}</span>
          </button>
        </Tooltip>
        <button
          onClick={() => setCollapsed(!collapsed)}
          className="flex h-7 w-7 flex-shrink-0 items-center justify-center rounded-md text-muted-foreground/35 transition-colors hover:bg-background/70 hover:text-muted-foreground/60"
          aria-label={collapsed ? t('expand', { defaultValue: '展开' }) : t('collapse', { defaultValue: '折叠' })}
        >
          <ChevronRight className={cn(
            'h-4 w-4 transition-transform duration-200',
            !collapsed && 'rotate-90'
          )} />
        </button>
      </div>

      <AnimatePresence initial={false}>
        {!collapsed && (
          <motion.div
            key="content"
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
            className="overflow-hidden"
          >
            <div className="border-t border-border/35 px-4 pb-3 pt-3">
              {loading && (
                <div className="rounded-lg border border-border/25 bg-muted/15 py-6 text-center text-[12px] text-muted-foreground/50">
                  {t('planLoading')}
                </div>
              )}
              {error && (
                <div className="py-2 px-3 rounded-lg bg-red-500/5 border border-red-500/10 text-[12px] text-red-600/70">
                  {error}
                </div>
              )}
              {planContent && (
                <MarkdownRenderer
                  content={planContent}
                  className="max-h-[360px] overflow-y-auto overscroll-contain px-3 py-2 text-[13px] leading-relaxed"
                  components={previewComponents}
                  onWheel={stopScrollPropagation}
                  onTouchMove={stopScrollPropagation}
                  onScroll={stopScrollPropagation}
                />
              )}
            </div>

            {status === 'pending' && (
              <div className={cn("flex items-center justify-between gap-3 border-t px-4 py-3", tone.borderSubtle, tone.bg)}>
                <span className="text-[11px] text-muted-foreground/50">
                  {t('planApprovalTitle', { defaultValue: 'Approve implementation plan?' })}
                </span>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => onReject?.(id)}
                    className="h-8 rounded-lg px-3 text-[12px] font-medium text-sidebar-foreground/50 transition-colors hover:bg-background/70 hover:text-destructive active:scale-[0.98]"
                  >
                    {t('planReject')}
                  </button>
                  <button
                    onClick={() => onApprove?.(id)}
                    className={cn("h-8 rounded-lg px-4 text-[12px] font-semibold text-white shadow-sm transition-all duration-150 hover:shadow-md active:scale-[0.98]", tone.bgAction, tone.shadow)}
                  >
                    {t('planApprove')}
                  </button>
                </div>
              </div>
            )}
          </motion.div>
        )}
      </AnimatePresence>

      {typeof document !== 'undefined'
        ? createPortal(
          <AnimatePresence>
            {fullScreenOpen && (
              <>
                <motion.div
                  className="fixed inset-0 z-[9998] bg-background/72 backdrop-blur-xl"
                  initial={{ opacity: 0 }}
                  animate={{ opacity: 1 }}
                  exit={{ opacity: 0 }}
                  transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
                />
                <motion.div
                  className="fixed inset-x-0 bottom-0 top-12 z-[9999] flex flex-col overflow-hidden rounded-t-2xl border-t border-border/45 bg-background/96 shadow-2xl shadow-black/10 backdrop-blur-xl"
                  initial={{ opacity: 0, y: 10 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: 10 }}
                  transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
                >
                  <div className="flex h-14 flex-shrink-0 items-center justify-between border-b border-border/45 bg-background/92 px-5 backdrop-blur">
                    <div className="flex min-w-0 items-center gap-3">
                      <div className={cn("flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg", tone.bgSoft)}>
                        <FileCheck2 className={cn("h-4 w-4", tone.icon)} />
                      </div>
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="text-[14px] font-semibold text-sidebar-foreground">
                            {status === 'approved' && t('planApproved')}
                            {status === 'rejected' && t('planRejected')}
                            {status === 'pending' && t('planApprovalTitle', { defaultValue: 'Approve implementation plan?' })}
                          </span>
                          {status === 'pending' && (
                            <span className={cn('rounded-md px-1.5 py-0.5 text-[11px] font-medium', tone.bgSoft, tone.actionText)}>
                              Plan
                            </span>
                          )}
                        </div>
                        <div className="truncate text-[11px] font-mono text-muted-foreground/50">
                          {planFileName}
                        </div>
                      </div>
                    </div>
                    <button
                      onClick={() => setFullScreenOpen(false)}
                      className="flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-[12px] font-medium text-muted-foreground/55 transition-colors hover:bg-sidebar-accent/60 hover:text-sidebar-foreground"
                      aria-label={t('close', { defaultValue: '关闭' })}
                    >
                      <Minimize2 className="h-4 w-4" />
                      <span>{t('close', { defaultValue: '关闭' })}</span>
                    </button>
                  </div>

                  <div className="min-h-0 flex-1 overflow-y-auto">
                    <div className="mx-auto w-full max-w-5xl px-6 py-8">
                      {loading && (
                        <div className="rounded-xl border border-border/30 bg-muted/15 py-12 text-center text-[13px] text-muted-foreground/55">
                          {t('planLoading')}
                        </div>
                      )}
                      {error && (
                        <div className="rounded-xl border border-red-500/10 bg-red-500/5 px-4 py-3 text-[13px] text-red-600/70">
                          {error}
                        </div>
                      )}
                      {planContent && (
                        <MarkdownRenderer
                          content={planContent}
                          className="rounded-lg border border-border/30 bg-muted/[0.18] px-8 py-7"
                          components={fullScreenComponents}
                        />
                      )}
                    </div>
                  </div>

                  {status === 'pending' && (
                    <div className={cn("flex h-16 flex-shrink-0 items-center justify-between border-t px-5", tone.borderSubtle, tone.bg)}>
                      <span className="text-[12px] text-muted-foreground/55">
                        {t('planApprovalTitle', { defaultValue: 'Approve implementation plan?' })}
                      </span>
                      <div className="flex items-center gap-2">
                        <button
                          onClick={() => {
                            setFullScreenOpen(false)
                            onReject?.(id)
                          }}
                          className="h-9 rounded-lg px-4 text-[13px] font-medium text-sidebar-foreground/55 transition-colors hover:bg-background/70 hover:text-destructive active:scale-[0.98]"
                        >
                          {t('planReject')}
                        </button>
                        <button
                          onClick={() => {
                            setFullScreenOpen(false)
                            onApprove?.(id)
                          }}
                          className={cn("h-9 rounded-lg px-5 text-[13px] font-semibold text-white shadow-sm transition-all duration-150 hover:shadow-md active:scale-[0.98]", tone.bgAction, tone.shadow)}
                        >
                          {t('planApprove')}
                        </button>
                      </div>
                    </div>
                  )}
                </motion.div>
              </>
            )}
          </AnimatePresence>,
          document.body
        )
        : null}
    </motion.div>
  )
}
