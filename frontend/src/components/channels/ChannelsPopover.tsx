import { useEffect, useState } from 'react'
import { motion, AnimatePresence, type Variants } from 'motion/react'
import { ArrowLeft, ChevronRight } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'
import { getIMReadiness } from '@/services/api'
import type { IMReadiness, IMReadinessState } from '@/services/api'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import { FeishuSetup } from './FeishuSetup'
import { WeChatSetup } from './WeChatSetup'
import { TelegramSetup } from './TelegramSetup'
import { ChannelLogo, type ChannelLogoId } from './ChannelLogo'

type ChannelsView = 'list' | 'feishu' | 'wechat' | 'telegram'

// Directional slide between the list and a detail view: going deeper (into a
// platform) slides left, backing out slides right. Kept short and small so it
// reads as a transition, not a flourish.
const viewVariants = {
  enter: (dir: number) => ({ opacity: 0, x: dir >= 0 ? 16 : -16 }),
  center: { opacity: 1, x: 0 },
  exit: (dir: number) => ({ opacity: 0, x: dir >= 0 ? -16 : 16 }),
}

// Gentle staggered fade-in for the platform rows when the list mounts.
const listContainer: Variants = {
  hidden: {},
  show: { transition: { staggerChildren: 0.04, delayChildren: 0.02 } },
}

const listItem: Variants = {
  hidden: { opacity: 0, y: 6 },
  show: { opacity: 1, y: 0, transition: { duration: 0.18, ease: [0.4, 0, 0.2, 1] } },
}

function readinessMeta(state?: IMReadinessState): { labelKey: string; badgeClass: string } {
  switch (state) {
    case 'ready':
      return { labelKey: 'channels.status.ready', badgeClass: 'border-emerald-500/15 bg-emerald-50 text-emerald-700' }
    case 'unpaired':
      return { labelKey: 'channels.status.unpaired', badgeClass: 'border-amber-500/20 bg-amber-50 text-amber-700' }
    case 'connecting':
      // Mid-handshake: a transport is actively trying to come up. Showing
      // "Not connected" here made the popover feel stuck; "Connecting…"
      // acknowledges the in-progress state.
      return { labelKey: 'channels.status.connecting', badgeClass: 'border-sky-500/20 bg-sky-50 text-sky-700' }
    case 'error':
      // Transport-level failure (e.g. Telegram API request failed). The detail
      // view already shows the reason; the popover needs to surface "Failed"
      // instead of masquerading as "Not connected".
      return { labelKey: 'channels.status.error', badgeClass: 'border-red-500/20 bg-red-50 text-red-700' }
    case 'none':
    default:
      return { labelKey: 'channels.status.none', badgeClass: 'border-border/50 bg-sidebar text-sidebar-foreground/55' }
  }
}

interface ChannelsPopoverProps {
  open: boolean
  onClose: () => void
  initialView?: ChannelsView
}

