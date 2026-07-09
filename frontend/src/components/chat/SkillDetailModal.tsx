import { useState, useEffect } from 'react'
import { Download, PackageCheck, Share2, Sparkles, Trash2, X } from 'lucide-react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { SkillDefinition } from '@/services/types'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'

interface SkillDetailModalProps {
  skill: SkillDefinition
  onClose: () => void
  isInstalled?: boolean
  isShared?: boolean
  onUninstall?: (skillName: string) => void
  onToggleEnabled?: (skillName: string, enabled: boolean) => void | Promise<void>
}

export function SkillDetailModal({ skill, onClose, isInstalled = false, isShared = false, onUninstall, onToggleEnabled }: SkillDetailModalProps) {
  const { t } = useTranslation('skills')
  const [closing, setClosing] = useState(false)
  const [enabled, setEnabled] = useState(skill.enabled)

  const handleToggleEnabled = async () => {
    const next = !enabled
    setEnabled(next)
    try {
      await onToggleEnabled?.(skill.name, next)
    } catch (error) {
      console.error('Failed to toggle skill:', error)
      setEnabled(!next)
    }
  }

  useEffect(() => {
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') handleClose()
    }
    document.addEventListener('keydown', handleEsc)
    return () => document.removeEventListener('keydown', handleEsc)
  }, [])

  const handleClose = () => {
    setClosing(true)
    setTimeout(onClose, 200)
  }

  const handleUninstall = () => {
    if (onUninstall) {
      onUninstall(skill.name)
    }
    handleClose()
  }

  return (
    <div
      className={cn(
        'fixed inset-0 z-50 flex items-center justify-center bg-black/35 p-4 backdrop-blur-sm transition-opacity duration-200',
        closing ? 'opacity-0' : 'animate-in fade-in duration-300'
      )}
      onClick={handleClose}
    >
      <div
        className={cn(
          'flex max-h-[88vh] w-full max-w-3xl flex-col',
          closing
            ? 'animate-out zoom-out-95 fade-out slide-out-to-bottom-2 duration-200'
            : 'animate-in zoom-in-95 fade-in slide-in-from-bottom-2 duration-300'
        )}
        onClick={(e) => e.stopPropagation()}
      >
        <div className='flex flex-1 flex-col overflow-hidden rounded-2xl border border-border/50 bg-background shadow-2xl'>
          <div className='border-b border-border/35 px-5 py-4 lg:px-6'>
            <div className='flex items-start gap-3.5'>
              <div className={cn(
                'flex h-11 w-11 flex-shrink-0 items-center justify-center rounded-lg border',
                isInstalled
                  ? 'border-blue-500/15 bg-blue-500/[0.06] text-blue-600/75'
                  : isShared
                    ? 'border-emerald-500/15 bg-emerald-500/[0.06] text-emerald-600/75'
                  : 'border-border/40 bg-muted/40 text-sidebar-foreground/55'
              )}>
                {isInstalled
                  ? <PackageCheck className='h-5 w-5' />
                  : isShared
                    ? <Share2 className='h-5 w-5' />
                  : <Sparkles className='h-5 w-5' />
                }
              </div>
              <div className='min-w-0 flex-1'>
                <div className='mb-1.5 flex min-w-0 flex-wrap items-center gap-2'>
                  <h2 className='min-w-0 truncate text-lg font-semibold leading-6 text-sidebar-foreground'>{skill.name}</h2>
	                  {isInstalled && (
	                    <span className='flex shrink-0 items-center gap-1 rounded-md bg-blue-500/10 px-1.5 py-0.5 text-[11px] font-medium text-blue-600/75'>
	                      <PackageCheck className='h-3 w-3' />
	                      {t('installed')}
	                    </span>
	                  )}
                  {isShared && (
                    <span className='flex shrink-0 items-center gap-1 rounded-md bg-emerald-500/10 px-1.5 py-0.5 text-[11px] font-medium text-emerald-600/75'>
                      <Share2 className='h-3 w-3' />
                      {t('shared')}
                    </span>
                  )}
                </div>
                <p className='text-sm leading-5 text-sidebar-foreground/58'>{skill.description}</p>
                {skill.argument_hint && (
                  <div className='mt-3 inline-flex max-w-full rounded-md border border-border/40 bg-muted/35 px-2.5 py-1 text-[12px] font-medium text-sidebar-foreground/55'>
                    <span className='truncate'>{skill.argument_hint}</span>
                  </div>
                )}
              </div>
              <button
                onClick={handleClose}
                className='flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg text-sidebar-foreground/45 transition-colors hover:bg-sidebar-accent/70 hover:text-sidebar-foreground'
              >
                <X className='h-4 w-4' />
              </button>
            </div>
          </div>

          <div className='min-h-0 flex-1 overflow-y-auto px-5 py-5 lg:px-6'>
            <div className='rounded-xl border border-border/40 bg-sidebar-accent/[0.16] px-4 py-4 lg:px-5'>
              {skill.content && (
                <div className='prose prose-sm max-w-none prose-headings:text-sidebar-foreground prose-h1:text-lg prose-h1:font-semibold prose-h2:text-base prose-h2:font-medium prose-h3:text-sm prose-h3:font-medium prose-p:text-sidebar-foreground/70 prose-ul:text-sidebar-foreground/70 prose-ol:text-sidebar-foreground/70 prose-code:text-sidebar-foreground prose-pre:bg-muted prose-blockquote:border-l-border prose-a:text-blue-600 prose-hr:border-border/40'>
                  <ReactMarkdown remarkPlugins={[remarkGfm]}>
                    {skill.content}
                  </ReactMarkdown>
                </div>
              )}
            </div>
          </div>

          <div className='border-t border-border/35 px-5 py-3 lg:px-6'>
            <div className='flex items-center justify-between gap-3'>
              <div className='flex min-w-0 items-center gap-3'>
                <button
                  type='button'
                  role='switch'
                  aria-checked={enabled}
                  aria-label={enabled ? t('disableSkill') : t('enableSkill')}
                  onClick={handleToggleEnabled}
                  className={cn(
                    'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors duration-200',
                    enabled ? 'bg-blue-500/80' : 'bg-muted-foreground/30'
                  )}
                >
                  <span
                    className={cn(
                      'inline-block h-4 w-4 transform rounded-full bg-white shadow-sm transition-transform duration-200',
                      enabled ? 'translate-x-[18px]' : 'translate-x-0.5'
                    )}
                  />
                </button>
                <span className='text-[12px] text-sidebar-foreground/45'>
                  {enabled ? t('enabled') : t('disabled')}
                </span>
              </div>
              {skill.loaded_from !== 'bundled' && !isShared && (
                <div className='flex shrink-0 items-center gap-2'>
                  {isInstalled ? (
                    <button
                      onClick={handleUninstall}
                      className='flex h-8 items-center gap-2 rounded-lg px-3 text-sm font-medium text-red-500 transition-colors hover:bg-red-500/10'
                    >
                      <Trash2 className='h-4 w-4' />
                      {t('uninstall')}
                    </button>
                  ) : (
                    <button className='flex h-8 items-center gap-2 rounded-lg bg-sidebar-accent/70 px-3 text-sm font-medium text-sidebar-foreground/70 transition-colors hover:bg-sidebar-accent hover:text-sidebar-foreground'>
                      <Download className='h-4 w-4' />
                      {t('install')}
                    </button>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
