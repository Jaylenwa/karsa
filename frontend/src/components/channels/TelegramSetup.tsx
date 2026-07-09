import { useEffect, useState } from 'react'
import { Copy, Eye, EyeOff, KeyRound, RefreshCw, Smartphone, Trash2, Unlink } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useToast } from '@/contexts/ToastContext'
import { useTranslation } from 'react-i18next'
import {
  generateIMPairingCode,
  getTelegramConfig,
  listIMAllowlist,
  revokeIMPeer,
  setTelegramConfig,
  setTelegramEnabled,
  unbindTelegram,
} from '@/services/api'
import type { IMAllowlistPeer, IMConnectionStatus, TelegramConfig } from '@/services/api'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import { formatIMStatusDetail, imStatusMeta } from './FeishuSetup'

function formatPeerAddedAt(ms: number): string {
  if (!ms) return ''
  try {
    return new Date(ms).toLocaleString()
  } catch {
    return ''
  }
}

function ToggleSwitch({ checked, disabled, onChange }: { checked: boolean; disabled?: boolean; onChange: () => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={onChange}
      className={cn(
        'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors disabled:opacity-50',
        checked ? 'bg-emerald-500' : 'bg-sidebar-foreground/25',
      )}
    >
      <span className={cn('inline-block h-4 w-4 transform rounded-full bg-white transition-transform', checked ? 'translate-x-4' : 'translate-x-0.5')} />
    </button>
  )
}

