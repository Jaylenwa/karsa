import { useEffect, useState } from 'react'
import { Copy, Eye, EyeOff, KeyRound, RefreshCw, Smartphone, Trash2, Unlink } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useToast } from '@/contexts/ToastContext'
import { useTranslation } from 'react-i18next'
import { getIMConfig, setFeishuConfig, setFeishuEnabled, unbindFeishu, listIMAllowlist, revokeIMPeer, generateIMPairingCode } from '@/services/api'
import type { IMConfig, IMConnectionStatus, IMAllowlistPeer } from '@/services/api'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EventsOn } from '@/wailsjs/runtime/runtime'

export function imStatusMeta(state?: string): { dot: string; labelKey: string } {
  switch (state) {
    case 'connected':
      return { dot: 'bg-emerald-500', labelKey: 'connectPhone.status.connected' }
    case 'connecting':
      return { dot: 'bg-amber-500', labelKey: 'connectPhone.status.connecting' }
    case 'reconnecting':
      return { dot: 'bg-amber-500', labelKey: 'connectPhone.status.reconnecting' }
    case 'error':
      return { dot: 'bg-red-500', labelKey: 'connectPhone.status.error' }
    case 'disconnected':
      return { dot: 'bg-sidebar-foreground/30', labelKey: 'connectPhone.status.disconnected' }
    default:
      return { dot: 'bg-sidebar-foreground/30', labelKey: 'connectPhone.status.idle' }
  }
}

