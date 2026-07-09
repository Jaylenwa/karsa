import { useRef, useState, useEffect, useCallback, useMemo } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence } from 'motion/react'
import { Shield, ShieldAlert, ShieldCheck, ChevronDown, Check } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'
import { GetSessionPermissionProfile, SetSessionPermissionProfile } from '@/wailsjs/go/app/App'
import { getConfig } from '@/services/api'
import { getFloatingMenuPosition } from '@/utils/floatingMenuPosition'
import { AnimatedFloatingMenu } from './AnimatedFloatingMenu'

const profileIcons: Record<string, React.ElementType> = {
  default: Shield,
  autoReview: ShieldCheck,
  fullAccess: ShieldAlert,
}

const profileColors: Record<string, string> = {
  default: 'text-slate-500',
  autoReview: 'text-blue-500',
  fullAccess: 'text-red-500',
}

const permissionProfiles = [
  { value: 'default', labelKey: 'permissionProfile.default', descKey: 'permissionProfile.defaultDesc' },
  { value: 'autoReview', labelKey: 'permissionProfile.autoReview', descKey: 'permissionProfile.autoReviewDesc' },
  { value: 'fullAccess', labelKey: 'permissionProfile.fullAccess', descKey: 'permissionProfile.fullAccessDesc' },
]

interface PermissionProfileSelectorProps {
  chatId?: string
  disabled?: boolean
  onProfileChange?: (profile: string) => void
  pendingProfile?: string | null
  // When set, the dropdown only offers these profiles and any out-of-list value
  // (e.g. "default") resolves to the first allowed one. Used by IM/phone-control
  // chats, which must never run on the popup-prone "default" profile.
  allowedProfiles?: string[]
}

