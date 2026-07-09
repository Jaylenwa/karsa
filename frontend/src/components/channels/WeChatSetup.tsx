import { useEffect, useRef, useState } from 'react'
import { QRCodeSVG } from 'qrcode.react'
import { Copy, KeyRound, QrCode, RefreshCw, Smartphone, Trash2, Unlink } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useToast } from '@/contexts/ToastContext'
import { useTranslation } from 'react-i18next'
import {
  getWeChatConfig,
  startWeChatLogin,
  pollWeChatLoginStatus,
  setWeChatEnabled,
  unbindWeChat,
  listIMAllowlist,
  revokeIMPeer,
  generateIMPairingCode,
} from '@/services/api'
import type { WeChatConfig, IMConnectionStatus, IMAllowlistPeer } from '@/services/api'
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

// WeChatSetup renders the WeChat (iLink / ClawBot) channel configuration. Unlike
// Feishu, there is no static AppID/Secret: the user obtains a long-lived bot
// token by scanning a QR with WeChat. The QR-login flow replaces the credentials
// form; the pairing-code and allowlist sections are shared with Feishu (the
// allowlist is filtered to channel === 'wechat').
export function WeChatSetup() {
  const { t } = useTranslation('settings')
  const toast = useToast()

  const [loading, setLoading] = useState(true)
  const [enabled, setEnabled] = useState(false)
  const [bound, setBound] = useState(false)
  const [togglingEnabled, setTogglingEnabled] = useState(false)
  const [status, setStatus] = useState<IMConnectionStatus | undefined>(undefined)
  const [allowlist, setAllowlist] = useState<IMAllowlistPeer[]>([])
  const [pairingCode, setPairingCode] = useState('')
  const [generatingCode, setGeneratingCode] = useState(false)
  const [confirmUnbind, setConfirmUnbind] = useState(false)
  const [unbinding, setUnbinding] = useState(false)

  // QR-login state. qrContent is the iLink scan payload, rendered into a QR
  // image client-side (the API returns the scan URL, not a rendered image).
  const [qrContent, setQrContent] = useState('')
  const [qrLoading, setQrLoading] = useState(false)
  const [qrExpired, setQrExpired] = useState(false)
  const [polling, setPolling] = useState(false)
  const pollingRef = useRef(false)

  const applyConfig = (cfg: WeChatConfig) => {
    setEnabled(Boolean(cfg.enabled))
    setBound(Boolean(cfg.bound))
    if (cfg.status?.state) setStatus(cfg.status)
  }

  const reloadConfig = async () => {
    try {
      applyConfig(await getWeChatConfig())
    } catch {
      /* ignore */
    }
  }

  const reloadAllowlist = async () => {
    try {
      const all = await listIMAllowlist()
      setAllowlist(all.filter((p) => p.channel === 'wechat'))
    } catch {
      /* ignore */
    }
  }

  const stopPolling = () => {
    pollingRef.current = false
    setPolling(false)
  }

  useEffect(() => {
    let cancelled = false
    getWeChatConfig()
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
      if (!payload || payload.channel !== 'wechat') return
      setStatus({ state: payload.state || '', detail: payload.detail || '' })
    })
    const disposeReadiness = EventsOn('im:readiness', () => {
      void reloadAllowlist()
    })
    return () => {
      cancelled = true
      pollingRef.current = false
      dispose()
      disposeReadiness()
    }
  }, [])

  // startLogin requests a QR payload and then polls its status until the user
  // confirms (bound) or it expires. Polling is sequential — each
  // PollWeChatLoginStatus is itself a long-poll on the backend, so this is a
  // tight loop, not a timer.
  const startLogin = async () => {
    setQrLoading(true)
    setQrExpired(false)
    setQrContent('')
    try {
      const res = await startWeChatLogin()
      if (!res.success || !res.qrcode || !res.qrContent) {
        toast.error(res.error || t('connectPhone.wechat.toast.loginFailed'))
        return
      }
      setQrContent(res.qrContent)
      pollingRef.current = true
      setPolling(true)
      void pollLoop(res.qrcode)
    } catch {
      toast.error(t('connectPhone.wechat.toast.loginFailed'))
    } finally {
      setQrLoading(false)
    }
  }

  const pollLoop = async (qrcode: string) => {
    while (pollingRef.current) {
      let res
      try {
        res = await pollWeChatLoginStatus(qrcode)
      } catch {
        stopPolling()
        toast.error(t('connectPhone.wechat.toast.loginFailed'))
        return
      }
      if (!pollingRef.current) return
      if (!res.success) {
        stopPolling()
        toast.error(res.error || t('connectPhone.wechat.toast.loginFailed'))
        return
      }
      if (res.status === 'confirmed') {
        stopPolling()
        setQrContent('')
        await reloadConfig()
        toast.success(t('connectPhone.wechat.toast.bound'))
        return
      }
      if (res.status === 'expired') {
        stopPolling()
        setQrContent('')
        setQrExpired(true)
        return
      }
      // status 'wait' (or empty): keep polling.
    }
  }

  const toggleEnabled = async () => {
    const next = !enabled
    setEnabled(next)
    setTogglingEnabled(true)
    try {
      const res = await setWeChatEnabled(next)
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
      const res = await unbindWeChat()
      if (!res.success) {
        toast.error(res.error || t('connectPhone.toast.unbindFailed'))
        return
      }
      stopPolling()
      setQrContent('')
      setQrExpired(false)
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
      {/* WeChat QR login + connection status */}
      <section className="space-y-4">
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
          <div className="min-w-[220px] flex-1">
            <h2 className="text-base font-semibold">{t('connectPhone.wechat.title')}</h2>
            <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.wechat.description')}</p>
          </div>
          <div className="flex max-w-[min(100%,260px)] min-w-0 items-center gap-2 rounded-full bg-sidebar-accent/35 px-2.5 py-1">
            <span className={cn('h-2.5 w-2.5 rounded-full', statusMeta.dot)} />
            <span className="min-w-0 truncate text-xs text-sidebar-foreground/60">
              {t(statusMeta.labelKey)}
              {statusDetail ? ` · ${statusDetail}` : ''}
            </span>
          </div>
        </div>

        {bound ? (
          <>
            <div className="flex items-center justify-between gap-4 rounded-lg border border-border/40 px-4 py-3">
              <div className="flex items-center gap-3">
                <Smartphone className="w-4 h-4 text-sidebar-foreground/60" />
                <div>
                  <div className="text-sm font-medium text-sidebar-foreground">{t('connectPhone.wechat.enabledLabel')}</div>
                  <div className="text-xs text-sidebar-foreground/50">{t('connectPhone.wechat.enabledDescription')}</div>
                </div>
              </div>
              <ToggleSwitch checked={enabled} disabled={loading || togglingEnabled} onChange={() => void toggleEnabled()} />
            </div>
            <div className="flex items-center justify-between gap-4 rounded-lg border border-border/40 px-4 py-3">
              <span className="inline-flex items-center gap-2 text-sm text-sidebar-foreground/70">
                <span className="h-2 w-2 rounded-full bg-emerald-500" />
                {t('connectPhone.wechat.bound')}
              </span>
              <button
                onClick={() => setConfirmUnbind(true)}
                disabled={unbinding || loading}
                className="inline-flex h-9 items-center gap-1.5 rounded-lg px-3 text-sm font-medium text-red-500 transition-colors hover:bg-red-500/10 disabled:opacity-50"
              >
                <Unlink className="w-4 h-4" />
                {t('connectPhone.wechat.unbind.button')}
              </button>
            </div>
          </>
        ) : (
          <div className="flex flex-col items-center gap-4 rounded-lg border border-border/40 p-6">
            {qrContent ? (
              <>
                <div className="rounded-lg border border-border/40 bg-white p-3">
                  <QRCodeSVG value={qrContent} size={168} />
                </div>
                <p className="text-sm text-sidebar-foreground/60">
                  {polling ? t('connectPhone.wechat.qr.waiting') : t('connectPhone.wechat.qr.scan')}
                </p>
                <button
                  onClick={() => void startLogin()}
                  disabled={qrLoading}
                  className="inline-flex h-9 items-center gap-2 rounded-lg px-3 text-sm font-medium text-sidebar-foreground/70 transition-colors hover:bg-sidebar-accent/40 disabled:opacity-50"
                >
                  <RefreshCw className="w-4 h-4" />
                  {t('connectPhone.wechat.qr.regenerate')}
                </button>
              </>
            ) : (
              <>
                {qrExpired && <p className="text-sm text-amber-500">{t('connectPhone.wechat.qr.expired')}</p>}
                <button
                  onClick={() => void startLogin()}
                  disabled={qrLoading}
                  className="inline-flex h-9 items-center gap-2 rounded-lg bg-sidebar-accent px-4 text-sm font-semibold text-sidebar-foreground transition-colors hover:bg-sidebar-accent/80 disabled:opacity-50"
                >
                  <QrCode className="w-4 h-4" />
                  {qrLoading
                    ? t('connectPhone.wechat.qr.generating')
                    : qrExpired
                      ? t('connectPhone.wechat.qr.regenerate')
                      : t('connectPhone.wechat.qr.generate')}
                </button>
              </>
            )}
          </div>
        )}
      </section>

      {/* Pairing code */}
      <section className="space-y-4">
        <div>
          <h2 className="text-base font-semibold">{t('connectPhone.pairing.title')}</h2>
          <p className="mt-1 text-sm text-sidebar-foreground/50">{t('connectPhone.wechat.pairingDescription')}</p>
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
        title={t('connectPhone.wechat.unbind.title')}
        description={t('connectPhone.wechat.unbind.description')}
        confirmLabel={t('connectPhone.wechat.unbind.button')}
        onConfirm={() => void unbind()}
        onCancel={() => setConfirmUnbind(false)}
      />
    </div>
  )
}