export function formatIMStatusDetail(detail?: string): string {
  const value = detail?.trim()
  if (!value) return ''
  if (/api\.telegram\.org\/bot/i.test(value)) {
    return 'Telegram API request failed'
  }
  const redacted = value
    .replace(/https:\/\/api\.telegram\.org\/bot[^/\s"]+/gi, 'https://api.telegram.org/bot<token>')
    .replace(/\b\d{6,}:[A-Za-z0-9_-]{20,}\b/g, '<token>')
  return redacted.length > 96 ? `${redacted.slice(0, 96)}...` : redacted
}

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

// FeishuSetup renders the full Feishu channel configuration: credentials form +
// live connection status, a one-time pairing code, and the allowlist. It is the
// detail view reached from the "频道" popup's Feishu row; it owns its own state
// and talks to the IM backend directly.
export function FeishuSetup() {
  const { t } = useTranslation('settings')
  const toast = useToast()

  const [loading, setLoading] = useState(true)
  const [enabled, setEnabled] = useState(false)
  const [appId, setAppId] = useState('')
  const [appSecretSet, setAppSecretSet] = useState(false)
  const [appSecret, setAppSecret] = useState('')
  const [showSecret, setShowSecret] = useState(false)
  const [saving, setSaving] = useState(false)
  const [togglingEnabled, setTogglingEnabled] = useState(false)
  const [status, setStatus] = useState<IMConnectionStatus | undefined>(undefined)
  const [allowlist, setAllowlist] = useState<IMAllowlistPeer[]>([])
  const [pairingCode, setPairingCode] = useState('')
  const [generatingCode, setGeneratingCode] = useState(false)
  const [confirmUnbind, setConfirmUnbind] = useState(false)
  const [unbinding, setUnbinding] = useState(false)

  const applyConfig = (cfg: IMConfig) => {
    setEnabled(Boolean(cfg.enabled))
    setAppId(cfg.appId || '')
    setAppSecretSet(Boolean(cfg.appSecretSet))
    if (cfg.status?.state) setStatus(cfg.status)
  }

  const reloadAllowlist = async () => {
    try {
      const all = await listIMAllowlist()
      setAllowlist(all.filter((p) => p.channel === 'feishu'))
    } catch {
      /* ignore */
    }
  }

  useEffect(() => {
    let cancelled = false
    getIMConfig()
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
      if (!payload || payload.channel !== 'feishu') return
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
      // The button is 保存并连接: saving valid credentials enables the channel
      // (mirrors WeChat, where binding implies enabled). The 启用飞书 toggle —
      // shown only once configured — then lets the user disable without unbinding.
      const hasCreds = appId.trim() !== '' && (appSecretSet || appSecret.trim() !== '')
      const nextEnabled = hasCreds ? true : enabled
      const res = await setFeishuConfig(nextEnabled, appId.trim(), appSecret)
      if (!res.success) {
        toast.error(res.error || t('connectPhone.toast.saveFailed'))
        return
      }
      setAppSecret('')
      try {
        applyConfig(await getIMConfig())
      } catch {
        /* ignore */
      }
      toast.success(t('connectPhone.toast.saved'))
    } catch {
      toast.error(t('connectPhone.toast.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  // Toggling 启用飞书 takes effect immediately (without needing 保存并连接): it
  // persists only the enabled flag and hot-reconnects, leaving credentials alone.
  const toggleEnabled = async () => {
    const next = !enabled
    setEnabled(next)
    setTogglingEnabled(true)
    try {
      const res = await setFeishuEnabled(next)
      if (!res.success) {
        setEnabled(!next)
        toast.error(res.error || t('connectPhone.toast.saveFailed'))
        return
      }
      try {
        applyConfig(await getIMConfig())
      } catch {
        /* ignore */
      }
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
      const res = await unbindFeishu()
      if (!res.success) {
        toast.error(res.error || t('connectPhone.toast.unbindFailed'))
        return
      }
      setAppSecret('')
      try {
        applyConfig(await getIMConfig())
      } catch {
        /* ignore */
      }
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

  const copyCode = async () => {
    try {
      await navigator.clipboard.writeText(pairingCode)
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
      {/* Feishu credentials + connection status */}
      <section className="space-y-4">
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
          <div className="min-w-[220px] flex-1">
            <h2 className="text-base font-semibold">{t('connectPhone.feishu.title')}</h2>
            <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.feishu.description')}</p>
          </div>
          <div className="flex max-w-[min(100%,260px)] min-w-0 items-center gap-2 rounded-full bg-sidebar-accent/35 px-2.5 py-1">
            <span className={cn('h-2.5 w-2.5 rounded-full', statusMeta.dot)} />
            <span className="min-w-0 truncate text-xs text-sidebar-foreground/60">
              {t(statusMeta.labelKey)}
              {statusDetail ? ` · ${statusDetail}` : ''}
            </span>
          </div>
        </div>

        {/* The 启用飞书 toggle only appears once the channel is configured, mirroring
            WeChat (whose enable toggle is gated on a successful bind). Before that
            there is nothing to enable, so the panel shows just the credentials form. */}
        {appSecretSet && (
          <div className="flex items-center justify-between gap-4 rounded-lg border border-border/40 px-4 py-3">
            <div className="flex items-center gap-3">
              <Smartphone className="w-4 h-4 text-sidebar-foreground/60" />
              <div>
                <div className="text-sm font-medium text-sidebar-foreground">{t('connectPhone.enabled.label')}</div>
                <div className="text-xs text-sidebar-foreground/50">{t('connectPhone.enabled.description')}</div>
              </div>
            </div>
            <ToggleSwitch checked={enabled} disabled={loading || togglingEnabled} onChange={() => void toggleEnabled()} />
          </div>
        )}

        <div className="space-y-3 rounded-lg border border-border/40 p-4">
          <label className="block">
            <span className="text-sm font-medium text-sidebar-foreground">{t('connectPhone.appId.label')}</span>
            <input
              value={appId}
              onChange={(e) => setAppId(e.target.value)}
              placeholder="cli_xxxxxxxxxxxx"
              spellCheck={false}
              autoComplete="off"
              className="mt-2 h-10 w-full rounded-lg border border-border/40 bg-sidebar px-3 text-sm text-sidebar-foreground focus:outline-none focus:border-border/60"
            />
          </label>
          <label className="block">
            <span className="text-sm font-medium text-sidebar-foreground">{t('connectPhone.appSecret.label')}</span>
            <div className="relative mt-2">
              <input
                type={showSecret ? 'text' : 'password'}
                value={appSecret}
                onChange={(e) => setAppSecret(e.target.value)}
                placeholder={appSecretSet ? t('connectPhone.appSecret.placeholderSet') : t('connectPhone.appSecret.placeholder')}
                spellCheck={false}
                autoComplete="off"
                className="h-10 w-full rounded-lg border border-border/40 bg-sidebar px-3 pr-10 text-sm text-sidebar-foreground focus:outline-none focus:border-border/60"
              />
              <button type="button" onClick={() => setShowSecret((v) => !v)} className="absolute right-2 top-1/2 -translate-y-1/2 text-sidebar-foreground/40 hover:text-sidebar-foreground/70">
                {showSecret ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
              </button>
            </div>
          </label>
          <div className="flex items-center justify-between pt-1">
            {appSecretSet || appId ? (
              <button
                onClick={() => setConfirmUnbind(true)}
                disabled={unbinding || loading}
                className="inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-sm font-medium text-red-500 transition-colors hover:bg-red-500/10 disabled:opacity-50"
              >
                <Unlink className="w-4 h-4" />
                {t('connectPhone.unbind.button')}
              </button>
            ) : (
              <span />
            )}
            <button onClick={() => void save()} disabled={saving || loading} className="h-9 px-4 rounded-lg bg-sidebar-accent text-sidebar-foreground text-sm font-semibold hover:bg-sidebar-accent/80 transition-colors disabled:opacity-50">
              {saving ? t('connectPhone.saving') : t('connectPhone.save')}
            </button>
          </div>
        </div>
      </section>

      {/* Pairing code */}
      <section className="space-y-4">
        <div>
          <h2 className="text-base font-semibold">{t('connectPhone.pairing.title')}</h2>
          <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.pairing.description')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-4 rounded-lg border border-border/40 p-4">
          <button onClick={() => void generateCode()} disabled={generatingCode} className="inline-flex h-9 items-center gap-2 rounded-lg bg-sky-500 px-4 text-sm font-semibold text-white transition-colors hover:bg-sky-500/90 disabled:opacity-50">
            <KeyRound className="w-4 h-4" />
            {generatingCode ? t('connectPhone.pairing.generating') : t('connectPhone.pairing.generate')}
          </button>
          {pairingCode && (
            <div className="flex items-center gap-3">
              <code className="rounded-md bg-sidebar px-3 py-1.5 font-mono text-lg tracking-[0.3em] text-sidebar-foreground">{pairingCode}</code>
              <button onClick={() => void copyCode()} className="text-sidebar-foreground/50 hover:text-sidebar-foreground" title={t('connectPhone.pairing.copy')}>
                <Copy className="w-4 h-4" />
              </button>
              <span className="text-xs text-sidebar-foreground/40">{t('connectPhone.pairing.hint')}</span>
            </div>
          )}
        </div>
      </section>

      {/* Allowlist */}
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
        title={t('connectPhone.unbind.title')}
        description={t('connectPhone.unbind.description')}
        confirmLabel={t('connectPhone.unbind.button')}
        onConfirm={() => void unbind()}
        onCancel={() => setConfirmUnbind(false)}
      />
    </div>
  )
}