export function PermissionProfileSelector({ chatId, disabled, onProfileChange, pendingProfile, allowedProfiles }: PermissionProfileSelectorProps) {
  const { t } = useTranslation('chat')
  const visibleProfiles = useMemo(
    () => (allowedProfiles ? permissionProfiles.filter((p) => allowedProfiles.includes(p.value)) : permissionProfiles),
    [allowedProfiles],
  )
  const fallbackProfile = visibleProfiles[0]?.value ?? 'default'
  const resolveProfile = useCallback(
    (value: string | null | undefined): string => {
      const normalized = value || ''
      return visibleProfiles.some((p) => p.value === normalized) ? normalized : fallbackProfile
    },
    [visibleProfiles, fallbackProfile],
  )
  const [profile, setProfile] = useState(fallbackProfile)
  const [isOpen, setIsOpen] = useState(false)
  const [hoveredProfile, setHoveredProfile] = useState<string | null>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const buttonRef = useRef<HTMLButtonElement>(null)
  const hoverTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const itemRefs = useRef<Record<string, HTMLButtonElement | null>>({})
  // Stash the pending profile so we can use it when chatId first appears
  const stashedPendingRef = useRef<string | null>(null)

  const clearHoverTimer = useCallback(() => {
    if (hoverTimerRef.current) {
      clearTimeout(hoverTimerRef.current)
      hoverTimerRef.current = null
    }
  }, [])

  const handleItemHover = useCallback((value: string) => {
    clearHoverTimer()
    hoverTimerRef.current = setTimeout(() => {
      setHoveredProfile(value)
    }, 800)
  }, [clearHoverTimer])

  const handleItemLeave = useCallback(() => {
    clearHoverTimer()
    setHoveredProfile(null)
  }, [clearHoverTimer])

  // Keep the stash up to date whenever pendingProfile changes
  useEffect(() => {
    if (pendingProfile) {
      const resolved = resolveProfile(pendingProfile)
      setProfile(resolved)
      stashedPendingRef.current = resolved
    }
  }, [pendingProfile, resolveProfile])

  useEffect(() => {
    let cancelled = false
    const applyProfile = (nextProfile: string | null | undefined) => {
      if (cancelled) return
      const resolved = resolveProfile(nextProfile)
      setProfile(resolved)
      onProfileChange?.(resolved)
    }
    if (chatId) {
      const stashed = stashedPendingRef.current
      if (stashed) {
        stashedPendingRef.current = null
        const resolved = resolveProfile(stashed)
        applyProfile(resolved)
        SetSessionPermissionProfile(chatId, resolved).catch(() => {})
        return () => {
          cancelled = true
        }
      }
      GetSessionPermissionProfile(chatId).then(applyProfile).catch(() => applyProfile('default'))
      return () => {
        cancelled = true
      }
    }

    stashedPendingRef.current = null
    getConfig()
      .then((config) => applyProfile(config?.permissionProfile))
      .catch(() => applyProfile('default'))
    return () => {
      cancelled = true
    }
  }, [chatId, onProfileChange, resolveProfile])

  useEffect(() => {
    if (!isOpen) {
      setHoveredProfile(null)
      clearHoverTimer()
      return
    }
    const handleClickOutside = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node) &&
          buttonRef.current && !buttonRef.current.contains(e.target as Node)) {
        setIsOpen(false)
        setHoveredProfile(null)
        clearHoverTimer()
      }
    }
    document.addEventListener('mousedown', handleClickOutside)
    return () => document.removeEventListener('mousedown', handleClickOutside)
  }, [isOpen, clearHoverTimer])

  const handleSelect = async (value: string) => {
    setIsOpen(false)
    setHoveredProfile(null)
    clearHoverTimer()
    setProfile(value)
    onProfileChange?.(value)
    if (chatId) {
      try {
        await SetSessionPermissionProfile(chatId, value)
      } catch { /* ignore */ }
    }
  }

  const currentLabel = t(permissionProfiles.find(p => p.value === profile)?.labelKey || 'permissionProfile.default')

  const CurrentIcon = profileIcons[profile] || ShieldAlert
  const profileColor = profileColors[profile] || ''

  return (
    <div className='relative'>
      <button
        ref={buttonRef}
        type='button'
        onClick={() => { if (!disabled) setIsOpen(!isOpen) }}
        className={cn(
          'h-8 px-2.5 rounded-lg inline-flex items-center gap-1.5 text-xs font-medium transition-colors',
          disabled
            ? `${profileColor || 'text-muted-foreground'} opacity-50 cursor-not-allowed`
            : profileColor
              ? `${profileColor} hover:bg-muted/50`
              : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
        )}
      >
        <CurrentIcon className='w-3.5 h-3.5' />
        <span className='max-w-[100px] truncate'>{currentLabel}</span>
        {!disabled && (
          <ChevronDown className={cn('w-3 h-3 transition-transform duration-200', isOpen && 'rotate-180')} />
        )}
      </button>
      {typeof document !== 'undefined' && createPortal(
        <AnimatePresence>
          {isOpen && !disabled && (
            <AnimatedFloatingMenu
              ref={menuRef}
              className='fixed z-50 w-fit min-w-[132px] rounded-[11px] border border-[#ececec] bg-white px-[8px] py-[8px] shadow-[0_3px_11px_rgba(0,0,0,0.12)]'
              style={getFloatingMenuPosition(buttonRef.current, {
                estimatedHeight: 112,
                estimatedWidth: 132,
              })}
            >
              {visibleProfiles.map((pm) => {
                const ItemIcon = profileIcons[pm.value] || ShieldAlert
                const itemColor = profileColors[pm.value] || ''
                return (
                  <button
                    key={pm.value}
                    ref={(el) => { itemRefs.current[pm.value] = el }}
                    onClick={() => handleSelect(pm.value)}
                    onMouseEnter={() => handleItemHover(pm.value)}
                    onMouseLeave={handleItemLeave}
                    className={cn(
                      'flex h-[32px] min-w-full items-center gap-[8px] overflow-visible rounded-md px-[6px] text-left text-[13px] font-normal leading-[18px] transition-colors',
                      'text-[#202020] hover:bg-[#f7f7f7]'
                    )}
                  >
                    <ItemIcon className={cn('h-[16px] w-[16px] shrink-0', itemColor || 'text-[#6c6c6c]')} strokeWidth={1.9} />
                    <span className='whitespace-nowrap leading-[18px]'>{t(pm.labelKey)}</span>
                    {pm.value === profile && <Check className='ml-[10px] h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />}
                  </button>
                )
              })}
              {hoveredProfile && itemRefs.current[hoveredProfile] && createPortal(
                <ProfileTooltip
                  anchorEl={itemRefs.current[hoveredProfile]!}
                  text={t(permissionProfiles.find(p => p.value === hoveredProfile)!.descKey)}
                />,
                document.body
              )}
            </AnimatedFloatingMenu>
          )}
        </AnimatePresence>,
        document.body
      )}
    </div>
  )
}

function ProfileTooltip({ anchorEl, text }: { anchorEl: HTMLElement; text: string }) {
  const [style, setStyle] = useState<React.CSSProperties>({})

  useEffect(() => {
    const rect = anchorEl.getBoundingClientRect()
    setStyle({
      position: 'fixed',
      top: rect.top,
      left: rect.right + 8,
      zIndex: 9999,
    })
  }, [anchorEl])

  return (
    <div
      style={style}
      className={cn(
        'max-w-56 rounded-[11px] border border-[#ececec] bg-white px-[12px] py-[9px]',
        'text-[12px] leading-[17px] text-[#6c6c6c] shadow-[0_3px_11px_rgba(0,0,0,0.12)]',
        'animate-in fade-in-0 zoom-in-95 duration-150'
      )}
    >
      {text}
    </div>
  )
}