// ChannelsPopover is the small top-right panel that lists the chat platforms a
// phone can drive this machine through. Each live platform has a detail view
// for credentials, pairing, and allowlist management.
export function ChannelsPopover({ open, onClose, initialView = 'list' }: ChannelsPopoverProps) {
  const { t } = useTranslation('settings')
  const [view, setView] = useState<ChannelsView>(initialView)
  const [direction, setDirection] = useState(1)
  const [readiness, setReadiness] = useState<IMReadiness | undefined>(undefined)

  // navigate sets the slide direction (forward into a detail, back to the list)
  // before switching views, so the transition animates the right way.
  const navigate = (next: ChannelsView) => {
    setDirection(next === 'list' ? -1 : 1)
    setView(next)
  }

  // Reset to the requested entry view each time the popover opens.
  useEffect(() => {
    if (open) setView(initialView)
  }, [open, initialView])

  // Keep the platform-list readiness live without entering the detail view.
  useEffect(() => {
    if (!open) return
    getIMReadiness()
      .then(setReadiness)
      .catch(() => {
        /* keep default */
      })
    const disposeReadiness = EventsOn('im:readiness', (payload: IMReadiness) => {
      if (payload) setReadiness(payload)
    })
    return () => {
      disposeReadiness()
    }
  }, [open])

  const channelState = (id: 'feishu' | 'wechat' | 'telegram'): IMReadinessState => readiness?.channelStates?.[id] || 'none'

  return (
    <AnimatePresence>
      {open && (
        <>
          <div className="fixed inset-0 z-40" onClick={onClose} />
          <motion.div
            layout
            key="channels-popover"
            className={cn(
              'absolute right-4 top-[52px] z-50 overflow-hidden rounded-xl border border-border/40 bg-background shadow-xl',
              view === 'list' ? 'w-[360px]' : 'w-[min(500px,calc(100vw-32px))]',
            )}
            initial={{ opacity: 0, y: -8, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -8, scale: 0.98 }}
            transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1], layout: { duration: 0.22, ease: [0.4, 0, 0.2, 1] } }}
          >
            <AnimatePresence mode="wait" custom={direction} initial={false}>
              {view === 'list' ? (
                <motion.div
                  key="list"
                  custom={direction}
                  variants={viewVariants}
                  initial="enter"
                  animate="center"
                  exit="exit"
                  transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
                  className="p-4"
                >
                  <div className="px-1 pb-3">
                    <h2 className="text-sm font-semibold text-sidebar-foreground">{t('channels.title')}</h2>
                    <p className="mt-1 text-xs text-sidebar-foreground/50">{t('channels.subtitle')}</p>
                  </div>
                  <motion.div className="space-y-1.5" variants={listContainer} initial="hidden" animate="show">
                    {([
                      { id: 'feishu' as const },
                      { id: 'wechat' as const },
                      { id: 'telegram' as const },
                    ]).map(({ id }) => {
                      const state = channelState(id)
                      const meta = readinessMeta(state)
                      return (
                        <motion.button
                          key={id}
                          variants={listItem}
                          whileHover={{ scale: 1.012 }}
                          whileTap={{ scale: 0.985 }}
                          onClick={() => navigate(id)}
                          className="grid h-[64px] w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-xl border border-border/30 bg-background px-5 text-left transition-colors hover:border-border/55 hover:bg-sidebar-accent/20"
                        >
                          <span className="flex min-w-0 items-center gap-4">
                            <ChannelLogo id={id} className="h-7 w-7 shrink-0" />
                            <span className="truncate text-[15px] font-semibold leading-5 text-sidebar-foreground">{t(`channels.platforms.${id}`)}</span>
                          </span>
                          <span className="flex shrink-0 items-center gap-2.5">
                            <span className={cn('inline-flex h-7 min-w-[64px] items-center justify-center rounded-full border px-2.5 text-xs font-semibold leading-4', meta.badgeClass)}>
                              {t(meta.labelKey)}
                            </span>
                            <ChevronRight className="h-4 w-4 text-sidebar-foreground/35" />
                          </span>
                        </motion.button>
                      )
                    })}
                  </motion.div>
                </motion.div>
              ) : (
                <motion.div
                  key="detail"
                  custom={direction}
                  variants={viewVariants}
                  initial="enter"
                  animate="center"
                  exit="exit"
                  transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
                  className="flex max-h-[70vh] flex-col"
                >
                  <div className="flex items-center gap-2 border-b border-border/30 px-3 py-2.5">
                    <button
                      onClick={() => navigate('list')}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-sidebar-foreground/50 transition-colors hover:bg-sidebar-accent/40 hover:text-sidebar-foreground"
                      title={t('channels.back')}
                    >
                      <ArrowLeft className="h-4 w-4" />
                    </button>
                    <ChannelLogo id={view as ChannelLogoId} className="h-4 w-4" />
                    <span className="text-sm font-semibold text-sidebar-foreground">{t(`channels.platforms.${view}`)}</span>
                  </div>
                  <div className="min-h-0 flex-1 overflow-y-auto p-4">
                    {view === 'telegram' ? <TelegramSetup /> : view === 'wechat' ? <WeChatSetup /> : <FeishuSetup />}
                  </div>
                </motion.div>
              )}
            </AnimatePresence>
          </motion.div>
        </>
      )}
    </AnimatePresence>
  )
}