export function TelegramSetup() {
  const { t } = useTranslation('settings')
  const toast = useToast()

  const [loading, setLoading] = useState(true)
  const [enabled, setEnabled] = useState(false)
  const [bound, setBound] = useState(false)
  const [username, setUsername] = useState('')
  const [botToken, setBotToken] = useState('')
  const [showToken, setShowToken] = useState(false)
  const [saving, setSaving] = useState(false)
  const [togglingEnabled, setTogglingEnabled] = useState(false)
  const [status, setStatus] = useState<IMConnectionStatus | undefined>(undefined)
  const [allowlist, setAllowlist] = useState<IMAllowlistPeer[]>([])
  const [pairingCode, setPairingCode] = useState('')
  const [generatingCode, setGeneratingCode] = useState(false)
  const [confirmUnbind, setConfirmUnbind] = useState(false)
  const [unbinding, setUnbinding] = useState(false)

  const applyConfig = (cfg: TelegramConfig) => {
    setEnabled(Boolean(cfg.enabled))
    setBound(Boolean(cfg.bound))
    setUsername(cfg.username || '')
    if (cfg.status?.state) setStatus(cfg.status)
  }

  const reloadConfig = async () => {
    try {
      applyConfig(await getTelegramConfig())
    } catch {
      /* ignore */
    }
  }

  const reloadAllowlist = async () => {
    try {
      const all = await listIMAllowlist()
      setAllowlist(all.filter((p) => p.channel === 'telegram'))
    } catch {
      /* ignore */
    }
  }

  useEffect(() => {
    let cancelled = false
    getTelegramConfig()
      .then((cfg) => {
        if (!cancelled) applyConfig(cfg)
      })
      .catch(() => {
        /* keep defaults */
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    void reloadAllowlist()
    const dispose = EventsOn('im:status', (payload: { channel?: string; state?: string; detail?: string }) => {
      if (!payload || payload.channel !== 'telegram') return
      setStatus({ state: payload.state || '', detail: payload.detail || '' })
    })
    const disposeReadiness = EventsOn('im:readiness', () => {
      void reloadAllowlist()
    })
    return () => {
      cancelled = true
      dispose()
      disposeReadiness()
    }
  }, [])

  const save = async () => {
    setSaving(true)
    try {
      const hasToken = botToken.trim() !== '' || bound
      const res = await setTelegramConfig(hasToken ? true : enabled, botToken)
      if (!res.success) {
        toast.error(res.error || t('connectPhone.toast.saveFailed'))
        return
      }
      setBotToken('')
      await reloadConfig()
      toast.success(t('connectPhone.toast.saved'))
    } catch {
      toast.error(t('connectPhone.toast.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const toggleEnabled = async () => {
    const next = !enabled
    setEnabled(next)
    setTogglingEnabled(true)
    try {
      const res = await setTelegramEnabled(next)
      if (!res.success) {
        setEnabled(!next)
        toast.error(res.error || t('connectPhone.toast.saveFailed'))
        return
      }
      await reloadConfig()
    } catch {
      setEnabled(!next)
      toast.error(t('connectPhone.toast.saveFailed'))
    } finally {
      setTogglingEnabled(false)
    }
  }

  const unbind = async () => {
    setUnbinding(true)
    try {
      const res = await unbindTelegram()
      if (!res.success) {
        toast.error(res.error || t('connectPhone.toast.unbindFailed'))
        return
      }
      setBotToken('')
      setPairingCode('')
      await reloadConfig()
      await reloadAllowlist()
      setStatus({ state: 'disconnected', detail: '' })
      toast.success(t('connectPhone.toast.unbound'))
    } catch {
      toast.error(t('connectPhone.toast.unbindFailed'))
    } finally {
      setUnbinding(false)
      setConfirmUnbind(false)
    }
  }

  const generateCode = async () => {
    setGeneratingCode(true)
    try {
      const code = await generateIMPairingCode()
      if (!code) {
        toast.error(t('connectPhone.toast.codeFailed'))
        return
      }
      setPairingCode(code)
    } catch {
      toast.error(t('connectPhone.toast.codeFailed'))
    } finally {
      setGeneratingCode(false)
    }
  }

  const copyText = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value)
      toast.success(t('connectPhone.pairing.copied'))
    } catch {
      /* ignore */
    }
  }

  const revoke = async (peer: IMAllowlistPeer) => {
    try {
      const res = await revokeIMPeer(peer.channel, peer.accountId, peer.imUserId)
      if (!res.success) {
        toast.error(res.error || t('connectPhone.toast.revokeFailed'))
        return
      }
      await reloadAllowlist()
      toast.success(t('connectPhone.toast.revoked'))
    } catch {
      toast.error(t('connectPhone.toast.revokeFailed'))
    }
  }

  const statusMeta = imStatusMeta(status?.state)
  const statusDetail = formatIMStatusDetail(status?.detail)

  return (
    <div className="space-y-8">
      <section className="space-y-4">
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
          <div className="min-w-[220px] flex-1">
            <h2 className="text-base font-semibold">{t('connectPhone.telegram.title')}</h2>
            <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.telegram.description')}</p>
          </div>
          <div className="flex max-w-[min(100%,260px)] min-w-0 items-center gap-2 rounded-full bg-sidebar-accent/35 px-2.5 py-1">
            <span className={cn('h-2.5 w-2.5 rounded-full', statusMeta.dot)} />
            <span className="min-w-0 truncate text-xs text-sidebar-foreground/60">
              {t(statusMeta.labelKey)}
              {statusDetail ? ` · ${statusDetail}` : ''}
            </span>
          </div>
        </div>

        {bound && (
          <div className="flex items-center justify-between gap-4 rounded-lg border border-border/40 px-4 py-3">
            <div className="flex items-center gap-3">
              <Smartphone className="w-4 h-4 text-sidebar-foreground/60" />
              <div>
                <div className="text-sm font-medium text-sidebar-foreground">{t('connectPhone.telegram.enabledLabel')}</div>
                <div className="text-xs text-sidebar-foreground/50">
                  {username ? `@${username}` : t('connectPhone.telegram.enabledDescription')}
                </div>
              </div>
            </div>
            <ToggleSwitch checked={enabled} disabled={loading || togglingEnabled} onChange={() => void toggleEnabled()} />
          </div>
        )}

        <div className="space-y-3 rounded-lg border border-border/40 p-4">
          <label className="block">
            <span className="text-sm font-medium text-sidebar-foreground">{t('connectPhone.telegram.botToken.label')}</span>
            <div className="relative mt-2">
              <input
                type={showToken ? 'text' : 'password'}
                value={botToken}
                onChange={(e) => setBotToken(e.target.value)}
                placeholder={bound ? t('connectPhone.telegram.botToken.placeholderSet') : t('connectPhone.telegram.botToken.placeholder')}
                spellCheck={false}
                autoComplete="off"
                className="h-10 w-full rounded-lg border border-border/40 bg-sidebar px-3 pr-10 text-sm text-sidebar-foreground focus:outline-none focus:border-border/60"
              />
              <button type="button" onClick={() => setShowToken((v) => !v)} className="absolute right-2 top-1/2 -translate-y-1/2 text-sidebar-foreground/40 hover:text-sidebar-foreground/70">
                {showToken ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
              </button>
            </div>
            <span className="mt-2 block text-xs text-sidebar-foreground/45">{t('connectPhone.telegram.botToken.help')}</span>
          </label>
          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            {bound ? (
              <button
                onClick={() => setConfirmUnbind(true)}
                disabled={unbinding || loading}
                className="inline-flex h-9 items-center gap-1.5 whitespace-nowrap rounded-lg px-3 text-sm font-medium text-red-500 transition-colors hover:bg-red-500/10 disabled:opacity-50"
              >
                <Unlink className="w-4 h-4" />
                {t('connectPhone.telegram.unbind.button')}
              </button>
            ) : (
              <span />
            )}
            <button onClick={() => void save()} disabled={saving || loading} className="h-9 min-w-[128px] whitespace-nowrap rounded-lg bg-sidebar-accent px-4 text-sm font-semibold text-sidebar-foreground transition-colors hover:bg-sidebar-accent/80 disabled:opacity-50">
              {saving ? t('connectPhone.saving') : t('connectPhone.save')}
            </button>
          </div>
        </div>
      </section>

      <section className="space-y-4">
        <div>
          <h2 className="text-base font-semibold">{t('connectPhone.pairing.title')}</h2>
          <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.telegram.pairingDescription')}</p>
        </div>
        <div className="flex flex-col gap-4 rounded-lg border border-border/40 p-4">
          <div className="flex flex-wrap items-center gap-4">
            <button onClick={() => void generateCode()} disabled={generatingCode || !bound} className="inline-flex h-9 items-center gap-2 rounded-lg bg-sky-500 px-4 text-sm font-semibold text-white transition-colors hover:bg-sky-500/90 disabled:opacity-50">
              <KeyRound className="w-4 h-4" />
              {generatingCode ? t('connectPhone.pairing.generating') : t('connectPhone.pairing.generate')}
            </button>
            {pairingCode && (
              <div className="flex items-center gap-3">
                <code className="rounded-md bg-sidebar px-3 py-1.5 font-mono text-lg tracking-[0.3em] text-sidebar-foreground">{pairingCode}</code>
                <button onClick={() => void copyText(pairingCode)} className="text-sidebar-foreground/50 hover:text-sidebar-foreground" title={t('connectPhone.pairing.copy')}>
                  <Copy className="w-4 h-4" />
                </button>
                <span className="text-xs text-sidebar-foreground/40">{t('connectPhone.pairing.hint')}</span>
              </div>
            )}
          </div>
        </div>
      </section>

      <section className="space-y-4">
        <div className="flex items-start justify-between gap-4">
          <div>
            <h2 className="text-base font-semibold">{t('connectPhone.allowlist.title')}</h2>
            <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.allowlist.description')}</p>
          </div>
          <button onClick={() => void reloadAllowlist()} className="shrink-0 pt-1 text-sidebar-foreground/40 hover:text-sidebar-foreground" title={t('connectPhone.allowlist.refresh')}>
            <RefreshCw className="w-4 h-4" />
          </button>
        </div>
        {allowlist.length === 0 ? (
          <div className="rounded-lg border border-dashed border-border/40 px-6 py-10 text-center text-sm text-sidebar-foreground/40">{t('connectPhone.allowlist.empty')}</div>
        ) : (
          <div className="divide-y divide-border/25 rounded-lg border border-border/40">
            {allowlist.map((peer) => (
              <div key={`${peer.channel}/${peer.accountId}/${peer.imUserId}`} className="flex items-center justify-between gap-4 px-4 py-3">
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium text-sidebar-foreground">{peer.displayName || peer.imUserId}</div>
                  <div className="truncate text-xs text-sidebar-foreground/40">
                    {peer.channel} · {formatPeerAddedAt(peer.addedAt)}
                  </div>
                </div>
                <button onClick={() => void revoke(peer)} className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium text-red-500 transition-colors hover:bg-red-500/10">
                  <Trash2 className="w-3.5 h-3.5" />
                  {t('connectPhone.allowlist.revoke')}
                </button>
              </div>
            ))}
          </div>
        )}
      </section>

      <ConfirmDialog
        open={confirmUnbind}
        title={t('connectPhone.telegram.unbind.title')}
        description={t('connectPhone.telegram.unbind.description')}
        confirmLabel={t('connectPhone.telegram.unbind.button')}
        onConfirm={() => void unbind()}
        onCancel={() => setConfirmUnbind(false)}
      />
    </div>
  )
}
