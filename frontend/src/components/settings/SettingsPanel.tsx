import { useMemo, useState, useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'
import { motion, AnimatePresence } from 'motion/react'
import type { ClipboardEvent, KeyboardEvent, ReactNode } from 'react'
import { Archive, AlertTriangle, ArrowLeft, Brain, Check, ChevronDown, CircleHelp, Eye, EyeOff, Info, KeyRound, Layers, ListFilter, Pencil, PlugZap, Plus, RefreshCw, Search, Settings, Shield, Trash2, UserRoundCog, X } from 'lucide-react'
import { cn } from '@/utils/cn'
import { useToast } from '@/contexts/ToastContext'
import { isModelUsable, modelRefToString, useModels } from '@/contexts/DataContext'
import type { ChatInfo, ModelCapabilitiesJSON, ModelRefJSON, ProjectInfo, ProviderModelJSON, ProviderSpecJSON, UpsertCustomModelRequest, UpsertCustomProviderRequest } from '@/services/types'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { OverlayScrollbar } from '@/components/ui/OverlayScrollbar'
import { Tooltip } from '@/components/ui/tooltip'
import { useTranslation } from 'react-i18next'
import { useLanguage } from '@/contexts/LanguageContext'
import { getConfig, getCustomModelSecret, getGlobalInstructions, getProviderSecret, resetMemory, saveGlobalInstructions, setSetting } from '@/services/api'
import { toggleTitlebarMaximise } from '@/utils/windowControls'
import { getBrowserPlatform, getRuntimePlatform, type RuntimePlatform } from '@/utils/platform'
import { ConnectMCPServer, DeleteMCPServer, DisconnectMCPServer, GetMCPServerConfig, ListMCPServerPrompts, ListMCPServerResources, ListMCPServers, ListMCPServerTools, LogoutMCPServer, StartMCPAuth, UpsertMCPServer } from '@/wailsjs/go/app/App'
import { types } from '@/wailsjs/go/models'
import { EventsOn } from '@/wailsjs/runtime/runtime'

interface SettingsPanelProps {
  onClose: () => void
  defaultMenu?: string
  chats?: ChatInfo[]
  projects?: ProjectInfo[]
  onUnarchiveChat?: (chatId: string) => void
  onDeleteChat?: (chatId: string) => void
  platform?: RuntimePlatform
}

const languages = [
  { value: 'auto', labelKey: 'language.autoDetect' },
  { value: 'zh-CN', label: '中文 (中国)' },
  { value: 'zh-TW', label: '中文 (台湾)' },
  { value: 'en-US', label: 'English (US)' },
  { value: 'ja-JP', label: '日本語' },
  { value: 'ko-KR', label: '한국어' },
]

function normalizePermissionProfile(value?: string | null) {
  if (value === 'autoReview' || value === 'fullAccess') return value
  return 'default'
}

function isProviderUsable(authStatus?: string) {
  return authStatus === 'configured' || authStatus === 'env'
}

function isProviderConfigured(authStatus?: string) {
  return authStatus === 'configured'
}

function isProviderFromEnv(authStatus?: string) {
  return authStatus === 'env'
}

function isCustomProviderSpec(provider?: ProviderSpecJSON | null) {
  return Boolean(provider && (provider.source === 'custom' || provider.models.some((model) => model.custom)))
}

function providerHasUsableModel(provider: ProviderSpecJSON) {
  return provider.models.some((model) => isModelUsable(provider, model))
}

function providerEffectiveStatus(provider: ProviderSpecJSON) {
  if (!isCustomProviderSpec(provider)) return provider.auth_status
  if (provider.models.some((model) => model.auth_status === 'configured')) return 'configured'
  if (provider.models.some((model) => model.auth_status === 'env')) return 'env'
  return 'missing'
}

function normalizeSettingsMenu(menu?: string) {
  return menu === 'instructions' ? 'personalization' : (menu || 'general')
}

export function SettingsPanel({ onClose, defaultMenu, chats = [], projects = [], onUnarchiveChat, onDeleteChat, platform }: SettingsPanelProps) {
  const { t } = useTranslation('settings')
  const { language, changeLanguage } = useLanguage()
  const toast = useToast()
  const [activeMenu, setActiveMenu] = useState<string>(() => normalizeSettingsMenu(defaultMenu))
  const [permissionProfile, setPermissionProfile] = useState<string>('default')
  const [memoryAutoExtract, setMemoryAutoExtract] = useState(false)
  const [imageSummaryAutoGenerate, setImageSummaryAutoGenerate] = useState(false)
  const [journalIgnoreText, setJournalIgnoreText] = useState('')
  const [outputTokenMode, setOutputTokenMode] = useState<string>('auto')
  const [outputTokenFixedBudget, setOutputTokenFixedBudget] = useState('')
  const [outputTokenUserCap, setOutputTokenUserCap] = useState('')
  const [runtimePlatform, setRuntimePlatform] = useState<RuntimePlatform>(() => platform || getBrowserPlatform())
  const reserveMacTitlebarSpace = runtimePlatform === 'darwin'

  useEffect(() => {
    const loadConfig = async () => {
      try {
        const config = await getConfig()
        setPermissionProfile(normalizePermissionProfile(config?.permissionProfile))
        setMemoryAutoExtract(Boolean(config?.memory_auto_extract))
        setImageSummaryAutoGenerate(Boolean(config?.image_summary_auto_generate))
        setJournalIgnoreText((config?.workspace_journal_ignore_patterns || []).join('\n'))
        setOutputTokenMode(config?.output_token_mode || 'auto')
        setOutputTokenFixedBudget(config?.output_token_fixed_budget ? String(config.output_token_fixed_budget) : '')
        setOutputTokenUserCap(config?.output_token_user_cap ? String(config.output_token_user_cap) : '')
      } catch { /* use default */ }
    }
    loadConfig()
  }, [])

  useEffect(() => {
    if (platform) {
      setRuntimePlatform(platform)
      return
    }
    getRuntimePlatform().then(setRuntimePlatform)
  }, [platform])

  const saveJournalIgnore = async () => {
    try {
      const result = await setSetting('workspace_journal_ignore_patterns', journalIgnoreText)
      if (result?.success === false) {
        toast.error(result.error || t('common.saveFailed'))
        return
      }
      toast.success(t('common.saved'))
    } catch {
      toast.error(t('common.networkError'))
    }
  }

  const saveOutputTokenSetting = async (key: string, value: string) => {
    try {
      const result = await setSetting(key, value)
      if (result?.success === false) {
        toast.error(result.error || t('common.saveFailed'))
        return
      }
      toast.success(t('common.saved'))
    } catch {
      toast.error(t('common.networkError'))
    }
  }

  const saveMemoryAutoExtract = async (enabled: boolean) => {
    const previous = memoryAutoExtract
    setMemoryAutoExtract(enabled)
    try {
      const result = await setSetting('memory_auto_extract', enabled ? 'true' : 'false')
      if (result?.success === false) {
        setMemoryAutoExtract(previous)
        toast.error(result.error || t('common.saveFailed'))
        return
      }
      toast.success(t('common.saved'))
    } catch {
      setMemoryAutoExtract(previous)
      toast.error(t('common.networkError'))
    }
  }

  const saveImageSummaryAutoGenerate = async (enabled: boolean) => {
    const previous = imageSummaryAutoGenerate
    setImageSummaryAutoGenerate(enabled)
    try {
      const result = await setSetting('image_summary_auto_generate', enabled ? 'true' : 'false')
      if (result?.success === false) {
        setImageSummaryAutoGenerate(previous)
        toast.error(result.error || t('common.saveFailed'))
        return
      }
      toast.success(t('common.saved'))
    } catch {
      setImageSummaryAutoGenerate(previous)
      toast.error(t('common.networkError'))
    }
  }

  return (
    <div className="flex h-full min-h-0 w-full bg-background">
      <aside className="flex w-[220px] min-h-0 shrink-0 flex-col bg-sidebar">
        {reserveMacTitlebarSpace && (
          <div className='drag-region h-[38px] shrink-0 pl-[68px] flex items-center' onDoubleClick={() => void toggleTitlebarMaximise()} />
        )}
        <nav className="min-h-0 flex-1 space-y-1 p-2 pt-3">
          <MenuButton active={activeMenu === 'general'} icon={<Settings className="w-5 h-5" />} label={t('menu.general')} onClick={() => setActiveMenu('general')} />
          <MenuButton active={activeMenu === 'models'} icon={<Layers className="w-5 h-5" />} label={t('menu.models')} onClick={() => setActiveMenu('models')} />
          <MenuButton active={activeMenu === 'mcp'} icon={<PlugZap className="w-5 h-5" />} label={t('menu.mcp')} onClick={() => setActiveMenu('mcp')} />
          <MenuButton active={activeMenu === 'personalization'} icon={<UserRoundCog className="w-5 h-5" />} label={t('menu.personalization')} onClick={() => setActiveMenu('personalization')} />
          <MenuButton active={activeMenu === 'archive'} icon={<Archive className="w-5 h-5" />} label={t('menu.archive')} onClick={() => setActiveMenu('archive')} />
        </nav>
        <div className="p-2">
          <button onClick={onClose} className="w-full flex items-center gap-3 px-3 py-2 rounded-lg text-sm font-medium transition-all duration-200 text-sidebar-foreground/50 hover:text-sidebar-foreground hover:bg-sidebar-accent/30">
            <ArrowLeft className="w-4 h-4" />
            {t('common.return')}
          </button>
        </div>
      </aside>

      <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden border-l border-border/30">
        <AnimatePresence mode="wait" initial={false}>
          <motion.div
            key={activeMenu}
            className="flex min-h-0 flex-1 flex-col"
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 8 }}
            transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
          >
            {activeMenu === 'general' ? (
              <SettingsPage title={t('general.title')} description={t('general.description')} maxWidth="max-w-4xl">
                <div>
                  <SettingRow icon={<Settings className="w-4 h-4" />} title={t('language.label')} description={t('language.description')}>
                    <select value={language} onChange={(e) => changeLanguage(e.target.value)} className="h-10 min-w-[180px] rounded-lg border border-border/40 bg-sidebar px-3 pr-8 text-sm text-sidebar-foreground transition-all cursor-pointer appearance-none focus:outline-none focus:border-border/60">
                      {languages.map((lang) => <option key={lang.value} value={lang.value}>{lang.labelKey ? t(lang.labelKey) : lang.label}</option>)}
                    </select>
                  </SettingRow>
                  <SettingRow icon={<Shield className="w-4 h-4" />} title={t('permissionProfile.label')} titleHint={t('permissionProfile.tooltip')} description={t('permissionProfile.description')}>
                    <select
                      value={permissionProfile}
                      onChange={async (e) => {
                        const profile = e.target.value
                        setPermissionProfile(profile)
                        try { await setSetting('permissionProfile', profile) } catch { /* ignore */ }
                      }}
                      className="h-10 min-w-[180px] rounded-lg border border-border/40 bg-sidebar px-3 pr-8 text-sm text-sidebar-foreground transition-all cursor-pointer appearance-none focus:outline-none focus:border-border/60"
                    >
                      <option value="default">{t('permissionProfile.default')}</option>
                      <option value="autoReview">{t('permissionProfile.autoReview')}</option>
                      <option value="fullAccess">{t('permissionProfile.fullAccess')}</option>
                    </select>
                  </SettingRow>
                  <SettingRow icon={<CircleHelp className="w-4 h-4" />} title={t('outputTokens.label')} description={t('outputTokens.description')}>
                    <div className="flex flex-wrap items-center justify-end gap-2">
                      <select
                        value={outputTokenMode}
                        onChange={async (e) => {
                          const mode = e.target.value
                          setOutputTokenMode(mode)
                          await saveOutputTokenSetting('output_token_mode', mode)
                        }}
                        className="h-10 min-w-[128px] rounded-lg border border-border/40 bg-sidebar px-3 pr-8 text-sm text-sidebar-foreground transition-all cursor-pointer appearance-none focus:outline-none focus:border-border/60"
                      >
                        <option value="auto">{t('outputTokens.auto')}</option>
                        <option value="fixed">{t('outputTokens.fixed')}</option>
                        <option value="model_max">{t('outputTokens.modelMax')}</option>
                      </select>
                      {outputTokenMode === 'fixed' && (
                        <input
                          value={outputTokenFixedBudget}
                          onChange={(e) => setOutputTokenFixedBudget(e.target.value)}
                          onBlur={() => saveOutputTokenSetting('output_token_fixed_budget', outputTokenFixedBudget)}
                          inputMode="numeric"
                          placeholder="32768"
                          className="h-10 w-28 rounded-lg border border-border/40 bg-sidebar px-3 text-sm text-sidebar-foreground focus:outline-none focus:border-border/60"
                        />
                      )}
                      <input
                        value={outputTokenUserCap}
                        onChange={(e) => setOutputTokenUserCap(e.target.value)}
                        onBlur={() => saveOutputTokenSetting('output_token_user_cap', outputTokenUserCap)}
                        inputMode="numeric"
                        placeholder={t('outputTokens.capPlaceholder')}
                        className="h-10 w-32 rounded-lg border border-border/40 bg-sidebar px-3 text-sm text-sidebar-foreground focus:outline-none focus:border-border/60"
                      />
                    </div>
                  </SettingRow>
                  <SettingRow icon={<Eye className="w-4 h-4" />} title={t('imageSummary.autoGenerate.label')} description={t('imageSummary.autoGenerate.description')}>
                    <ToggleSwitch checked={imageSummaryAutoGenerate} onChange={() => void saveImageSummaryAutoGenerate(!imageSummaryAutoGenerate)} />
                  </SettingRow>
                  <div className="py-5">
                    <div className="flex items-center justify-between gap-6">
                      <div>
                        <div className="flex items-center gap-2">
                          <ListFilter className="w-4 h-4 text-sidebar-foreground/50" />
                          <span className="text-sm font-medium text-sidebar-foreground">{t('workspaceJournal.ignore.label')}</span>
                        </div>
                        <p className="text-xs text-sidebar-foreground/40 mt-1 max-w-md">{t('workspaceJournal.ignore.description')}</p>
                      </div>
                      <button onClick={saveJournalIgnore} className="h-9 px-4 rounded-lg bg-sidebar-accent text-sidebar-foreground text-sm font-semibold hover:bg-sidebar-accent/80 transition-colors">
                        {t('workspaceJournal.ignore.save')}
                      </button>
                    </div>
                    <textarea value={journalIgnoreText} onChange={(e) => setJournalIgnoreText(e.target.value)} spellCheck={false} className="mt-3 h-32 w-full resize-none rounded-lg border border-border/40 bg-sidebar p-3 font-mono text-xs leading-5 text-sidebar-foreground focus:outline-none focus:border-border/60" placeholder={"*.log\n.env\n.tmp/\n!keep.log"} />
                  </div>
                </div>
              </SettingsPage>
            ) : activeMenu === 'mcp' ? (
              <MCPSettings />
            ) : activeMenu === 'personalization' ? (
              <PersonalizationSettings memoryAutoExtract={memoryAutoExtract} onMemoryAutoExtractChange={saveMemoryAutoExtract} />
            ) : activeMenu === 'archive' ? (
              <ArchiveSettings
                chats={chats}
                projects={projects}
                onUnarchiveChat={onUnarchiveChat}
                onDeleteChat={onDeleteChat}
              />
            ) : (
              <ProvidersSettings />
            )}
          </motion.div>
        </AnimatePresence>
      </main>
    </div>
  )
}

function ProvidersSettings() {
  const { t } = useTranslation('settings')
  const toast = useToast()
  const { providers, activeModelRef, refreshCatalog, handleSetActiveModelRef, handleSetProviderAuth, handleUpsertCustomProvider, handleDeleteCustomProvider, handleUpsertCustomModel, handleDeleteCustomModel } = useModels()
  const [selectedProviderID, setSelectedProviderID] = useState('')
  const [providerDialogOpen, setProviderDialogOpen] = useState(false)
  const [editingCustom, setEditingCustom] = useState<{ provider: ProviderSpecJSON; model: ProviderModelJSON } | null>(null)
  const [customDialogOpen, setCustomDialogOpen] = useState(false)
  const [deleteProviderTarget, setDeleteProviderTarget] = useState<ProviderSpecJSON | null>(null)
  const [deleteCustomTarget, setDeleteCustomTarget] = useState<{ provider: ProviderSpecJSON; model: ProviderModelJSON } | null>(null)
  const [providerQuery, setProviderQuery] = useState('')
  const [modelQuery, setModelQuery] = useState('')
  const [authDraft, setAuthDraft] = useState('')
  const [disconnectProviderTarget, setDisconnectProviderTarget] = useState<ProviderSpecJSON | null>(null)
  const [isRefreshing, setIsRefreshing] = useState(false)
  const providerScrollRef = useRef<HTMLDivElement>(null)
  const modelScrollRef = useRef<HTMLDivElement>(null)
  const [customOpen, setCustomOpen] = useState(true)
  const [configuredOpen, setConfiguredOpen] = useState(true)
  const [environmentOpen, setEnvironmentOpen] = useState(true)
  const [availableOpen, setAvailableOpen] = useState(true)

  const connectedProviders = useMemo(() => providers.filter(providerHasUsableModel), [providers])
  const filteredProviders = useMemo(() => {
    const q = providerQuery.trim().toLowerCase()
    if (!q) return providers
    return providers.filter((provider) => `${provider.name} ${provider.id}`.toLowerCase().includes(q))
  }, [providers, providerQuery])
  const groupedProviders = useMemo(() => {
    const custom = filteredProviders.filter(isCustomProviderSpec)
    const catalog = filteredProviders.filter((provider) => !isCustomProviderSpec(provider))
    const configured = catalog.filter((provider) => isProviderConfigured(provider.auth_status))
    const environment = catalog.filter((provider) => isProviderFromEnv(provider.auth_status))
    const available = catalog.filter((provider) => !isProviderUsable(provider.auth_status))
    return { custom, configured, environment, available }
  }, [filteredProviders])

  const selectedProvider = useMemo(() => {
    return providers.find((p) => p.id === selectedProviderID) || connectedProviders[0] || providers[0]
  }, [providers, selectedProviderID, connectedProviders])
  const activeModelSummary = useMemo(() => {
    if (!activeModelRef?.provider_id || !activeModelRef?.model_id) return null
    const provider = providers.find((item) => item.id === activeModelRef.provider_id)
    const model = provider?.models.find((item) => item.id === activeModelRef.model_id)
    return {
      providerName: provider?.name || activeModelRef.provider_id,
      modelName: model?.name || activeModelRef.model_id,
      ref: modelRefToString(activeModelRef),
    }
  }, [activeModelRef, providers])

  useEffect(() => {
    if (selectedProvider?.id && selectedProviderID !== selectedProvider.id) {
      setSelectedProviderID(selectedProvider.id)
    }
  }, [selectedProviderID, selectedProvider?.id])

  useEffect(() => {
    setAuthDraft('')
  }, [selectedProvider?.id])

  const filteredModels = useMemo(() => {
    const q = modelQuery.trim().toLowerCase()
    const models = selectedProvider?.models || []
    if (!q) return models
    return models.filter((m) => `${m.name} ${m.id} ${m.family || ''}`.toLowerCase().includes(q))
  }, [modelQuery, selectedProvider])
  const selectedIsCustom = isCustomProviderSpec(selectedProvider)
  const usableModelCount = selectedProvider?.models.filter((model) => isModelUsable(selectedProvider, model)).length || 0

  const saveKey = async () => {
    if (!selectedProvider) return
    const success = await handleSetProviderAuth({
      provider_id: selectedProvider.id,
      type: 'api',
      key: authDraft,
    })
    toast[success ? 'success' : 'error'](success ? t('models.toast.providerConnected') : t('models.toast.providerAuthFailed'))
    if (success) setAuthDraft('')
  }

  const disconnectProvider = async (provider: ProviderSpecJSON) => {
    const success = await handleSetProviderAuth({
      provider_id: provider.id,
      clear: true,
    })
    toast[success ? 'success' : 'error'](success ? t('models.toast.providerDisconnected') : t('models.toast.providerDisconnectFailed'))
    if (success && selectedProviderID === provider.id) setAuthDraft('')
  }

  const refresh = async () => {
    setIsRefreshing(true)
    const success = await refreshCatalog()
    setIsRefreshing(false)
    toast[success ? 'success' : 'error'](success ? t('models.toast.catalogRefreshed') : t('models.toast.catalogRefreshFailed'))
  }

  return (
    <div className="flex-1 flex flex-col min-h-0">
      <SettingsHeader
        title={t('models.title')}
        titleAction={<HintTooltip hint={t('models.refreshHint')} align="start" />}
        descriptionNode={<DefaultModelSummary summary={activeModelSummary} />}
        maxWidth="max-w-none"
        actions={(
          <>
            <button
              onClick={() => setProviderDialogOpen(true)}
              className="flex items-center gap-2 h-9 px-3 rounded-lg bg-sidebar-accent text-sidebar-foreground text-sm font-semibold hover:bg-sidebar-accent/80"
            >
              <Plus className="w-4 h-4" />
              {t('models.addProvider')}
            </button>
            <button onClick={refresh} disabled={isRefreshing} className="flex items-center gap-2 h-9 px-3 rounded-lg border border-border/40 text-sidebar-foreground/70 text-sm font-semibold hover:bg-sidebar-accent/50 disabled:opacity-60">
              <RefreshCw className={cn('w-4 h-4', isRefreshing && 'animate-spin')} />
              {t('models.refresh')}
            </button>
          </>
        )}
      />

      <div className="flex-1 min-h-0 grid grid-cols-[268px_1fr]">
        <div className="border-r border-border/30 min-h-0 flex flex-col">
          <div className="p-3 pb-2 shrink-0">
            <div className="relative">
              <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-sidebar-foreground/35" />
              <input value={providerQuery} onChange={(e) => setProviderQuery(e.target.value)} placeholder={t('models.searchProviders')} autoComplete="off" autoCorrect="off" autoCapitalize="none" spellCheck={false} className="w-full h-9 pl-9 pr-3 rounded-lg border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70" />
            </div>
          </div>
          <div className="relative flex-1 min-h-0">
            <div ref={providerScrollRef} className="chat-input-scroll absolute inset-0 overflow-y-auto px-3 pb-3">
              <ProviderSection
                title={t('models.sections.custom')}
                count={groupedProviders.custom.length}
                open={customOpen}
                onToggle={() => setCustomOpen((open) => !open)}
              >
                {groupedProviders.custom.map((provider) => (
                  <ProviderListItem key={provider.id} provider={provider} selected={selectedProvider?.id === provider.id} onSelect={() => setSelectedProviderID(provider.id)} />
                ))}
              </ProviderSection>
              <ProviderSection
                title={t('models.sections.configured')}
                count={groupedProviders.configured.length}
                open={configuredOpen}
                onToggle={() => setConfiguredOpen((open) => !open)}
              >
                {groupedProviders.configured.map((provider) => (
                  <ProviderListItem key={provider.id} provider={provider} selected={selectedProvider?.id === provider.id} onSelect={() => setSelectedProviderID(provider.id)} />
                ))}
              </ProviderSection>
              <ProviderSection
                title={t('models.sections.environment')}
                count={groupedProviders.environment.length}
                open={environmentOpen}
                onToggle={() => setEnvironmentOpen((open) => !open)}
              >
                {groupedProviders.environment.map((provider) => (
                  <ProviderListItem key={provider.id} provider={provider} selected={selectedProvider?.id === provider.id} onSelect={() => setSelectedProviderID(provider.id)} />
                ))}
              </ProviderSection>
              <ProviderSection
                title={t('models.sections.available')}
                count={groupedProviders.available.length}
                open={availableOpen}
                onToggle={() => setAvailableOpen((open) => !open)}
              >
                {groupedProviders.available.map((provider) => (
                  <ProviderListItem key={provider.id} provider={provider} selected={selectedProvider?.id === provider.id} onSelect={() => setSelectedProviderID(provider.id)} />
                ))}
              </ProviderSection>
              {filteredProviders.length === 0 && (
                <div className="px-2 py-8 text-center text-sm text-sidebar-foreground/45">{t('models.empty.noProvidersFound')}</div>
              )}
            </div>
            <OverlayScrollbar targetRef={providerScrollRef} />
          </div>
        </div>

        <div className="min-w-0 flex min-h-0 flex-col">
          {!selectedProvider ? (
            <div className="h-full flex items-center justify-center text-sidebar-foreground/50">{t('models.empty.noProvidersLoaded')}</div>
          ) : (
            <>
              <div className="shrink-0 px-6 pt-5 pb-3 space-y-4">
                <div className="flex items-center justify-between gap-4">
                  <div className="min-w-0">
                    <div className="flex min-w-0 items-center gap-2">
                      <h2 className="truncate text-lg font-semibold text-sidebar-foreground">{selectedProvider.name}</h2>
                      {selectedIsCustom && <span className="shrink-0 rounded-md bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-500">{t('models.badges.custom')}</span>}
                    </div>
                    <p className="text-xs text-sidebar-foreground/45 mt-1">
                      {t('models.modelStats', { total: selectedProvider.models.length, usable: usableModelCount })}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <div className="relative w-72">
                      <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-sidebar-foreground/35" />
                      <input value={modelQuery} onChange={(e) => setModelQuery(e.target.value)} placeholder={t('models.searchModels')} autoComplete="off" autoCorrect="off" autoCapitalize="none" spellCheck={false} className="w-full h-9 pl-9 pr-3 rounded-lg border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70" />
                    </div>
                    {selectedIsCustom && (
                      <>
                        <button
                          onClick={() => {
                            setEditingCustom(null)
                            setCustomDialogOpen(true)
                          }}
                          className="flex h-9 items-center gap-2 rounded-lg bg-sidebar-accent px-3 text-sm font-semibold text-sidebar-foreground hover:bg-sidebar-accent/80"
                        >
                          <Plus className="h-4 w-4" />
                          {t('models.addModel')}
                        </button>
                        <button
                          onClick={() => setDeleteProviderTarget(selectedProvider)}
                          className="flex h-9 w-9 items-center justify-center rounded-lg border border-red-500/20 text-red-500 hover:bg-red-500/10"
                          title={t('models.deleteProvider.title')}
                        >
                          <Trash2 className="h-4 w-4" />
                        </button>
                      </>
                    )}
                  </div>
                </div>
                {selectedIsCustom ? (
                  <CustomProviderStrip provider={selectedProvider} />
                ) : (
                  <ProviderAuthPanel provider={selectedProvider} authDraft={authDraft} setAuthDraft={setAuthDraft} onSave={saveKey} onDisconnect={() => setDisconnectProviderTarget(selectedProvider)} />
                )}
              </div>
              <div className="relative min-h-0 flex-1">
                <div ref={modelScrollRef} className="chat-input-scroll absolute inset-0 overflow-y-auto px-6 pb-6 pt-2">
                  <div className="overflow-hidden rounded-lg border border-border/35 bg-background">
                    {filteredModels.map((model) => {
                      const ref: ModelRefJSON = { provider_id: selectedProvider.id, model_id: model.id }
                      const active = modelRefToString(activeModelRef) === modelRefToString(ref)
                      return (
                        <ModelRow
                          key={model.id}
                          provider={selectedProvider}
                          model={model}
                          active={active}
                          onSetDefault={async () => {
                            const success = await handleSetActiveModelRef(ref)
                            toast[success ? 'success' : 'error'](success ? t('models.toast.defaultModelUpdated') : t('models.toast.defaultModelFailed'))
                          }}
                          onEdit={model.custom ? () => {
                            setEditingCustom({ provider: selectedProvider, model })
                            setCustomDialogOpen(true)
                          } : undefined}
                          onDelete={model.custom ? () => setDeleteCustomTarget({ provider: selectedProvider, model }) : undefined}
                        />
                      )
                    })}
                    {filteredModels.length === 0 && (
                      <div className="px-4 py-10 text-center text-sm text-sidebar-foreground/45">
                        {selectedProvider.models.length === 0 ? t('models.empty.noModels') : t('models.empty.noModelsFound')}
                      </div>
                    )}
                  </div>
                </div>
                <OverlayScrollbar targetRef={modelScrollRef} />
              </div>
            </>
          )}
        </div>
      </div>
      <CustomProviderDialog
        open={providerDialogOpen}
        onClose={() => setProviderDialogOpen(false)}
        onSave={async (req) => {
          const success = await handleUpsertCustomProvider(req)
          if (success) {
            setSelectedProviderID(req.provider_id)
            setProviderDialogOpen(false)
          }
          toast[success ? 'success' : 'error'](success ? t('models.toast.customProviderSaved') : t('models.toast.customProviderSaveFailed'))
          return success
        }}
      />
      <CustomModelDialog
        open={customDialogOpen}
        provider={selectedIsCustom ? selectedProvider : undefined}
        editing={editingCustom}
        onClose={() => {
          setCustomDialogOpen(false)
          setEditingCustom(null)
        }}
        onSave={async (req) => {
          const success = await handleUpsertCustomModel(req)
          if (success) {
            setSelectedProviderID(req.provider_id)
            setCustomDialogOpen(false)
            setEditingCustom(null)
          }
          toast[success ? 'success' : 'error'](success ? t('models.toast.customModelSaved') : t('models.toast.customModelSaveFailed'))
          return success
        }}
      />
      <ConfirmDialog
        open={deleteProviderTarget !== null}
        title={t('models.deleteProvider.title')}
        description={deleteProviderTarget ? t('models.deleteProvider.description', { provider: deleteProviderTarget.name, count: deleteProviderTarget.models.length }) : ''}
        confirmLabel={t('models.deleteProvider.confirm')}
        onConfirm={async () => {
          if (!deleteProviderTarget) return
          const provider = deleteProviderTarget
          const success = await handleDeleteCustomProvider({ provider_id: provider.id })
          if (success) {
            setDeleteProviderTarget(null)
            setEditingCustom(null)
            setCustomDialogOpen(false)
          }
          toast[success ? 'success' : 'error'](success ? t('models.toast.customProviderDeleted') : t('models.toast.customProviderDeleteFailed'))
        }}
        onCancel={() => setDeleteProviderTarget(null)}
      />
      <ConfirmDialog
        open={deleteCustomTarget !== null}
        title={t('models.delete.title')}
        description={deleteCustomTarget ? t('models.delete.description', { provider: deleteCustomTarget.provider.id, model: deleteCustomTarget.model.id }) : ''}
        confirmLabel={t('models.delete.confirm')}
        onConfirm={async () => {
          if (!deleteCustomTarget) return
          const { provider, model } = deleteCustomTarget
          const success = await handleDeleteCustomModel({ provider_id: provider.id, model_id: model.id })
          if (success && editingCustom?.provider.id === provider.id && editingCustom.model.id === model.id) {
            setEditingCustom(null)
          }
          setDeleteCustomTarget(null)
          toast[success ? 'success' : 'error'](success ? t('models.toast.customModelDeleted') : t('models.toast.customModelDeleteFailed'))
        }}
        onCancel={() => setDeleteCustomTarget(null)}
      />
      <ConfirmDialog
        open={disconnectProviderTarget !== null}
        title={t('models.auth.disconnectTitle')}
        description={disconnectProviderTarget ? t('models.auth.disconnectDescription', { provider: disconnectProviderTarget.name }) : ''}
        confirmLabel={t('models.auth.disconnectConfirm')}
        onConfirm={async () => {
          if (!disconnectProviderTarget) return
          const provider = disconnectProviderTarget
          setDisconnectProviderTarget(null)
          await disconnectProvider(provider)
        }}
        onCancel={() => setDisconnectProviderTarget(null)}
      />
    </div>
  )
}

function PersonalizationSettings({ memoryAutoExtract, onMemoryAutoExtractChange }: { memoryAutoExtract: boolean; onMemoryAutoExtractChange: (enabled: boolean) => Promise<void> }) {
  const { t } = useTranslation('settings')
  const toast = useToast()
  const [content, setContent] = useState('')
  const [instructionsPath, setInstructionsPath] = useState('')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [resettingMemory, setResettingMemory] = useState(false)
  const [resetMemoryOpen, setResetMemoryOpen] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setError('')
    getGlobalInstructions()
      .then((result) => {
        if (cancelled) return
        if (!result.success) {
          setError(t('instructions.loadFailed'))
          setContent('')
          setInstructionsPath(result.path || '')
          return
        }
        setContent(result.content || '')
        setInstructionsPath(result.path || '')
      })
      .catch(() => {
        if (cancelled) return
        setError(t('instructions.loadFailed'))
        setContent('')
        setInstructionsPath('')
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [t])

  const save = async () => {
    if (saving) return
    setSaving(true)
    setError('')
    try {
      const result = await saveGlobalInstructions(content)
      if (!result.success) {
        setError(t('instructions.saveFailed'))
        toast.error(t('instructions.saveFailed'))
        return
      }
      setInstructionsPath(result.path || instructionsPath)
      toast.success(t('instructions.saved'))
    } catch {
      setError(t('instructions.saveFailed'))
      toast.error(t('instructions.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <SettingsPage
        title={t('personalization.title')}
        description={t('personalization.description')}
        maxWidth="max-w-4xl"
        contentClassName="space-y-10"
      >
        <section className="space-y-4">
          <div className="min-w-0">
            <h2 className="text-base font-semibold text-sidebar-foreground">{t('instructions.title')}</h2>
            <div className="mt-1 flex items-center gap-1.5 text-sm text-sidebar-foreground/50">
              <span>{t('instructions.description')}</span>
              {instructionsPath ? <HintTooltip hint={instructionsPath} align="start" icon="info" label={t('instructions.pathTooltip')} size="md" /> : null}
            </div>
          </div>

          <div className="relative">
            {error && (
              <div className="mb-3 rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-600">
                {error}
              </div>
            )}
            <textarea
              value={content}
              onChange={(event) => setContent(event.target.value)}
              disabled={loading || saving}
              spellCheck={false}
              className="h-60 w-full resize-y rounded-lg border border-border/45 bg-background p-4 font-mono text-sm leading-6 text-sidebar-foreground outline-none transition-colors placeholder:text-sidebar-foreground/35 focus:border-border/70 disabled:opacity-60"
              placeholder={loading ? t('instructions.loading') : '# Global Instructions'}
            />
            <div className="mt-3 flex justify-end">
              <button
                onClick={() => void save()}
                disabled={loading || saving}
                className="h-9 min-w-[72px] rounded-lg bg-sidebar-accent px-4 text-sm font-semibold text-sidebar-foreground transition-colors hover:bg-sidebar-accent/80 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {saving ? t('instructions.saving') : t('instructions.save')}
              </button>
            </div>
          </div>
        </section>

        <section className="space-y-4">
          <div>
            <h2 className="text-base font-semibold text-sidebar-foreground">{t('memory.title')}</h2>
            <p className="mt-1 text-sm text-sidebar-foreground/50">{t('memory.description')}</p>
          </div>
          <div className="rounded-lg border border-border/35 bg-background p-2">
            <PersonalizationSettingRow icon={<Brain className="w-4 h-4" />} title={t('memory.autoExtract.label')} titleHint={t('memory.autoExtract.tooltip')} description={t('memory.autoExtract.description')}>
              <ToggleSwitch checked={memoryAutoExtract} onChange={() => void onMemoryAutoExtractChange(!memoryAutoExtract)} />
            </PersonalizationSettingRow>
            <PersonalizationSettingRow icon={<Trash2 className="w-4 h-4" />} title={t('memory.reset.label')} description={t('memory.reset.description')}>
              <button
                type="button"
                onClick={() => setResetMemoryOpen(true)}
                disabled={resettingMemory}
                className="h-8 rounded-lg bg-red-500/10 px-3 text-sm font-semibold text-red-500 transition-colors hover:bg-red-500/15 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {resettingMemory ? t('memory.reset.resetting') : t('memory.reset.button')}
              </button>
            </PersonalizationSettingRow>
          </div>
        </section>
      </SettingsPage>
      <ConfirmDialog
        open={resetMemoryOpen}
        title={t('memory.reset.confirmTitle')}
        description={t('memory.reset.confirmDescription')}
        confirmLabel={t('memory.reset.confirmButton')}
        onConfirm={async () => {
          if (resettingMemory) return
          setResettingMemory(true)
          try {
            const result = await resetMemory()
            if (result?.success === false) {
              toast.error(result.error || t('memory.reset.failed'))
              return
            }
            toast.success(t('memory.reset.success'))
            setResetMemoryOpen(false)
          } catch {
            toast.error(t('memory.reset.failed'))
          } finally {
            setResettingMemory(false)
          }
        }}
        onCancel={() => {
          if (!resettingMemory) setResetMemoryOpen(false)
        }}
      />
    </>
  )
}

function ArchiveSettings({ chats, projects, onUnarchiveChat, onDeleteChat }: { chats: ChatInfo[]; projects: ProjectInfo[]; onUnarchiveChat?: (chatId: string) => void; onDeleteChat?: (chatId: string) => void }) {
  const { t, i18n } = useTranslation('settings')
  const [deleteTarget, setDeleteTarget] = useState<ChatInfo | null>(null)
  const [deleteAllOpen, setDeleteAllOpen] = useState(false)
  const archivedChats = useMemo(() => {
    return chats
      .filter((chat) => Boolean(chat.archivedAt))
      .sort((a, b) => new Date(b.archivedAt || b.updatedAt || b.createdAt).getTime() - new Date(a.archivedAt || a.updatedAt || a.createdAt).getTime())
  }, [chats])
  const projectById = useMemo(() => new Map(projects.map((project) => [project.id, project])), [projects])

  const formatChatDate = (value?: string) => {
    if (!value) return ''
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return ''
    return new Intl.DateTimeFormat(i18n.language, {
      year: 'numeric',
      month: 'long',
      day: 'numeric',
      hour: 'numeric',
      minute: '2-digit',
    }).format(date)
  }

  const sourceName = (chat: ChatInfo) => {
    if (chat.sessionType === 'project') {
      return projectById.get(chat.projectId || '')?.name || chat.projectPath || t('archive.project')
    }
    return t('archive.chat')
  }

  const deleteChat = async (chat: ChatInfo) => {
    await onDeleteChat?.(chat.id)
    setDeleteTarget(null)
  }

  const deleteAll = async () => {
    for (const chat of archivedChats) {
      await onDeleteChat?.(chat.id)
    }
    setDeleteAllOpen(false)
  }

  return (
    <>
      <SettingsPage
        title={t('archive.title')}
        description={t('archive.description')}
        maxWidth="max-w-5xl"
        actions={archivedChats.length > 0 ? (
          <button
            onClick={() => setDeleteAllOpen(true)}
            className="h-9 rounded-lg bg-red-500/10 px-3 text-sm font-semibold text-red-500 transition-colors hover:bg-red-500/15"
          >
            {t('archive.deleteAll')}
          </button>
        ) : undefined}
      >
        {archivedChats.length === 0 ? (
          <div className="rounded-lg border border-dashed border-border/50 bg-sidebar/20 px-6 py-14 text-center">
            <Archive className="mx-auto mb-3 h-7 w-7 text-sidebar-foreground/30" />
            <div className="text-sm font-medium text-sidebar-foreground/70">{t('archive.emptyTitle')}</div>
            <p className="mx-auto mt-1 max-w-sm text-xs leading-5 text-sidebar-foreground/45">{t('archive.emptyDescription')}</p>
          </div>
        ) : (
          <div className="overflow-hidden rounded-lg border border-border/35 bg-background">
            {archivedChats.map((chat) => (
              <div key={chat.id} className="flex min-w-0 items-center gap-4 border-b border-border/30 px-4 py-4 last:border-b-0">
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-semibold text-sidebar-foreground">
                    {chat.title || t('archive.untitled')}
                  </div>
                  <div className="mt-1 truncate text-xs text-sidebar-foreground/45">
                    {formatChatDate(chat.archivedAt || chat.updatedAt || chat.createdAt)}
                    <span className="px-1.5">·</span>
                    {sourceName(chat)}
                  </div>
                </div>
                <button
                  onClick={() => setDeleteTarget(chat)}
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-sidebar-foreground/35 transition-colors hover:bg-red-500/10 hover:text-red-500"
                  title={t('archive.delete')}
                >
                  <Trash2 className="h-4 w-4" />
                </button>
                <button
                  onClick={() => onUnarchiveChat?.(chat.id)}
                  className="h-9 shrink-0 rounded-lg bg-sidebar-accent px-3 text-sm font-semibold text-sidebar-foreground transition-colors hover:bg-sidebar-accent/80"
                >
                  {t('archive.unarchive')}
                </button>
              </div>
            ))}
          </div>
        )}
      </SettingsPage>
      <ConfirmDialog
        open={deleteTarget !== null}
        title={t('archive.deleteTitle')}
        description={deleteTarget ? t('archive.deleteDescription', { title: deleteTarget.title || t('archive.untitled') }) : ''}
        confirmLabel={t('archive.deleteConfirm')}
        onConfirm={() => {
          if (deleteTarget) void deleteChat(deleteTarget)
        }}
        onCancel={() => setDeleteTarget(null)}
      />
      <ConfirmDialog
        open={deleteAllOpen}
        title={t('archive.deleteAllTitle')}
        description={t('archive.deleteAllDescription', { count: archivedChats.length })}
        confirmLabel={t('archive.deleteAllConfirm')}
        onConfirm={() => void deleteAll()}
        onCancel={() => setDeleteAllOpen(false)}
      />
    </>
  )
}

type MCPTransport = 'stdio' | 'http' | 'sse'
type MCPExposure = 'immediate' | 'deferred' | 'disabled'
type MCPCapabilityTab = 'tools' | 'resources' | 'prompts'

interface MCPJSONImportPreview {
  configs: types.McpServerConfig[]
  error: string
}

interface MCPCapabilitySnapshot {
  server: string
  tools: types.McpToolInfo[]
  resources: types.McpResourceInfo[]
  prompts: types.McpPromptInfo[]
  loading: boolean
  error: string
}

interface MCPServerDraft {
  name: string
  type: MCPTransport
  command: string
  args: string
  cwd: string
  url: string
  headers: string
  env: string
  envHeaders: string
  timeoutMs: string
  exposure: MCPExposure
  enabled: boolean
  trusted: boolean
  readOnlyTools: string
  oauthEnabled: boolean
  oauthClientId: string
  oauthClientSecret: string
  oauthScopes: string
  oauthAuthUrl: string
  oauthTokenUrl: string
  oauthRedirectUrl: string
}

const emptyMCPDraft: MCPServerDraft = {
  name: '',
  type: 'stdio',
  command: '',
  args: '',
  cwd: '',
  url: '',
  headers: '',
  env: '',
  envHeaders: '',
  timeoutMs: '30000',
  exposure: 'deferred',
  enabled: true,
  trusted: false,
  readOnlyTools: '',
  oauthEnabled: false,
  oauthClientId: '',
  oauthClientSecret: '',
  oauthScopes: '',
  oauthAuthUrl: '',
  oauthTokenUrl: '',
  oauthRedirectUrl: '',
}

const mcpImportExampleJSON = `{
  "mcpServers": {
    "example-server": {
      "command": "npx",
      "args": [
        "-y",
        "mcp-server-example"
      ]
    }
  }
}`

function MCPSettings() {
  const { t } = useTranslation('settings')
  const toast = useToast()
  const [servers, setServers] = useState<types.McpServerStatus[]>([])
  const [draft, setDraft] = useState<MCPServerDraft>(emptyMCPDraft)
  const [loading, setLoading] = useState(false)
  const [importDialogOpen, setImportDialogOpen] = useState(false)
  // When non-null the JSON import dialog seeds its textarea with this
  // payload (used by the gear button to edit a server whose source is "json",
  // so the user keeps editing it through the same JSON shape they used).
  const [importDialogPrefill, setImportDialogPrefill] = useState<string | null>(null)
  const [editorOpen, setEditorOpen] = useState(false)
  const [editingName, setEditingName] = useState('')
  const [busyName, setBusyName] = useState('')
  const [selectedServerName, setSelectedServerName] = useState('')
  const [capabilityTab, setCapabilityTab] = useState<MCPCapabilityTab>('tools')
  const [capabilityQuery, setCapabilityQuery] = useState('')
  const [capabilities, setCapabilities] = useState<Record<string, MCPCapabilitySnapshot>>({})
  const serverScrollRef = useRef<HTMLDivElement>(null)
  const capabilityScrollRef = useRef<HTMLDivElement>(null)
  const loadingCapabilitiesRef = useRef<Set<string>>(new Set())
  const autoLoadedCapabilitiesRef = useRef<Set<string>>(new Set())

  const refresh = async () => {
    setLoading(true)
    try {
      const serverList = await ListMCPServers('', '')
      setServers(serverList || [])
      setSelectedServerName((current) => current || serverList?.[0]?.name || '')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('mcp.toast.loadFailed'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void refresh()
  }, [])

  useEffect(() => {
    setSelectedServerName((current) => {
      if (current && servers.some((server) => server.name === current)) return current
      return servers[0]?.name || ''
    })
  }, [servers])

  useEffect(() => {
    const dispose = EventsOn('mcp:status_changed', (status: types.McpServerStatus) => {
      if (!status?.name) return
      setServers((current) => {
        const index = current.findIndex((server) => server.name === status.name)
        if (index < 0) return [...current, status]
        const next = [...current]
        next[index] = { ...next[index], ...status }
        return next
      })
    })
    return () => {
      dispose()
    }
  }, [])

  const resetCapabilities = (names: string | string[]) => {
    const list = Array.isArray(names) ? names : [names]
    list.forEach((name) => {
      loadingCapabilitiesRef.current.delete(name)
      autoLoadedCapabilitiesRef.current.delete(name)
    })
    setCapabilities((items) => {
      const next = { ...items }
      list.forEach((name) => delete next[name])
      return next
    })
  }

  const loadCapabilities = async (serverName: string, force = false) => {
    if (!serverName) return
    if (loadingCapabilitiesRef.current.has(serverName)) return
    const current = capabilities[serverName]
    if (!force && current) return
    const server = servers.find((item) => item.name === serverName)
    if (!server || !server.enabled || server.exposure === 'disabled' || server.state === 'auth_required') return
    if (!force && server.state !== 'connected') return
    loadingCapabilitiesRef.current.add(serverName)
    setCapabilities((items) => ({
      ...items,
      [serverName]: {
        server: serverName,
        tools: items[serverName]?.tools || [],
        resources: items[serverName]?.resources || [],
        prompts: items[serverName]?.prompts || [],
        loading: true,
        error: '',
      },
    }))
    try {
      if (force && server.state !== 'connected') {
        const connectResult = await ConnectMCPServer('', '', serverName)
        if (connectResult?.success === false) {
          throw new Error(String(connectResult.error || t('mcp.toast.connectFailed')))
        }
      }
      const tools = await ListMCPServerTools('', '', serverName, true)
      const resources = await ListMCPServerResources('', '', serverName)
      const prompts = await ListMCPServerPrompts('', '', serverName)
      setCapabilities((items) => ({
        ...items,
        [serverName]: {
          server: serverName,
          tools: tools || [],
          resources: resources || [],
          prompts: prompts || [],
          loading: false,
          error: '',
        },
      }))
      setServers((items) => items.map((server) => server.name === serverName ? {
        ...server,
        toolCount: tools?.length || 0,
        resourceCount: resources?.length || 0,
        promptCount: prompts?.length || 0,
      } : server))
    } catch (error) {
      setCapabilities((items) => ({
        ...items,
        [serverName]: {
          server: serverName,
          tools: items[serverName]?.tools || [],
          resources: items[serverName]?.resources || [],
          prompts: items[serverName]?.prompts || [],
          loading: false,
          error: error instanceof Error ? error.message : t('mcp.capabilities.loadFailed'),
        },
      }))
    } finally {
      loadingCapabilitiesRef.current.delete(serverName)
    }
  }

  useEffect(() => {
    const selected = servers.find((server) => server.name === selectedServerName)
    if (!selected || !selected.enabled || selected.exposure === 'disabled' || selected.state !== 'connected') return
    if (autoLoadedCapabilitiesRef.current.has(selected.name)) return
    autoLoadedCapabilitiesRef.current.add(selected.name)
    void loadCapabilities(selectedServerName)
  }, [selectedServerName, servers])

  const openCreate = () => {
    setEditingName('')
    setDraft(emptyMCPDraft)
    setImportDialogPrefill(null)
    setEditorOpen(true)
  }

  const openEdit = async (server: types.McpServerStatus) => {
    setEditingName(server.name)
    // Pick the editor that matches how this server was created:
    // - source "json"  → open the JSON import dialog pre-filled with a
    //   single-server mcpServers document, so edits stay in the same
    //   raw-JSON shape the user originally wrote.
    // - source "form" (or anything else) → open the structured form editor
    //   and pre-populate it from the stored config.
    if (server.source === 'json') {
      try {
        const config = await GetMCPServerConfig('', '', server.name)
        const document = buildMCPJSONDocument(server.name, config)
        setImportDialogPrefill(document)
        setImportDialogOpen(true)
      } catch (error) {
        toast.error(error instanceof Error ? error.message : t('mcp.toast.loadFailed'))
      }
      return
    }
    try {
      const config = await GetMCPServerConfig('', '', server.name)
      setImportDialogPrefill(null)
      setDraft(draftFromConfig(config, server))
    } catch {
      setImportDialogPrefill(null)
      setDraft({ ...emptyMCPDraft, name: server.name, type: normalizeMCPTransport(server.type), exposure: normalizeMCPExposure(server.exposure), enabled: server.enabled })
    }
    setEditorOpen(true)
  }

  const save = async () => {
    const name = draft.name.trim()
    if (!name) {
      toast.error(t('mcp.validation.nameRequired'))
      return
    }
    const config = types.McpServerConfig.createFrom({
      name,
      type: draft.type,
      command: draft.type === 'stdio' ? draft.command.trim() : '',
      args: splitShellLike(draft.args),
      cwd: draft.cwd.trim(),
      url: draft.type !== 'stdio' ? draft.url.trim() : '',
      headers: parseKeyValueLines(draft.headers),
      env: parseKeyValueLines(draft.env),
      envHeaders: parseKeyValueLines(draft.envHeaders),
      timeoutMs: Number(draft.timeoutMs) || 30000,
      enabled: draft.enabled,
      exposure: draft.exposure,
      trusted: draft.trusted,
      readOnlyTools: draft.readOnlyTools.split(/[\n,]/).map((item) => item.trim()).filter(Boolean),
      oauth: draft.oauthEnabled ? types.McpOAuthConfig.createFrom({
        enabled: true,
        clientId: draft.oauthClientId.trim(),
        clientSecret: draft.oauthClientSecret.trim(),
        scopes: draft.oauthScopes.split(/[\s,]+/).map((item) => item.trim()).filter(Boolean),
        authUrl: draft.oauthAuthUrl.trim(),
        tokenUrl: draft.oauthTokenUrl.trim(),
        redirectUrl: draft.oauthRedirectUrl.trim(),
      }) : undefined,
    })
    const result = await UpsertMCPServer(config)
    if (result?.success === false) {
      toast.error(String(result.error || t('mcp.toast.saveFailed')))
      return
    }
    resetCapabilities(name)
    toast.success(t('mcp.toast.saved'))
    setEditorOpen(false)
    await refresh()
  }

  const importServers = async (configs: types.McpServerConfig[], connectAfterSave: boolean) => {
    if (configs.length === 0) return
    const savedNames: string[] = []
    for (const config of configs) {
      const name = String(config.name || '').trim()
      if (!name) throw new Error(t('mcp.import.errors.nameRequired'))
      // Mark every imported server as source: 'json' so the gear button keeps
      // editing them through the JSON dialog instead of switching to the form
      // editor (which would lose the original raw shape).
      const result = await UpsertMCPServer(types.McpServerConfig.createFrom({ ...config, name, source: 'json' }))
      if (result?.success === false) {
        throw new Error(String(result.error || t('mcp.import.errors.saveServerFailed', { name })))
      }
      savedNames.push(name)
    }
    resetCapabilities(savedNames)
    let connectError = ''
    if (connectAfterSave) {
      for (const name of savedNames) {
        const result = await ConnectMCPServer('', '', name)
        if (result?.success === false && !connectError) {
          connectError = String(result.error || t('mcp.import.errors.connectServerFailed', { name }))
        }
      }
    }
    await refresh()
    if (connectError) {
      toast.error(t('mcp.toast.importConnectFailed', { count: savedNames.length, error: connectError }))
      return
    }
    toast.success(connectAfterSave ? t('mcp.toast.importedAndConnected', { count: savedNames.length }) : t('mcp.toast.imported', { count: savedNames.length }))
  }

  const remove = async (name: string) => {
    const result = await DeleteMCPServer(name)
    if (result?.success === false) {
      toast.error(String(result.error || t('mcp.toast.deleteFailed')))
      return
    }
    toast.success(t('mcp.toast.deleted'))
    if (editingName === name) setEditorOpen(false)
    resetCapabilities(name)
    await refresh()
  }

  const connect = async (action: 'connect' | 'disconnect', name: string) => {
    if (!name) return
    const fn = action === 'connect' ? ConnectMCPServer : DisconnectMCPServer
    setBusyName(name)
    try {
      resetCapabilities(name)
      const result = await fn('', '', name)
      if (result?.success === false) {
        toast.error(String(result.error || t(action === 'connect' ? 'mcp.toast.connectFailed' : 'mcp.toast.disconnectFailed')))
        return
      }
      await refresh()
    } finally {
      setBusyName('')
    }
  }

  const toggle = async (server: types.McpServerStatus) => {
    const name = String(server.name || '').trim()
    if (!name) return
    const nextEnabled = !server.enabled
    setBusyName(name)
    try {
      let config: types.McpServerConfig
      try {
        config = await GetMCPServerConfig('', '', name)
      } catch {
        config = types.McpServerConfig.createFrom({
          name,
          type: normalizeMCPTransport(server.type),
          exposure: normalizeMCPExposure(server.exposure),
        })
      }
      const result = await UpsertMCPServer(types.McpServerConfig.createFrom({ ...config, name, enabled: nextEnabled }))
      if (result?.success === false) {
        toast.error(String(result.error || t('mcp.toast.updateFailed')))
        return
      }
      resetCapabilities(name)
      if (nextEnabled) {
        const connectResult = await ConnectMCPServer('', '', name)
        if (connectResult?.success === false) {
          toast.error(String(connectResult.error || t('mcp.toast.enabledConnectFailed')))
        }
      } else {
        const disconnectResult = await DisconnectMCPServer('', '', name)
        if (disconnectResult?.success === false) {
          toast.error(String(disconnectResult.error || t('mcp.toast.disabledDisconnectFailed')))
        }
      }
      await refresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('mcp.toast.updateFailed'))
    } finally {
      setBusyName('')
    }
  }

  const auth = async (name: string) => {
    if (!name) return
    setBusyName(name)
    try {
      const result = await StartMCPAuth('', '', name)
      if (result?.status === 'connected') {
        toast.success(result.message || t('mcp.toast.authenticated'))
        resetCapabilities(name)
      } else {
        toast.info(result?.message || t('mcp.toast.oauthStarted'))
      }
      await refresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('mcp.toast.authStartFailed'))
    } finally {
      setBusyName('')
    }
  }

  const logout = async (name: string) => {
    if (!name) return
    try {
      const result = await LogoutMCPServer('', '', name)
      resetCapabilities(name)
      toast.success(result?.message || t('mcp.toast.loggedOut'))
      await refresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('mcp.toast.logoutFailed'))
    }
  }

  const selectedServer = servers.find((server) => server.name === selectedServerName) || servers[0]
  const selectedSnapshot = selectedServer ? capabilities[selectedServer.name] : undefined
  const selectedCounts = {
    tools: selectedSnapshot?.tools.length ?? selectedServer?.toolCount ?? 0,
    resources: selectedSnapshot?.resources.length ?? selectedServer?.resourceCount ?? 0,
    prompts: selectedSnapshot?.prompts.length ?? selectedServer?.promptCount ?? 0,
  }
  const normalizedCapabilityQuery = capabilityQuery.trim().toLowerCase()
  const visibleTools = (selectedSnapshot?.tools || []).filter((tool) => mcpCapabilityMatches(normalizedCapabilityQuery, tool.name, tool.originalName, tool.description, tool.exposure))
  const visibleResources = (selectedSnapshot?.resources || []).filter((resource) => mcpCapabilityMatches(normalizedCapabilityQuery, resource.name, resource.title, resource.description, resource.uri, resource.mimeType))
  const visiblePrompts = (selectedSnapshot?.prompts || []).filter((prompt) => mcpCapabilityMatches(normalizedCapabilityQuery, prompt.name, prompt.title, prompt.description, prompt.commandName))
  const selectedBusy = Boolean(selectedServer && busyName === selectedServer.name)
  const selectedCanConnect = Boolean(selectedServer?.enabled && selectedServer.state !== 'connected' && selectedServer.state !== 'auth_required')
  const selectedCanDisconnect = Boolean(selectedServer?.enabled && selectedServer.state === 'connected')
  const selectedStatus = selectedServer ? mcpConnectionStatus(selectedServer, t) : undefined

  return (
    <>
      <div className="flex min-h-0 flex-1 flex-col">
        <SettingsHeader
          title={t('mcp.title')}
          description={t('mcp.description')}
          maxWidth="max-w-6xl"
          actions={(
            <>
              <button onClick={() => setImportDialogOpen(true)} className="h-9 px-3 rounded-lg border border-border/40 text-sm font-medium text-sidebar-foreground/70 hover:bg-sidebar-accent/50">
                {t('mcp.importJson')}
              </button>
              <button onClick={openCreate} className="h-9 px-3 rounded-lg bg-sidebar-accent text-sm font-semibold text-sidebar-foreground hover:bg-sidebar-accent/80 flex items-center gap-1.5">
                <Plus className="h-4 w-4" />
                {t('mcp.addServer')}
              </button>
              <Tooltip content={t('mcp.refresh')} position="bottom" containerClassName="shrink-0">
                <button onClick={refresh} disabled={loading} aria-label={t('mcp.refresh')} className="h-9 w-9 rounded-lg border border-border/40 text-sidebar-foreground/70 hover:bg-sidebar-accent/50 disabled:opacity-50 flex items-center justify-center">
                  <RefreshCw className={cn('w-4 h-4', loading && 'animate-spin')} />
                </button>
              </Tooltip>
            </>
          )}
        />
        {servers.length === 0 ? (
          <div className="min-h-0 flex-1 overflow-y-auto">
            <div className="mx-auto w-full max-w-6xl px-8 py-6">
              <div className="rounded-lg border border-dashed border-border/50 bg-sidebar/20 px-6 py-12 text-center">
                <div className="text-sm font-medium text-sidebar-foreground/70">{t('mcp.empty.title')}</div>
                <p className="mx-auto mt-1 max-w-sm text-xs leading-5 text-sidebar-foreground/45">{t('mcp.empty.description')}</p>
              </div>
            </div>
          </div>
        ) : (
          <div className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 px-8 py-6">
            <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 lg:grid-cols-[minmax(260px,0.9fr)_minmax(0,1.55fr)]">
              <div className="flex min-h-0 flex-col overflow-hidden rounded-lg border border-border/35 bg-sidebar/15">
                <div className="shrink-0 border-b border-border/25 px-4 py-3">
                  <div className="text-xs font-semibold uppercase tracking-normal text-sidebar-foreground/40">{t('mcp.servers.title')}</div>
                </div>
                <div className="relative min-h-0 flex-1">
                  <div ref={serverScrollRef} className="chat-input-scroll absolute inset-0 overflow-y-auto">
                    {servers.map((server) => {
                      const busy = busyName === server.name
                      const status = mcpConnectionStatus(server, t)
                      const snapshot = capabilities[server.name]
                      const counts = {
                        tools: snapshot?.tools.length ?? server.toolCount ?? 0,
                        resources: snapshot?.resources.length ?? server.resourceCount ?? 0,
                        prompts: snapshot?.prompts.length ?? server.promptCount ?? 0,
                      }
                      const selected = selectedServer?.name === server.name
                      return (
                        <div key={server.name} className={cn('flex items-center gap-3 border-b border-border/20 px-3 py-3 last:border-b-0', selected && 'bg-sidebar-accent/35')}>
                          <button onClick={() => setSelectedServerName(server.name)} className="min-w-0 flex-1 text-left">
                            <div className="flex min-w-0 items-center gap-2">
                              <span className="truncate text-sm font-medium text-sidebar-foreground">{server.name}</span>
                              <span className={cn('inline-flex h-5 shrink-0 items-center rounded-full px-2 text-[11px] font-semibold', status.className)}>
                                {status.label}
                              </span>
                            </div>
                            <div className="mt-1 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-sidebar-foreground/40">
                              <span>{server.type || 'stdio'}</span>
                              <span>{t(`mcp.exposure.${normalizeMCPExposure(server.exposure || '')}`)}</span>
                              <span>{t('mcp.capabilities.compactCounts', counts)}</span>
                            </div>
                          </button>
                          <ToggleSwitch checked={server.enabled} disabled={busy} onChange={() => void toggle(server)} />
                        </div>
                      )
                    })}
                  </div>
                  <OverlayScrollbar targetRef={serverScrollRef} />
                </div>
              </div>

              <div className="flex min-h-0 min-w-0 flex-col overflow-hidden rounded-lg border border-border/35 bg-sidebar/10">
                {selectedServer && selectedStatus ? (
                  <div className="flex min-h-0 flex-1 flex-col">
                    <div className="shrink-0 border-b border-border/25 px-5 py-4">
                      <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="min-w-0">
                          <div className="flex min-w-0 flex-wrap items-center gap-2">
                            <h3 className="truncate text-base font-semibold text-sidebar-foreground">{selectedServer.name}</h3>
                            <span className={cn('inline-flex h-5 items-center rounded-full px-2 text-[11px] font-semibold', selectedStatus.className)}>
                              {selectedStatus.label}
                            </span>
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-sidebar-foreground/42">
                            <span>{selectedServer.type || 'stdio'}</span>
                            <span>{t(`mcp.exposure.${normalizeMCPExposure(selectedServer.exposure || '')}`)}</span>
                            <span>{t('mcp.capabilities.summary', selectedCounts)}</span>
                          </div>
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          <Tooltip content={t('mcp.capabilities.refresh')} position="top" containerClassName="shrink-0">
                            <button onClick={() => void loadCapabilities(selectedServer.name, true)} disabled={selectedSnapshot?.loading || selectedServer.state === 'auth_required' || !selectedServer.enabled} aria-label={t('mcp.capabilities.refresh')} className="flex h-8 w-8 items-center justify-center rounded-lg text-sidebar-foreground/45 hover:bg-sidebar-accent/50 hover:text-sidebar-foreground/80 disabled:opacity-40">
                              <RefreshCw className={cn('h-4 w-4', selectedSnapshot?.loading && 'animate-spin')} />
                            </button>
                          </Tooltip>
                          {selectedServer.state === 'auth_required' && (
                            <Tooltip content={t('mcp.actions.authenticate')} position="top" containerClassName="shrink-0">
                              <button onClick={() => void auth(selectedServer.name)} disabled={selectedBusy} aria-label={t('mcp.actions.authenticate')} className="flex h-8 w-8 items-center justify-center rounded-lg text-amber-500 hover:bg-amber-500/10 disabled:opacity-50">
                                <KeyRound className="h-4 w-4" />
                              </button>
                            </Tooltip>
                          )}
                          {(selectedCanConnect || selectedCanDisconnect) && (
                            <Tooltip content={selectedCanDisconnect ? t('mcp.actions.disconnect') : t('mcp.actions.connect')} position="top" containerClassName="shrink-0">
                              <button
                                onClick={() => void connect(selectedCanDisconnect ? 'disconnect' : 'connect', selectedServer.name)}
                                disabled={selectedBusy || selectedServer.state === 'connecting'}
                                aria-label={selectedCanDisconnect ? t('mcp.actions.disconnect') : t('mcp.actions.connect')}
                                className={cn(
                                  'flex h-8 w-8 items-center justify-center rounded-lg hover:bg-sidebar-accent/50 disabled:opacity-50',
                                  selectedCanDisconnect ? 'text-emerald-500 hover:text-emerald-600' : 'text-sidebar-foreground/45 hover:text-sidebar-foreground/80'
                                )}
                              >
                                <PlugZap className="h-4 w-4" />
                              </button>
                            </Tooltip>
                          )}
                          <Tooltip content={t('mcp.actions.settings')} position="top" containerClassName="shrink-0">
                            <button onClick={() => void openEdit(selectedServer)} aria-label={t('mcp.actions.settings')} className="flex h-8 w-8 items-center justify-center rounded-lg text-sidebar-foreground/45 hover:bg-sidebar-accent/50 hover:text-sidebar-foreground/80">
                              <Settings className="h-4 w-4" />
                            </button>
                          </Tooltip>
                        </div>
                      </div>
                      {selectedServer.lastError && selectedServer.state !== 'auth_required' && (
                        <Tooltip content={selectedServer.lastError} position="bottom" containerClassName="mt-3 block min-w-0">
                          <div className="truncate rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-600">{selectedServer.lastError}</div>
                        </Tooltip>
                      )}
                    </div>

                    <div className="shrink-0 border-b border-border/25 px-5 py-3">
                      <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
                        <div className="inline-flex w-full rounded-lg border border-border/35 bg-sidebar/45 p-1 md:w-auto">
                          {([
                            ['tools', t('mcp.capabilities.tabs.tools'), selectedCounts.tools],
                            ['resources', t('mcp.capabilities.tabs.resources'), selectedCounts.resources],
                            ['prompts', t('mcp.capabilities.tabs.prompts'), selectedCounts.prompts],
                          ] as const).map(([tab, label, count]) => (
                            <button
                              key={tab}
                              onClick={() => setCapabilityTab(tab)}
                              className={cn('flex h-8 flex-1 items-center justify-center gap-1.5 rounded-md px-3 text-xs font-semibold text-sidebar-foreground/55 transition-colors md:flex-none', capabilityTab === tab && 'bg-background text-sidebar-foreground shadow-sm')}
                            >
                              <span>{label}</span>
                              <span className="text-[11px] text-sidebar-foreground/40">{count}</span>
                            </button>
                          ))}
                        </div>
                        <div className="relative w-full md:max-w-[260px]">
                          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-sidebar-foreground/35" />
                          <input value={capabilityQuery} onChange={(event) => setCapabilityQuery(event.target.value)} placeholder={t('mcp.capabilities.search')} className="h-9 w-full rounded-lg border border-border/35 bg-sidebar/45 pl-9 pr-3 text-sm text-sidebar-foreground outline-none placeholder:text-sidebar-foreground/35 focus:border-border/65" />
                        </div>
                      </div>
                    </div>

                    <div className="relative min-h-0 flex-1">
                      <div ref={capabilityScrollRef} className="chat-input-scroll absolute inset-0 overflow-y-auto p-5">
                        {!selectedServer.enabled ? (
                          <MCPCapabilityEmpty title={t('mcp.capabilities.disabledTitle')} description={t('mcp.capabilities.disabledDescription')} />
                        ) : selectedServer.exposure === 'disabled' ? (
                          <MCPCapabilityEmpty title={t('mcp.capabilities.hiddenTitle')} description={t('mcp.capabilities.hiddenDescription')} />
                        ) : selectedServer.state === 'auth_required' ? (
                          <MCPCapabilityEmpty title={t('mcp.capabilities.authTitle')} description={t('mcp.capabilities.authDescription')} action={<button onClick={() => void auth(selectedServer.name)} className="mt-3 h-9 rounded-lg bg-sidebar-accent px-3 text-xs font-semibold text-sidebar-foreground hover:bg-sidebar-accent/80">{t('mcp.actions.authenticate')}</button>} />
                        ) : selectedSnapshot?.loading ? (
                          <MCPCapabilityEmpty title={t('mcp.capabilities.loadingTitle')} description={t('mcp.capabilities.loadingDescription')} />
                        ) : selectedSnapshot?.error ? (
                          <MCPCapabilityEmpty title={t('mcp.capabilities.errorTitle')} description={selectedSnapshot.error} action={<button onClick={() => void loadCapabilities(selectedServer.name, true)} className="mt-3 h-9 rounded-lg border border-border/40 px-3 text-xs font-semibold text-sidebar-foreground/70 hover:bg-sidebar-accent/50">{t('mcp.capabilities.refresh')}</button>} />
                        ) : capabilityTab === 'tools' ? (
                          visibleTools.length > 0 ? <MCPToolList items={visibleTools} /> : <MCPCapabilityEmpty title={t('mcp.capabilities.emptyToolsTitle')} description={normalizedCapabilityQuery ? t('mcp.capabilities.emptySearch') : t('mcp.capabilities.emptyToolsDescription')} />
                        ) : capabilityTab === 'resources' ? (
                          visibleResources.length > 0 ? <MCPResourceList items={visibleResources} /> : <MCPCapabilityEmpty title={t('mcp.capabilities.emptyResourcesTitle')} description={normalizedCapabilityQuery ? t('mcp.capabilities.emptySearch') : t('mcp.capabilities.emptyResourcesDescription')} />
                        ) : (
                          visiblePrompts.length > 0 ? <MCPPromptList items={visiblePrompts} /> : <MCPCapabilityEmpty title={t('mcp.capabilities.emptyPromptsTitle')} description={normalizedCapabilityQuery ? t('mcp.capabilities.emptySearch') : t('mcp.capabilities.emptyPromptsDescription')} />
                        )}
                      </div>
                      <OverlayScrollbar targetRef={capabilityScrollRef} />
                    </div>
                  </div>
                ) : (
                  <MCPCapabilityEmpty title={t('mcp.capabilities.noSelectionTitle')} description={t('mcp.capabilities.noSelectionDescription')} />
                )}
              </div>
            </div>
          </div>
        )}
      </div>
      <MCPServerEditorDialog
        open={editorOpen}
        editing={Boolean(editingName)}
        draft={draft}
        setDraft={setDraft}
        onClose={() => setEditorOpen(false)}
        onSave={save}
        onDelete={editingName ? () => remove(editingName) : undefined}
        onLogout={editingName ? () => logout(editingName) : undefined}
      />
      <MCPJSONImportDialog
        open={importDialogOpen}
        onClose={() => {
          setImportDialogOpen(false)
          setImportDialogPrefill(null)
        }}
        onImport={importServers}
        initialRaw={importDialogPrefill ?? undefined}
      />
    </>
  )
}

function ToggleSwitch({ checked, disabled, onChange }: { checked: boolean; disabled?: boolean; onChange: () => void }) {
  return (
    <button
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={onChange}
      className={cn('relative h-6 w-10 shrink-0 rounded-full transition-colors disabled:opacity-50', checked ? 'bg-sky-500' : 'bg-sidebar-foreground/20')}
    >
      <span className={cn('absolute top-0.5 left-0.5 h-5 w-5 rounded-full bg-white shadow-sm transition-transform', checked && 'translate-x-4')} />
    </button>
  )
}

function MCPCapabilityEmpty({ title, description, action }: { title: string; description: string; action?: ReactNode }) {
  return (
    <div className="flex min-h-[280px] flex-col items-center justify-center rounded-lg border border-dashed border-border/40 px-6 py-10 text-center">
      <div className="text-sm font-semibold text-sidebar-foreground/65">{title}</div>
      <p className="mt-1 max-w-sm text-xs leading-5 text-sidebar-foreground/42">{description}</p>
      {action}
    </div>
  )
}

function MCPToolList({ items }: { items: types.McpToolInfo[] }) {
  return (
    <div className="divide-y divide-border/25 overflow-hidden rounded-lg border border-border/30 bg-sidebar/20">
      {items.map((tool) => (
        <div key={tool.name} className="px-4 py-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="truncate font-mono text-sm font-semibold text-sidebar-foreground">{tool.originalName || tool.name}</span>
            {tool.readOnly && <span className="rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-semibold text-emerald-600">read-only</span>}
            <span className="rounded-full bg-sidebar-accent/60 px-2 py-0.5 text-[11px] font-medium text-sidebar-foreground/45">{tool.exposure}</span>
          </div>
          {tool.name !== tool.originalName && <div className="mt-1 truncate font-mono text-[11px] text-sidebar-foreground/35">{tool.name}</div>}
          {tool.description && <p className="mt-2 line-clamp-2 text-xs leading-5 text-sidebar-foreground/50">{tool.description}</p>}
        </div>
      ))}
    </div>
  )
}

function MCPResourceList({ items }: { items: types.McpResourceInfo[] }) {
  return (
    <div className="divide-y divide-border/25 overflow-hidden rounded-lg border border-border/30 bg-sidebar/20">
      {items.map((resource) => {
        const title = resource.title || resource.name || resource.uri
        return (
          <div key={resource.uri} className="px-4 py-3">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="truncate text-sm font-semibold text-sidebar-foreground">{title}</span>
              {resource.mimeType && <span className="rounded-full bg-sidebar-accent/60 px-2 py-0.5 text-[11px] font-medium text-sidebar-foreground/45">{resource.mimeType}</span>}
            </div>
            <Tooltip content={resource.uri} position="bottom" containerClassName="mt-1 block min-w-0">
              <div className="truncate font-mono text-[11px] text-sidebar-foreground/35">{resource.uri}</div>
            </Tooltip>
            {resource.description && <p className="mt-2 line-clamp-2 text-xs leading-5 text-sidebar-foreground/50">{resource.description}</p>}
          </div>
        )
      })}
    </div>
  )
}

function MCPPromptList({ items }: { items: types.McpPromptInfo[] }) {
  return (
    <div className="divide-y divide-border/25 overflow-hidden rounded-lg border border-border/30 bg-sidebar/20">
      {items.map((prompt) => {
        const args = prompt.arguments || []
        return (
          <div key={prompt.commandName || `${prompt.server}:${prompt.name}`} className="px-4 py-3">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="truncate text-sm font-semibold text-sidebar-foreground">{prompt.title || prompt.name}</span>
              {args.length > 0 && <span className="rounded-full bg-sidebar-accent/60 px-2 py-0.5 text-[11px] font-medium text-sidebar-foreground/45">{args.length} args</span>}
            </div>
            <div className="mt-1 truncate font-mono text-[11px] text-sidebar-foreground/35">{prompt.commandName || prompt.name}</div>
            {prompt.description && <p className="mt-2 line-clamp-2 text-xs leading-5 text-sidebar-foreground/50">{prompt.description}</p>}
          </div>
        )
      })}
    </div>
  )
}

function mcpCapabilityMatches(query: string, ...values: Array<string | undefined>) {
  if (!query) return true
  return values.some((value) => String(value || '').toLowerCase().includes(query))
}

function MCPServerEditorDialog({ open, editing, draft, setDraft, onClose, onSave, onDelete, onLogout }: { open: boolean; editing: boolean; draft: MCPServerDraft; setDraft: React.Dispatch<React.SetStateAction<MCPServerDraft>>; onClose: () => void; onSave: () => Promise<void>; onDelete?: () => Promise<void>; onLogout?: () => Promise<void> }) {
  const { t } = useTranslation('settings')
  const [saving, setSaving] = useState(false)

  const submit = async () => {
    setSaving(true)
    try {
      await onSave()
    } finally {
      setSaving(false)
    }
  }

  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div
            className="fixed inset-0 z-[9998] bg-black/25 backdrop-blur-[1px]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
            onClick={onClose}
          />
          <div className="fixed inset-0 z-[9999] flex items-center justify-center p-5 pointer-events-none">
            <motion.div
              role="dialog"
              aria-modal="true"
              className="pointer-events-auto flex max-h-[88vh] w-full max-w-[760px] flex-col overflow-hidden rounded-2xl border border-border/70 bg-background shadow-[0_24px_80px_rgba(15,23,42,0.22)]"
              initial={{ opacity: 0, y: 14, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 10, scale: 0.98 }}
              transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
            >
              <div className="flex items-center justify-between gap-4 border-b border-border/35 px-6 py-5">
                <div className="min-w-0">
                  <h2 className="text-lg font-semibold text-sidebar-foreground">{editing ? t('mcp.editor.editTitle', { name: draft.name || t('mcp.editor.serverFallback') }) : t('mcp.editor.addTitle')}</h2>
                  <p className="mt-1 text-xs text-sidebar-foreground/45">{t('mcp.editor.description')}</p>
                </div>
                <button onClick={onClose} className="flex h-9 w-9 items-center justify-center rounded-xl bg-sidebar-accent/60 text-sidebar-foreground/55 hover:bg-sidebar-accent hover:text-sidebar-foreground">
                  <X className="h-4 w-4" />
                </button>
              </div>
              <div className="min-h-0 flex-1 overflow-y-auto p-6">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <MCPField label={t('mcp.fields.name')} value={draft.name} onChange={(value) => setDraft((item) => ({ ...item, name: value }))} placeholder="filesystem" />
                  <label className="space-y-1.5">
                    <span className="text-xs font-medium text-sidebar-foreground/60">{t('mcp.fields.transport')}</span>
                    <select value={draft.type} onChange={(e) => setDraft((item) => ({ ...item, type: normalizeMCPTransport(e.target.value) }))} className="w-full h-10 px-3 rounded-xl border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70">
                      <option value="stdio">stdio</option>
                      <option value="http">streamable http</option>
                      <option value="sse">sse</option>
                    </select>
                  </label>
                  {draft.type === 'stdio' ? (
                    <>
                      <MCPField label={t('mcp.fields.command')} value={draft.command} onChange={(value) => setDraft((item) => ({ ...item, command: value }))} placeholder="npx" />
                      <MCPField label={t('mcp.fields.args')} value={draft.args} onChange={(value) => setDraft((item) => ({ ...item, args: value }))} placeholder="-y @modelcontextprotocol/server-filesystem ." />
                      <MCPField label={t('mcp.fields.cwd')} value={draft.cwd} onChange={(value) => setDraft((item) => ({ ...item, cwd: value }))} placeholder="$HOME/project" />
                    </>
                  ) : (
                    <MCPField label={t('mcp.fields.url')} value={draft.url} onChange={(value) => setDraft((item) => ({ ...item, url: value }))} placeholder="https://example.com/mcp" />
                  )}
                  <MCPField label={t('mcp.fields.timeoutMs')} value={draft.timeoutMs} onChange={(value) => setDraft((item) => ({ ...item, timeoutMs: value }))} placeholder="30000" />
                  <label className="space-y-1.5">
                    <span className="text-xs font-medium text-sidebar-foreground/60">{t('mcp.fields.exposure')}</span>
                    <select value={draft.exposure} onChange={(e) => setDraft((item) => ({ ...item, exposure: normalizeMCPExposure(e.target.value) }))} className="w-full h-10 px-3 rounded-xl border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70">
                      <option value="deferred">{t('mcp.exposure.deferred')}</option>
                      <option value="immediate">{t('mcp.exposure.immediate')}</option>
                      <option value="disabled">{t('mcp.exposure.disabled')}</option>
                    </select>
                  </label>
                  <MCPTextArea label={t('mcp.fields.headers')} value={draft.headers} onChange={(value) => setDraft((item) => ({ ...item, headers: value }))} placeholder="Authorization=Bearer $TOKEN" />
                  <MCPTextArea label={t('mcp.fields.env')} value={draft.env} onChange={(value) => setDraft((item) => ({ ...item, env: value }))} placeholder="GITHUB_TOKEN=$GITHUB_TOKEN" />
                  <MCPTextArea label={t('mcp.fields.envHeaders')} value={draft.envHeaders} onChange={(value) => setDraft((item) => ({ ...item, envHeaders: value }))} placeholder="Authorization=GITHUB_TOKEN" />
                  <MCPTextArea label={t('mcp.fields.readOnlyTools')} value={draft.readOnlyTools} onChange={(value) => setDraft((item) => ({ ...item, readOnlyTools: value }))} placeholder="list_files,read_file" />
                </div>
                {draft.type !== 'stdio' && (
                  <div className="mt-5 rounded-xl border border-border/35 bg-sidebar/25 p-4">
                    <div className="flex items-center justify-between gap-3">
                      <div>
                        <h3 className="text-xs font-semibold text-sidebar-foreground/70">{t('mcp.oauth.title')}</h3>
                        <p className="mt-1 text-xs text-sidebar-foreground/40">{t('mcp.oauth.description')}</p>
                      </div>
                      <TogglePill active={draft.oauthEnabled} onClick={() => setDraft((item) => ({ ...item, oauthEnabled: !item.oauthEnabled }))} label={t('mcp.editor.enabled')} />
                    </div>
                    {draft.oauthEnabled && (
                      <div className="mt-4 grid grid-cols-1 sm:grid-cols-2 gap-3">
                        <MCPField label={t('mcp.fields.clientId')} value={draft.oauthClientId} onChange={(value) => setDraft((item) => ({ ...item, oauthClientId: value }))} placeholder={t('mcp.placeholders.clientId')} />
                        <MCPField label={t('mcp.fields.clientSecret')} value={draft.oauthClientSecret} onChange={(value) => setDraft((item) => ({ ...item, oauthClientSecret: value }))} placeholder={t('mcp.placeholders.clientSecret')} type="password" />
                        <MCPField label={t('mcp.fields.scopes')} value={draft.oauthScopes} onChange={(value) => setDraft((item) => ({ ...item, oauthScopes: value }))} placeholder="openid profile mcp" />
                        <MCPField label={t('mcp.fields.redirectUrl')} value={draft.oauthRedirectUrl} onChange={(value) => setDraft((item) => ({ ...item, oauthRedirectUrl: value }))} placeholder={t('mcp.placeholders.redirectUrl')} />
                        <MCPField label={t('mcp.fields.authUrl')} value={draft.oauthAuthUrl} onChange={(value) => setDraft((item) => ({ ...item, oauthAuthUrl: value }))} placeholder={t('mcp.placeholders.discoveryOverride')} />
                        <MCPField label={t('mcp.fields.tokenUrl')} value={draft.oauthTokenUrl} onChange={(value) => setDraft((item) => ({ ...item, oauthTokenUrl: value }))} placeholder={t('mcp.placeholders.discoveryOverride')} />
                      </div>
                    )}
                  </div>
                )}
                <div className="mt-5 flex flex-wrap gap-2">
                  <TogglePill active={draft.enabled} onClick={() => setDraft((item) => ({ ...item, enabled: !item.enabled }))} label={t('mcp.editor.enabled')} />
                  <TogglePill active={draft.trusted} onClick={() => setDraft((item) => ({ ...item, trusted: !item.trusted }))} label={t('mcp.editor.trustReadOnlyHint')} />
                </div>
              </div>
              <div className="flex items-center justify-between gap-4 border-t border-border/35 px-6 py-4">
                <div className="flex items-center gap-2">
                  {editing && onDelete && (
                    <button onClick={() => void onDelete()} className="h-10 rounded-xl border border-red-500/20 px-4 text-sm font-semibold text-red-500 hover:bg-red-500/10">{t('mcp.editor.delete')}</button>
                  )}
                  {editing && draft.oauthEnabled && onLogout && (
                    <button onClick={() => void onLogout()} className="h-10 rounded-xl border border-border/40 px-4 text-sm font-semibold text-sidebar-foreground/65 hover:bg-sidebar-accent/50">{t('mcp.editor.logout')}</button>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  <button onClick={onClose} className="h-10 rounded-xl bg-sidebar-accent/50 px-4 text-sm font-semibold text-sidebar-foreground/70 hover:bg-sidebar-accent/80">{t('mcp.editor.cancel')}</button>
                  <button onClick={() => void submit()} disabled={saving} className="h-10 rounded-xl bg-sidebar-accent px-4 text-sm font-semibold text-sidebar-foreground hover:bg-sidebar-accent/80 disabled:opacity-45">{saving ? t('mcp.editor.saving') : t('mcp.editor.saveServer')}</button>
                </div>
              </div>
            </motion.div>
          </div>
        </>
      )}
    </AnimatePresence>
  )
}

function MCPJSONImportDialog({
  open,
  onClose,
  onImport,
  initialRaw,
}: {
  open: boolean
  onClose: () => void
  onImport: (configs: types.McpServerConfig[], connectAfterSave: boolean) => Promise<void>
  // Optional pre-filled JSON so the same dialog can be reused to edit a
  // single server that was originally imported (rather than only to paste
  // a fresh mcpServers bundle from the clipboard).
  initialRaw?: string
}) {
  const { t } = useTranslation('settings')
  const [raw, setRaw] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState('')
  const examplePlaceholder = useMemo(() => `${t('mcp.import.exampleComment')}\n${mcpImportExampleJSON}`, [t])
  const preview = useMemo<MCPJSONImportPreview>(() => {
    if (!raw.trim()) return { configs: [], error: '' }
    try {
      return { configs: parseMCPImportJSON(raw, t), error: '' }
    } catch (error) {
      return { configs: [], error: error instanceof Error ? error.message : t('mcp.import.errors.invalidJson') }
    }
  }, [raw, t])

  useEffect(() => {
    if (!open) return
    setSubmitError('')
    // Seed the editor with the caller's pre-fill (if any) every time the
    // dialog opens, so reopening it after a previous edit starts from the
    // current state instead of an empty buffer.
    setRaw(initialRaw ?? '')
  }, [open, initialRaw])

  const save = async (connectAfterSave: boolean) => {
    if (preview.error || preview.configs.length === 0) {
      setSubmitError(preview.error || t('mcp.import.errors.pasteFirst'))
      return
    }
    // Honor the edit-mode default: never auto-connect when we're editing an
    // existing server. Pasting a fresh bundle keeps the historical behavior
    // (explicit "Save & connect" or "Save").
    const effectiveConnect = isEditMode ? false : connectAfterSave
    setSubmitting(true)
    setSubmitError('')
    try {
      await onImport(preview.configs, effectiveConnect)
      onClose()
    } catch (error) {
      setSubmitError(error instanceof Error ? error.message : t('mcp.import.errors.importFailed'))
    } finally {
      setSubmitting(false)
    }
  }
  // Editing an existing server through this dialog shouldn't force a
  // reconnect. The caller can still paste a brand-new mcpServers bundle in
  // which case the default of false (no auto-connect from "Save") is the
  // long-standing behaviour — the explicit "Save & connect" button is
  // hidden in edit mode so the result matches user intent.
  const isEditMode = Boolean(initialRaw)

  const canSave = !submitting && !preview.error && preview.configs.length > 0

  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div
            className="fixed inset-0 z-[9998] bg-black/25 backdrop-blur-[1px]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
            onClick={onClose}
          />
          <div className="fixed inset-0 z-[9999] flex items-center justify-center p-5 pointer-events-none">
            <motion.div
              role="dialog"
              aria-modal="true"
              className="pointer-events-auto flex max-h-[88vh] w-full max-w-[900px] flex-col overflow-hidden rounded-2xl border border-border/70 bg-background shadow-[0_24px_80px_rgba(15,23,42,0.22)]"
              initial={{ opacity: 0, y: 14, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 10, scale: 0.98 }}
              transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
            >
              <div className="flex items-center justify-between gap-4 border-b border-border/35 px-6 py-5">
                <div className="min-w-0">
                  <h2 className="text-lg font-semibold text-sidebar-foreground">{t('mcp.import.title')}</h2>
                  <p className="mt-1 text-xs text-sidebar-foreground/45">{t('mcp.import.description')}</p>
                </div>
                <button onClick={onClose} className="flex h-9 w-9 items-center justify-center rounded-xl bg-sidebar-accent/60 text-sidebar-foreground/55 hover:bg-sidebar-accent hover:text-sidebar-foreground">
                  <X className="h-4 w-4" />
                </button>
              </div>
              <div className="min-h-0 flex-1 overflow-y-auto p-6">
                <textarea
                  value={raw}
                  onChange={(event) => {
                    setRaw(event.target.value)
                    setSubmitError('')
                  }}
                  spellCheck={false}
                  autoCorrect="off"
                  autoCapitalize="none"
                  className="h-[360px] w-full resize-none rounded-xl border border-border/45 bg-sidebar p-4 font-mono text-xs leading-5 text-sidebar-foreground outline-none placeholder:text-sidebar-foreground/35 focus:border-border/75"
                  placeholder={examplePlaceholder}
                />
                <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
                  <div className="min-w-0 text-xs leading-5">
                    {preview.error ? (
                      <span className="text-red-500">{preview.error}</span>
                    ) : preview.configs.length > 0 ? (
                      <span className="text-emerald-500">
                        {t('mcp.import.ready', { count: preview.configs.length, names: preview.configs.map((config) => config.name).join(', ') })}
                      </span>
                    ) : (
                      <span className="text-sidebar-foreground/45">{t('mcp.import.previewEmpty')}</span>
                    )}
                    {submitError && <div className="mt-1 text-red-500">{submitError}</div>}
                  </div>
                  <button onClick={() => setRaw('')} disabled={!raw} className="h-8 shrink-0 rounded-lg border border-border/40 px-3 text-xs font-semibold text-sidebar-foreground/60 hover:bg-sidebar-accent/50 disabled:cursor-not-allowed disabled:opacity-40">
                    {t('mcp.import.clear')}
                  </button>
                </div>
              </div>
              <div className="flex items-center justify-between gap-4 border-t border-border/35 px-6 py-4">
                <p className="min-w-0 flex-1 text-xs leading-5 text-sidebar-foreground/45">{t('mcp.import.trustHint')}</p>
                <div className="flex shrink-0 items-center gap-2">
                  <button onClick={onClose} className="h-10 rounded-xl bg-sidebar-accent/50 px-4 text-sm font-semibold text-sidebar-foreground/70 hover:bg-sidebar-accent/80">
                    {t('mcp.import.cancel')}
                  </button>
                  <button onClick={() => void save(false)} disabled={!canSave} className="h-10 rounded-xl border border-border/45 px-4 text-sm font-semibold text-sidebar-foreground/70 hover:bg-sidebar-accent/50 disabled:opacity-45">
                    {t('mcp.import.save')}
                  </button>
                  {!isEditMode && (
                    <button onClick={() => void save(true)} disabled={!canSave} className="h-10 rounded-xl bg-sidebar-accent px-4 text-sm font-semibold text-sidebar-foreground hover:bg-sidebar-accent/80 disabled:opacity-45">
                      {t('mcp.import.saveAndConnect')}
                    </button>
                  )}
                </div>
              </div>
            </motion.div>
          </div>
        </>
      )}
    </AnimatePresence>
  )
}

function MCPField({ label, value, onChange, placeholder, type = 'text' }: { label: string; value: string; onChange: (value: string) => void; placeholder?: string; type?: string }) {
  return (
    <label className="space-y-1.5">
      <span className="text-xs font-medium text-sidebar-foreground/60">{label}</span>
      <input type={type} value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} className="w-full h-10 px-3 rounded-xl border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70" />
    </label>
  )
}

function MCPTextArea({ label, value, onChange, placeholder }: { label: string; value: string; onChange: (value: string) => void; placeholder?: string }) {
  return (
    <label className="space-y-1.5">
      <span className="text-xs font-medium text-sidebar-foreground/60">{label}</span>
      <textarea value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} spellCheck={false} className="h-20 w-full resize-none rounded-xl border border-border/40 bg-sidebar p-3 font-mono text-xs leading-5 text-sidebar-foreground focus:outline-none focus:border-border/70" />
    </label>
  )
}

function normalizeMCPTransport(value: string): MCPTransport {
  const normalized = value.trim().toLowerCase().replace(/[_\s]+/g, '-')
  return normalized === 'http' || normalized === 'streamable-http' ? 'http' : normalized === 'sse' ? 'sse' : 'stdio'
}

function normalizeMCPExposure(value: string): MCPExposure {
  return value === 'immediate' || value === 'disabled' ? value : 'deferred'
}

function mcpConnectionStatus(server: types.McpServerStatus, t: ReturnType<typeof useTranslation<'settings'>>['t']): { label: string; className: string } {
  if (!server.enabled) {
    return { label: t('mcp.status.disabled'), className: 'bg-sidebar-accent text-sidebar-foreground/45' }
  }
  switch (server.state) {
    case 'connected':
      return { label: t('mcp.status.connected'), className: 'bg-emerald-500/10 text-emerald-600' }
    case 'connecting':
      return { label: t('mcp.status.connecting'), className: 'bg-sky-500/10 text-sky-600' }
    case 'auth_required':
      return { label: t('mcp.status.authRequired'), className: 'bg-amber-500/10 text-amber-600' }
    case 'error':
      return { label: t('mcp.status.error'), className: 'bg-red-500/10 text-red-600' }
    case 'disconnected':
    default:
      return { label: t('mcp.status.notConnected'), className: 'bg-sidebar-accent text-sidebar-foreground/50' }
  }
}

function parseKeyValueLines(value: string): Record<string, string> {
  const entries = value.split('\n').map((line) => line.trim()).filter(Boolean)
  const result: Record<string, string> = {}
  for (const entry of entries) {
    const separator = entry.includes('=') ? entry.indexOf('=') : entry.indexOf(':')
    if (separator <= 0) continue
    const key = entry.slice(0, separator).trim()
    const val = entry.slice(separator + 1).trim()
    if (key) result[key] = val
  }
  return result
}

function splitShellLike(value: string): string[] {
  return value.split(/\s+/).map((item) => item.trim()).filter(Boolean)
}

// buildMCPJSONDocument serializes a single server config back into the
// `{"mcpServers": { name: {...} }}` shape that MCPJSONImportDialog /
// parseMCPImportJSON accept, so editing through the JSON dialog round-trips.
// OAuth secrets are stripped (writeOnly) — the form editor handles those
// through dedicated password fields; leaking them into a plain-text JSON
// buffer would be a regression.
function buildMCPJSONDocument(name: string, config: types.McpServerConfig): string {
  const entry: Record<string, unknown> = { ...config }
  delete entry.name
  if (entry.oauth && typeof entry.oauth === 'object') {
    const oauth = { ...(entry.oauth as Record<string, unknown>) }
    delete oauth.clientSecret
    if (Object.keys(oauth).length === 0) {
      delete entry.oauth
    } else {
      entry.oauth = oauth
    }
  }
  const document = { mcpServers: { [name]: entry } }
  return JSON.stringify(document, null, 2)
}

function draftFromConfig(config: types.McpServerConfig, fallback?: types.McpServerStatus): MCPServerDraft {
  const oauth = config.oauth
  return {
    name: config.name || fallback?.name || '',
    type: normalizeMCPTransport(config.type || fallback?.type || ''),
    command: config.command || '',
    args: (config.args || []).join(' '),
    cwd: config.cwd || '',
    url: config.url || '',
    headers: stringifyKeyValue(config.headers),
    env: stringifyKeyValue(config.env),
    envHeaders: stringifyKeyValue(config.envHeaders),
    timeoutMs: String(config.timeoutMs || 30000),
    exposure: normalizeMCPExposure(config.exposure || fallback?.exposure || ''),
    enabled: typeof config.enabled === 'boolean' ? config.enabled : (fallback?.enabled ?? true),
    trusted: Boolean(config.trusted),
    readOnlyTools: (config.readOnlyTools || []).join('\n'),
    oauthEnabled: Boolean(oauth?.enabled),
    oauthClientId: oauth?.clientId || '',
    oauthClientSecret: oauth?.clientSecret || '',
    oauthScopes: (oauth?.scopes || []).join(' '),
    oauthAuthUrl: oauth?.authUrl || '',
    oauthTokenUrl: oauth?.tokenUrl || '',
    oauthRedirectUrl: oauth?.redirectUrl || '',
  }
}

function stringifyKeyValue(values?: Record<string, string>): string {
  if (!values) return ''
  return Object.entries(values)
    .filter(([key, value]) => key && value)
    .map(([key, value]) => `${key}=${value}`)
    .join('\n')
}

function parseMCPImportJSON(raw: string, t: ReturnType<typeof useTranslation<'settings'>>['t']): types.McpServerConfig[] {
  const value = parseJSONC(raw)
  if (!isRecord(value)) {
    throw new Error(t('mcp.import.errors.configObject'))
  }
  const serversValue = isRecord(value.mcpServers)
    ? value.mcpServers
    : isRecord(value.mcp) && isRecord(value.mcp.servers)
      ? value.mcp.servers
      : isSingleServerConfig(value)
        ? { [String(value.name || 'mcp-server')]: value }
        : undefined
  if (!isRecord(serversValue)) {
    throw new Error(t('mcp.import.errors.missingServers'))
  }
  const configs: types.McpServerConfig[] = []
  for (const [name, serverValue] of Object.entries(serversValue)) {
    if (!isRecord(serverValue)) {
      throw new Error(t('mcp.import.errors.serverObject', { name }))
    }
    const config = normalizeImportedMCPServer(name, serverValue)
    validateImportedMCPServer(config, t)
    configs.push(types.McpServerConfig.createFrom(config))
  }
  if (configs.length === 0) {
    throw new Error(t('mcp.import.errors.emptyServers'))
  }
  return configs
}

function parseJSONC(raw: string): unknown {
  const normalized = stripTrailingCommas(stripJSONComments(raw))
  return JSON.parse(normalized)
}

function stripJSONComments(raw: string): string {
  let out = ''
  let inString = false
  let quote = ''
  let escaped = false
  for (let i = 0; i < raw.length; i += 1) {
    const ch = raw[i]
    const next = raw[i + 1]
    if (inString) {
      out += ch
      if (escaped) {
        escaped = false
      } else if (ch === '\\') {
        escaped = true
      } else if (ch === quote) {
        inString = false
        quote = ''
      }
      continue
    }
    if (ch === '"' || ch === "'") {
      inString = true
      quote = ch
      out += ch
      continue
    }
    if (ch === '/' && next === '/') {
      while (i < raw.length && raw[i] !== '\n') i += 1
      out += '\n'
      continue
    }
    if (ch === '/' && next === '*') {
      i += 2
      while (i < raw.length && !(raw[i] === '*' && raw[i + 1] === '/')) i += 1
      i += 1
      continue
    }
    out += ch
  }
  return out
}

function stripTrailingCommas(raw: string): string {
  return raw.replace(/,\s*([}\]])/g, '$1')
}

function normalizeImportedMCPServer(name: string, server: Record<string, unknown>): Record<string, unknown> {
  const config: Record<string, unknown> = { ...server, name: String(server.name || name).trim() }
  const typeValue = stringFromUnknown(config.type || config.transport)
  if (typeValue) {
    config.type = normalizeMCPTransport(typeValue)
  } else if (stringFromUnknown(config.command)) {
    config.type = 'stdio'
  } else if (stringFromUnknown(config.url)) {
    config.type = 'http'
  }
  if (Array.isArray(config.args)) {
    config.args = config.args.map((item) => String(item))
  } else if (typeof config.args === 'string') {
    config.args = splitShellLike(config.args)
  }
  config.command = stringFromUnknown(config.command)
  config.cwd = stringFromUnknown(config.cwd)
  config.url = stringFromUnknown(config.url)
  config.exposure = normalizeMCPExposure(stringFromUnknown(config.exposure))
  config.timeoutMs = numberFromUnknown(config.timeoutMs) || 30000
  config.enabled = typeof config.enabled === 'boolean' ? config.enabled : true
  config.trusted = Boolean(config.trusted)
  config.env = stringRecordFromUnknown(config.env)
  config.headers = stringRecordFromUnknown(config.headers)
  config.envHeaders = stringRecordFromUnknown(config.envHeaders)
  if (Array.isArray(config.readOnlyTools)) {
    config.readOnlyTools = config.readOnlyTools.map((item) => String(item)).filter(Boolean)
  } else if (typeof config.readOnlyTools === 'string') {
    config.readOnlyTools = config.readOnlyTools.split(/[\n,]/).map((item) => item.trim()).filter(Boolean)
  }
  if (isRecord(config.oauth)) {
    config.oauth = normalizeImportedMCPOAuth(config.oauth)
  }
  return config
}

function validateImportedMCPServer(config: Record<string, unknown>, t: ReturnType<typeof useTranslation<'settings'>>['t']) {
  const name = stringFromUnknown(config.name) || 'unnamed'
  const type = normalizeMCPTransport(stringFromUnknown(config.type))
  if (type === 'stdio' && !stringFromUnknown(config.command)) {
    throw new Error(t('mcp.import.errors.stdioNeedsCommand', { name }))
  }
  if (type !== 'stdio' && !stringFromUnknown(config.url)) {
    throw new Error(t('mcp.import.errors.remoteNeedsUrl', { name, type }))
  }
}

function normalizeImportedMCPOAuth(oauth: Record<string, unknown>): Record<string, unknown> {
  const scopesValue = oauth.scopes
  return {
    enabled: typeof oauth.enabled === 'boolean' ? oauth.enabled : true,
    clientId: stringFromUnknown(oauth.clientId),
    clientSecret: stringFromUnknown(oauth.clientSecret),
    scopes: Array.isArray(scopesValue)
      ? scopesValue.map((item) => String(item)).filter(Boolean)
      : typeof scopesValue === 'string'
        ? scopesValue.split(/[\s,]+/).map((item) => item.trim()).filter(Boolean)
        : [],
    authUrl: stringFromUnknown(oauth.authUrl),
    tokenUrl: stringFromUnknown(oauth.tokenUrl),
    redirectUrl: stringFromUnknown(oauth.redirectUrl),
  }
}

function isSingleServerConfig(value: Record<string, unknown>): boolean {
  return Boolean(value.command || value.url)
}

function stringRecordFromUnknown(value: unknown): Record<string, string> {
  if (!isRecord(value)) return {}
  const out: Record<string, string> = {}
  for (const [key, entry] of Object.entries(value)) {
    if (!key) continue
    out[key] = String(entry)
  }
  return out
}

function stringFromUnknown(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

function numberFromUnknown(value: unknown): number {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return 0
}

function ProviderSection({ title, count, open, onToggle, children }: { title: string; count: number; open: boolean; onToggle: () => void; children: ReactNode }) {
  if (count === 0) {
    return null
  }
  return (
    <div className="mb-2">
      <button type="button" onClick={onToggle} className="w-full h-8 px-2 flex items-center justify-between rounded-lg text-xs font-semibold text-sidebar-foreground/40 hover:bg-sidebar-accent/35 hover:text-sidebar-foreground/65">
        <span>{title}</span>
        <span className="flex items-center gap-1">
          <span>{count}</span>
          <ChevronDown className={cn('w-3.5 h-3.5 transition-transform', !open && '-rotate-90')} />
        </span>
      </button>
      {open && <div>{children}</div>}
    </div>
  )
}

function DefaultModelSummary({ summary }: { summary: { providerName: string; modelName: string; ref: string } | null }) {
  const { t } = useTranslation('settings')

  if (!summary) {
    return (
      <div className="no-drag mt-2 inline-flex max-w-full items-center gap-2 rounded-lg border border-border/35 bg-sidebar/50 px-2.5 py-1 text-xs text-sidebar-foreground/45">
        <span className="h-1.5 w-1.5 rounded-full bg-amber-500/70" />
        <span className="truncate">{t('models.defaultModel.empty')}</span>
      </div>
    )
  }

  return (
    <div className="no-drag mt-2 inline-flex max-w-full items-center gap-2 rounded-lg border border-border/35 bg-sidebar/50 px-2.5 py-1 text-xs text-sidebar-foreground/55">
      <span className="text-sidebar-foreground/40">{t('models.defaultModel.label')}</span>
      <span className="min-w-0 truncate font-medium text-sidebar-foreground/75">{summary.modelName}</span>
      <span className="text-sidebar-foreground/30">/</span>
      <span className="truncate text-sidebar-foreground/45">{summary.providerName}</span>
    </div>
  )
}

function ProviderListItem({ provider, selected, onSelect }: { provider: ProviderSpecJSON; selected: boolean; onSelect: () => void }) {
  const { t } = useTranslation('settings')
  const custom = isCustomProviderSpec(provider)
  const status = providerEffectiveStatus(provider)
  return (
    <button
      onClick={onSelect}
      className={cn(
        'w-full text-left px-3 py-2.5 rounded-lg transition-colors mb-1',
        selected ? 'bg-sidebar-accent text-sidebar-foreground' : 'text-sidebar-foreground/65 hover:bg-sidebar-accent/40 hover:text-sidebar-foreground',
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium truncate">{provider.name}</span>
        <StatusDot status={status} />
      </div>
      <div className="mt-1 flex items-center gap-2 text-[11px] text-sidebar-foreground/40">
        <span>{t('models.modelCount', { count: provider.models.length })}</span>
        {custom && <span className="text-amber-500">{t('models.badges.custom')}</span>}
        {!custom && provider.env?.[0] && <span className="truncate">{provider.env[0]}</span>}
      </div>
    </button>
  )
}

const providerAdapters = [
  { id: 'openai_chat_completions', npm: '@ai-sdk/openai-compatible', labelKey: 'models.providerAdapters.openaiChatCompletions.label', hintKey: 'models.providerAdapters.openaiChatCompletions.hint', endpointPath: '/chat/completions', placeholder: 'https://api.example.com/v1' },
  { id: 'anthropic_messages', npm: '@ai-sdk/anthropic', labelKey: 'models.providerAdapters.anthropicMessages.label', hintKey: 'models.providerAdapters.anthropicMessages.hint', endpointPath: '/messages', placeholder: 'https://api.anthropic.com/v1' },
  { id: 'openai_responses', npm: '@ai-sdk/openai', labelKey: 'models.providerAdapters.openaiResponses.label', hintKey: 'models.providerAdapters.openaiResponses.hint', endpointPath: '/responses', placeholder: 'https://api.openai.com/v1' },
  { id: 'google_gemini', npm: '@ai-sdk/google', labelKey: 'models.providerAdapters.googleGemini.label', hintKey: 'models.providerAdapters.googleGemini.hint', endpointPath: '/models/{model}:streamGenerateContent?alt=sse', placeholder: 'https://generativelanguage.googleapis.com/v1beta' },
  { id: 'openrouter_chat', npm: '@openrouter/ai-sdk-provider', labelKey: 'models.providerAdapters.openrouterChat.label', hintKey: 'models.providerAdapters.openrouterChat.hint', endpointPath: '/chat/completions', placeholder: 'https://openrouter.ai/api/v1' },
] as const

type ProviderAdapterID = typeof providerAdapters[number]['id']

const openAIReasoningEffortOptions = ['', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh']
const openAICompatibleReasoningEffortOptions = ['', 'minimal', 'low', 'medium', 'high']
const openAIReasoningSummaryOptions = ['', 'auto', 'detailed']
const openAITextVerbosityOptions = ['', 'low', 'medium', 'high']
const anthropicThinkingTypeOptions = ['', 'adaptive', 'enabled', 'disabled']
const anthropicThinkingDisplayOptions = ['', 'summarized', 'omitted']
const anthropicEffortOptions = ['', 'low', 'medium', 'high', 'xhigh', 'max']
const googleThinkingLevelOptions = ['', 'low', 'medium', 'high']
const openRouterReasoningEffortOptions = ['', 'low', 'medium', 'high']

function normalizeProviderAdapterID(value?: string): ProviderAdapterID {
  return providerAdapters.some((item) => item.id === value) ? value as ProviderAdapterID : 'openai_chat_completions'
}

function providerAdapterByID(id: string) {
  return providerAdapters.find((item) => item.id === id) || providerAdapters[0]
}

function adapterIDFromModel(model: ProviderModelJSON, provider: ProviderSpecJSON): ProviderAdapterID {
  const explicit = model.api?.adapter_id || stringOption(model.options?.adapter_id) || stringOption(provider.options?.adapter_id)
  if (explicit) return normalizeProviderAdapterID(explicit)
  switch (model.api?.npm || stringOption(provider.options?.npm)) {
    case '@ai-sdk/openai':
      return 'openai_responses'
    case '@ai-sdk/anthropic':
      return 'anthropic_messages'
    case '@ai-sdk/google':
      return 'google_gemini'
    case '@openrouter/ai-sdk-provider':
      return 'openrouter_chat'
    default:
      return 'openai_chat_completions'
  }
}

function adapterOptionsFromModel(model: ProviderModelJSON) {
  const options = model.options || {}
  return isRecord(options.adapter_options) ? options.adapter_options : {}
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

function stringOption(value: unknown) {
  return typeof value === 'string' ? value : ''
}

function numberStringOption(value: unknown) {
  return typeof value === 'number' && Number.isFinite(value) ? String(value) : ''
}

function pruneEmptyRecord(value: Record<string, unknown>) {
  return Object.fromEntries(
    Object.entries(value).filter(([, item]) => item !== '' && item !== undefined && item !== null),
  )
}

function buildRequestPreviewURL(baseURL: string, adapterID: ProviderAdapterID) {
  const rawURL = baseURL.trim()
  if (!rawURL) return ''
  const adapter = providerAdapterByID(adapterID)
  return appendSDKPath(normalizeBaseURLForSDKPreview(adapterID, rawURL), adapter.endpointPath)
}

function endpointPlaceholder(adapterID: ProviderAdapterID) {
  return providerAdapterByID(adapterID).placeholder
}

function normalizeBaseURLForSDKPreview(adapterID: ProviderAdapterID, apiURL: string) {
  const normalized = stripTrailingSlash(apiURL)
  if (adapterID !== 'anthropic_messages') return stripKnownEndpointPathPreview(adapterID, normalized)

  const withoutMessages = stripKnownEndpointPathPreview(adapterID, normalized)
  if (anthropicURLHasVersionPreview(withoutMessages)) return withoutMessages
  return `${withoutMessages}/v1`
}

function stripKnownEndpointPathPreview(adapterID: ProviderAdapterID, apiURL: string) {
  const suffixes = adapterID === 'anthropic_messages'
    ? ['/messages']
    : adapterID === 'openai_responses'
      ? ['/chat/completions', '/responses']
      : adapterID === 'google_gemini'
        ? ['/models/{model}:streamGenerateContent?alt=sse', '/models/{model}:generateContent']
        : ['/chat/completions']
  const lower = apiURL.toLowerCase()
  for (const suffix of suffixes) {
    if (lower.endsWith(suffix)) {
      return stripTrailingSlash(apiURL.slice(0, -suffix.length))
    }
  }
  return apiURL
}

function anthropicURLHasVersionPreview(apiURL: string) {
  try {
    const { pathname } = new URL(apiURL)
    const segments = pathname.split('/').filter(Boolean)
    const lastSegment = segments[segments.length - 1] ?? ''
    return /^v\d+(?:\.\d+)?$/i.test(lastSegment)
  } catch {
    return /(?:^|\/)v\d+(?:\.\d+)?$/i.test(apiURL)
  }
}

function appendSDKPath(baseURL: string, suffix: string) {
  return `${stripTrailingSlash(baseURL)}${suffix}`
}

function stripTrailingSlash(value: string) {
  return value.replace(/\/+$/, '')
}

function CustomProviderStrip({ provider }: { provider: ProviderSpecJSON }) {
  const { t } = useTranslation('settings')
  const usable = provider.models.filter((model) => isModelUsable(provider, model)).length
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border/35 bg-sidebar/20 px-4 py-3">
      <span className="rounded-lg bg-amber-500/10 px-2 py-1 text-xs font-medium text-amber-500">{t('models.customProviderStrip.label')}</span>
      <span className="text-xs text-sidebar-foreground/45">{t('models.customProviderStrip.summary', { total: provider.models.length, usable })}</span>
      <span className="ml-auto min-w-0 truncate text-xs text-sidebar-foreground/35">{provider.id}</span>
    </div>
  )
}

function CustomProviderDialog({ open, onClose, onSave }: { open: boolean; onClose: () => void; onSave: (req: UpsertCustomProviderRequest) => Promise<boolean> }) {
  const { t } = useTranslation('settings')
  const [providerID, setProviderID] = useState('')
  const [providerName, setProviderName] = useState('')
  const [isSaving, setIsSaving] = useState(false)
  const [validationError, setValidationError] = useState('')

  useEffect(() => {
    if (!open) return
    setProviderID('')
    setProviderName('')
    setValidationError('')
  }, [open])

  const canSave = Boolean(providerID.trim() && providerName.trim())
  const save = async () => {
    if (!canSave) {
      setValidationError(t('models.customProviderDialog.validation.requiredFields'))
      return
    }
    setValidationError('')
    setIsSaving(true)
    const success = await onSave({
      provider_id: providerID.trim(),
      provider_name: providerName.trim(),
    })
    setIsSaving(false)
    if (success) {
      setProviderID('')
      setProviderName('')
    }
  }

  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div
            className="fixed inset-0 z-[9998] bg-black/20 backdrop-blur-[1px]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
            onClick={onClose}
          />
          <div className="fixed inset-0 z-[9999] flex items-center justify-center p-5 pointer-events-none">
            <motion.div
              role="dialog"
              aria-modal="true"
              className="pointer-events-auto w-full max-w-[440px] overflow-hidden rounded-lg border border-border/70 bg-background shadow-[0_24px_80px_rgba(15,23,42,0.22)]"
              initial={{ opacity: 0, y: 14, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 10, scale: 0.98 }}
              transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
            >
              <div className="flex items-center justify-between gap-4 border-b border-border/35 px-6 py-5">
                <div className="min-w-0">
                  <h2 className="text-lg font-semibold text-sidebar-foreground">{t('models.customProviderDialog.title')}</h2>
                  <p className="mt-1 text-xs leading-5 text-sidebar-foreground/45">{t('models.customProviderDialog.description')}</p>
                </div>
                <button onClick={onClose} className="flex h-9 w-9 items-center justify-center rounded-lg bg-sidebar-accent/60 text-sidebar-foreground/55 hover:bg-sidebar-accent hover:text-sidebar-foreground">
                  <X className="h-4 w-4" />
                </button>
              </div>
              <div className="space-y-4 p-6">
                <Field label={t('models.customProviderDialog.providerId')} value={providerID} onChange={setProviderID} placeholder="custom-openai" required />
                <Field label={t('models.customProviderDialog.providerName')} value={providerName} onChange={setProviderName} placeholder={t('models.customProviderDialog.providerNamePlaceholder')} required />
                {validationError && <div className="text-xs text-red-500">{validationError}</div>}
                <div className="flex justify-end gap-2 pt-1">
                  <button onClick={onClose} className="h-10 whitespace-nowrap rounded-lg bg-sidebar-accent/50 px-4 text-sm font-semibold text-sidebar-foreground/70 hover:bg-sidebar-accent/80">
                    {t('models.customDialog.cancel')}
                  </button>
                  <button onClick={save} disabled={isSaving || !canSave} className="h-10 min-w-[112px] whitespace-nowrap rounded-lg bg-sidebar-accent px-4 text-sm font-semibold text-sidebar-foreground hover:bg-sidebar-accent/80 disabled:opacity-50">
                    {isSaving ? t('models.customDialog.saving') : t('models.customProviderDialog.save')}
                  </button>
                </div>
              </div>
            </motion.div>
          </div>
        </>
      )}
    </AnimatePresence>
  )
}

function CustomModelDialog({ open, provider, editing, onClose, onSave }: { open: boolean; provider?: ProviderSpecJSON; editing: { provider: ProviderSpecJSON; model: ProviderModelJSON } | null; onClose: () => void; onSave: (req: UpsertCustomModelRequest) => Promise<boolean> }) {
  const { t } = useTranslation('settings')
  const [baseURL, setBaseURL] = useState('')
  const [adapterID, setAdapterID] = useState<ProviderAdapterID>('openai_chat_completions')
  const [modelID, setModelID] = useState('')
  const [modelName, setModelName] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [env, setEnv] = useState('')
  const [openAIReasoningEffort, setOpenAIReasoningEffort] = useState('')
  const [openAIReasoningSummary, setOpenAIReasoningSummary] = useState('')
  const [openAITextVerbosity, setOpenAITextVerbosity] = useState('')
  const [anthropicThinkingType, setAnthropicThinkingType] = useState('')
  const [anthropicThinkingDisplay, setAnthropicThinkingDisplay] = useState('')
  const [anthropicThinkingBudgetTokens, setAnthropicThinkingBudgetTokens] = useState('')
  const [anthropicEffort, setAnthropicEffort] = useState('')
  const [googleThinkingLevel, setGoogleThinkingLevel] = useState('')
  const [googleIncludeThoughts, setGoogleIncludeThoughts] = useState(true)
  const [openRouterReasoningEffort, setOpenRouterReasoningEffort] = useState('')
  const [contextLimit, setContextLimit] = useState('128000')
  const [outputLimit, setOutputLimit] = useState('8192')
  const [supportsTools, setSupportsTools] = useState(true)
  const [supportsVision, setSupportsVision] = useState(false)
  const [supportsReasoning, setSupportsReasoning] = useState(false)
  const [isSaving, setIsSaving] = useState(false)
  const [validationError, setValidationError] = useState('')

  useEffect(() => {
    if (!open) return
    if (!editing) {
      reset()
      return
    }
    const { provider, model } = editing
    const currentBaseURL = model.api?.url || String(provider.options?.baseURL || provider.options?.baseUrl || '')
    const currentAdapterID = adapterIDFromModel(model, provider)
    const adapterOptions = adapterOptionsFromModel(model)
    setBaseURL(currentBaseURL)
    setAdapterID(currentAdapterID)
    setModelID(model.id)
    setModelName(model.name || model.id)
    setApiKey('')
    setEnv(model.auth?.env || '')
    setOpenAIReasoningEffort(stringOption(adapterOptions.reasoning_effort))
    setOpenAIReasoningSummary(currentAdapterID === 'openai_responses' ? stringOption(adapterOptions.reasoning_summary) : '')
    setOpenAITextVerbosity(stringOption(adapterOptions.text_verbosity))
    setAnthropicThinkingType(stringOption(adapterOptions.thinking_type))
    setAnthropicThinkingDisplay(stringOption(adapterOptions.thinking_display))
    setAnthropicThinkingBudgetTokens(numberStringOption(adapterOptions.thinking_budget_tokens))
    setAnthropicEffort(stringOption(adapterOptions.effort))
    setGoogleThinkingLevel(stringOption(adapterOptions.thinking_level))
    setGoogleIncludeThoughts(typeof adapterOptions.include_thoughts === 'boolean' ? adapterOptions.include_thoughts : true)
    setOpenRouterReasoningEffort(stringOption(adapterOptions.reasoning_effort))
    setContextLimit(String(model.limit?.context || 128000))
    setOutputLimit(String(model.limit?.output || 8192))
    setSupportsTools(Boolean(model.capabilities?.toolcall))
    setSupportsVision(Boolean(model.capabilities?.input?.image))
    setSupportsReasoning(Boolean(model.capabilities?.reasoning))
    setValidationError('')

    let cancelled = false
    getCustomModelSecret(provider.id, model.id)
      .then((secret) => {
        if (cancelled) return
        setApiKey(secret.key || '')
        setEnv(secret.env || model.auth?.env || '')
      })
      .catch(() => {
        if (cancelled) return
        setApiKey('')
        setEnv(model.auth?.env || '')
      })
    return () => {
      cancelled = true
    }
  }, [open, editing])

  function reset() {
    setBaseURL('')
    setAdapterID('openai_chat_completions')
    setModelID('')
    setModelName('')
    setApiKey('')
    setEnv('')
    setOpenAIReasoningEffort('')
    setOpenAIReasoningSummary('')
    setOpenAITextVerbosity('')
    setAnthropicThinkingType('')
    setAnthropicThinkingDisplay('')
    setAnthropicThinkingBudgetTokens('')
    setAnthropicEffort('')
    setGoogleThinkingLevel('')
    setGoogleIncludeThoughts(true)
    setOpenRouterReasoningEffort('')
    setContextLimit('128000')
    setOutputLimit('8192')
    setSupportsTools(true)
    setSupportsVision(false)
    setSupportsReasoning(false)
    setValidationError('')
  }

  const save = async () => {
    if (!canSave) {
      setValidationError(t('models.customDialog.validation.requiredFields'))
      return
    }
    const targetProvider = editing?.provider || provider
    if (!targetProvider) {
      setValidationError(t('models.customDialog.validation.noProvider'))
      return
    }
    const trimmedProviderID = targetProvider.id.trim()
    const trimmedModelID = modelID.trim()
    setValidationError('')
    const capabilities: ModelCapabilitiesJSON = {
      temperature: true,
      reasoning: supportsReasoning,
      attachment: supportsVision,
      toolcall: supportsTools,
      input: { text: true, audio: false, image: supportsVision, video: false, pdf: false },
      output: { text: true, audio: false, image: false, video: false, pdf: false },
    }
    setIsSaving(true)
    const success = await onSave({
      provider_id: trimmedProviderID,
      provider_name: targetProvider.name || trimmedProviderID,
      previous_provider_id: editing?.provider.id,
      previous_model_id: editing?.model.id,
      base_url: baseURL.trim(),
      adapter_id: adapterID,
      api_key: apiKey.trim(),
      env: env.trim(),
      model: {
        id: trimmedModelID,
        provider_id: trimmedProviderID,
        name: modelName.trim() || trimmedModelID,
        api: {
          id: trimmedModelID,
          url: baseURL.trim(),
          npm: providerAdapterByID(adapterID).npm,
          adapter_id: adapterID,
        },
        capabilities,
        limit: {
          context: Number(contextLimit) || 0,
          output: Number(outputLimit) || 0,
        },
        cost: {
          input: 0,
          output: 0,
          cache: { read: 0, write: 0 },
        },
        status: 'active',
      },
      adapter_options: buildAdapterOptions(),
    })
    setIsSaving(false)
    if (success) reset()
  }

  const changeBaseURL = (value: string) => {
    setBaseURL(value)
  }

  const selectedProviderAdapter = providerAdapterByID(adapterID)
  const requestPreviewURL = useMemo(() => buildRequestPreviewURL(baseURL, adapterID), [baseURL, adapterID])
  const showOpenAIOptions = adapterID === 'openai_responses' || adapterID === 'openai_chat_completions'
  const showAnthropicOptions = adapterID === 'anthropic_messages'
  const showGoogleOptions = adapterID === 'google_gemini'
  const showOpenRouterOptions = adapterID === 'openrouter_chat'
  const reasoningEffortOptions = adapterID === 'openai_responses' ? openAIReasoningEffortOptions : openAICompatibleReasoningEffortOptions

  function buildAdapterOptions() {
    if (adapterID === 'openai_responses') {
      return pruneEmptyRecord({
        reasoning_effort: openAIReasoningEffort,
        reasoning_summary: openAIReasoningSummary,
        text_verbosity: openAITextVerbosity,
      })
    }
    if (adapterID === 'openai_chat_completions') {
      return pruneEmptyRecord({
        reasoning_effort: openAIReasoningEffort,
        text_verbosity: openAITextVerbosity,
      })
    }
    if (adapterID === 'anthropic_messages') {
      return pruneEmptyRecord({
        thinking_type: anthropicThinkingType,
        thinking_display: anthropicThinkingType === 'adaptive' ? anthropicThinkingDisplay : '',
        thinking_budget_tokens: anthropicThinkingType === 'enabled' && Number(anthropicThinkingBudgetTokens) > 0 ? Number(anthropicThinkingBudgetTokens) : undefined,
        effort: anthropicThinkingType !== 'enabled' ? anthropicEffort : '',
      })
    }
    if (adapterID === 'google_gemini') {
      return pruneEmptyRecord({
        thinking_level: googleThinkingLevel,
        include_thoughts: googleIncludeThoughts,
      })
    }
    if (adapterID === 'openrouter_chat') {
      return pruneEmptyRecord({
        reasoning_effort: openRouterReasoningEffort,
      })
    }
    return {}
  }

  useEffect(() => {
    if (!showOpenAIOptions) {
      setOpenAIReasoningEffort('')
      setOpenAIReasoningSummary('')
      setOpenAITextVerbosity('')
      return
    }
    if (!reasoningEffortOptions.includes(openAIReasoningEffort)) {
      setOpenAIReasoningEffort('')
    }
    if (adapterID !== 'openai_responses') {
      setOpenAIReasoningSummary('')
    }
  }, [adapterID, showOpenAIOptions, reasoningEffortOptions, openAIReasoningEffort])
  useEffect(() => {
    if (!showAnthropicOptions) {
      setAnthropicThinkingType('')
      setAnthropicThinkingDisplay('')
      setAnthropicThinkingBudgetTokens('')
      setAnthropicEffort('')
      return
    }
    if (!anthropicThinkingTypeOptions.includes(anthropicThinkingType)) {
      setAnthropicThinkingType('')
    }
    if (anthropicThinkingType !== 'adaptive') {
      setAnthropicThinkingDisplay('')
    }
    if (anthropicThinkingType !== 'enabled') {
      setAnthropicThinkingBudgetTokens('')
    } else {
      setAnthropicEffort('')
    }
    if (!anthropicEffortOptions.includes(anthropicEffort)) {
      setAnthropicEffort('')
    }
  }, [showAnthropicOptions, anthropicThinkingType, anthropicEffort])
  useEffect(() => {
    if (!showGoogleOptions) {
      setGoogleThinkingLevel('')
      setGoogleIncludeThoughts(true)
      return
    }
    if (!googleThinkingLevelOptions.includes(googleThinkingLevel)) {
      setGoogleThinkingLevel('')
    }
  }, [showGoogleOptions, googleThinkingLevel])
  useEffect(() => {
    if (!showOpenRouterOptions) {
      setOpenRouterReasoningEffort('')
      return
    }
    if (!openRouterReasoningEffortOptions.includes(openRouterReasoningEffort)) {
      setOpenRouterReasoningEffort('')
    }
  }, [showOpenRouterOptions, openRouterReasoningEffort])
  const canSave = Boolean(
    (editing?.provider || provider)?.id &&
    baseURL.trim() &&
    adapterID.trim() &&
    modelID.trim() &&
    modelName.trim() &&
    (apiKey.trim() || env.trim()) &&
    contextLimit.trim() &&
    outputLimit.trim()
  )

  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div
            className="fixed inset-0 z-[9998] bg-black/20 backdrop-blur-[1px]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
            onClick={onClose}
          />
          <div className="fixed inset-0 z-[9999] flex items-center justify-center p-5 pointer-events-none">
            <motion.div
              role="dialog"
              aria-modal="true"
              className="pointer-events-auto w-full max-w-[860px] max-h-[86vh] overflow-hidden rounded-2xl border border-border/70 bg-background shadow-[0_24px_80px_rgba(15,23,42,0.22)]"
              initial={{ opacity: 0, y: 14, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 10, scale: 0.98 }}
              transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
            >
              <div className="px-6 py-5 border-b border-border/35 flex items-center justify-between gap-4">
                <div className="min-w-0">
                  <h2 className="text-lg font-semibold text-sidebar-foreground">{editing ? t('models.customDialog.editTitle') : t('models.customDialog.addTitle')}</h2>
                  <p className="text-xs text-sidebar-foreground/45 mt-1 truncate">{editing ? `${editing.provider.name} / ${editing.model.name}` : t('models.customDialog.description', { provider: provider?.name || '' })}</p>
                </div>
                <button onClick={onClose} className="h-9 w-9 rounded-xl bg-sidebar-accent/60 text-sidebar-foreground/55 hover:text-sidebar-foreground hover:bg-sidebar-accent flex items-center justify-center">
                  <X className="w-4 h-4" />
                </button>
              </div>

              <div className="max-h-[calc(86vh-86px)] overflow-y-auto p-6 space-y-4">
                <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
                  <Field label={t('models.customDialog.endpointUrl')} hint={t('models.customDialog.endpointUrlHint')} value={baseURL} onChange={changeBaseURL} placeholder={endpointPlaceholder(adapterID)} required />
                  <label className="space-y-1.5">
                    <FieldLabel label={t('models.customDialog.providerAdapter')} hint={selectedProviderAdapter ? t(selectedProviderAdapter.hintKey) : t('models.customDialog.providerAdapterHint')} align="end" required />
                    <select
                      value={adapterID}
                      onChange={(e) => setAdapterID(normalizeProviderAdapterID(e.target.value))}
                      className="w-full h-10 px-3 rounded-xl border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70"
                    >
                      {providerAdapters.map((item) => <option key={item.id} value={item.id}>{t(item.labelKey)}</option>)}
                    </select>
                  </label>
                  {requestPreviewURL && (
                    <div className="lg:col-span-2">
                      <RequestURLPreview
                        url={requestPreviewURL}
                        warning={false}
                      />
                    </div>
                  )}
                  <Field label={t('models.customDialog.modelId')} value={modelID} onChange={setModelID} placeholder="gpt-4o-compatible" required />
                  <Field label={t('models.customDialog.displayName')} value={modelName} onChange={setModelName} placeholder={t('models.customDialog.displayNamePlaceholder')} required />
                  <Field label={t('models.customDialog.apiKey')} hint={t('models.customDialog.apiKeyHint')} value={apiKey} onChange={setApiKey} placeholder={t('models.customDialog.apiKeyPlaceholder')} type="password" />
                  <Field label={t('models.customDialog.envVar')} hint={t('models.customDialog.envVarHint')} tooltipAlign="end" value={env} onChange={setEnv} placeholder="CUSTOM_API_KEY" />
                  <Field label={t('models.customDialog.contextTokens')} value={contextLimit} onChange={setContextLimit} placeholder="128000" required />
                  <Field label={t('models.customDialog.outputTokens')} value={outputLimit} onChange={setOutputLimit} placeholder="8192" required />
                </div>
                {showOpenAIOptions && (
                  <div className="rounded-xl border border-border/40 bg-sidebar/35 p-4">
                    <div className="mb-3">
                      <h3 className="text-sm font-semibold text-sidebar-foreground">{t('models.customDialog.openaiOptions.title')}</h3>
                    </div>
                    <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
                      <SelectField label={t('models.customDialog.openaiOptions.reasoningEffort')} hint={t('models.customDialog.openaiOptions.reasoningEffortHint')} value={openAIReasoningEffort} onChange={setOpenAIReasoningEffort} options={reasoningEffortOptions} optionLabel={(value) => value ? t(`models.customDialog.openaiOptions.values.${value}`) : t('models.customDialog.openaiOptions.values.default')} />
                      {adapterID === 'openai_responses' && (
                        <SelectField label={t('models.customDialog.openaiOptions.reasoningSummary')} hint={t('models.customDialog.openaiOptions.reasoningSummaryHint')} value={openAIReasoningSummary} onChange={setOpenAIReasoningSummary} options={openAIReasoningSummaryOptions} optionLabel={(value) => value ? t(`models.customDialog.openaiOptions.values.${value}`) : t('models.customDialog.openaiOptions.values.default')} />
                      )}
                      <SelectField label={t('models.customDialog.openaiOptions.textVerbosity')} hint={t('models.customDialog.openaiOptions.textVerbosityHint')} value={openAITextVerbosity} onChange={setOpenAITextVerbosity} options={openAITextVerbosityOptions} optionLabel={(value) => value ? t(`models.customDialog.openaiOptions.values.${value}`) : t('models.customDialog.openaiOptions.values.default')} />
                    </div>
                  </div>
                )}
                {showAnthropicOptions && (
                  <div className="rounded-xl border border-border/40 bg-sidebar/35 p-4">
                    <div className="mb-3">
                      <h3 className="text-sm font-semibold text-sidebar-foreground">{t('models.customDialog.anthropicOptions.title')}</h3>
                    </div>
                    <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
                      <SelectField label={t('models.customDialog.anthropicOptions.thinkingType')} hint={t('models.customDialog.anthropicOptions.thinkingTypeHint')} value={anthropicThinkingType} onChange={setAnthropicThinkingType} options={anthropicThinkingTypeOptions} optionLabel={(value) => value ? t(`models.customDialog.anthropicOptions.values.${value}`) : t('models.customDialog.anthropicOptions.values.default')} />
                      {anthropicThinkingType === 'adaptive' && (
                        <SelectField label={t('models.customDialog.anthropicOptions.thinkingDisplay')} hint={t('models.customDialog.anthropicOptions.thinkingDisplayHint')} value={anthropicThinkingDisplay} onChange={setAnthropicThinkingDisplay} options={anthropicThinkingDisplayOptions} optionLabel={(value) => value ? t(`models.customDialog.anthropicOptions.values.${value}`) : t('models.customDialog.anthropicOptions.values.default')} />
                      )}
                      {anthropicThinkingType !== 'enabled' && (
                        <SelectField label={t('models.customDialog.anthropicOptions.effort')} hint={t('models.customDialog.anthropicOptions.effortHint')} value={anthropicEffort} onChange={setAnthropicEffort} options={anthropicEffortOptions} optionLabel={(value) => value ? t(`models.customDialog.anthropicOptions.values.${value}`) : t('models.customDialog.anthropicOptions.values.default')} />
                      )}
                      {anthropicThinkingType === 'enabled' && (
                        <Field label={t('models.customDialog.anthropicOptions.thinkingBudgetTokens')} hint={t('models.customDialog.anthropicOptions.thinkingBudgetTokensHint')} value={anthropicThinkingBudgetTokens} onChange={setAnthropicThinkingBudgetTokens} placeholder="1024" />
                      )}
                    </div>
                  </div>
                )}
                {showGoogleOptions && (
                  <div className="rounded-xl border border-border/40 bg-sidebar/35 p-4">
                    <div className="mb-3">
                      <h3 className="text-sm font-semibold text-sidebar-foreground">{t('models.customDialog.googleOptions.title')}</h3>
                    </div>
                    <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
                      <SelectField label={t('models.customDialog.googleOptions.thinkingLevel')} hint={t('models.customDialog.googleOptions.thinkingLevelHint')} value={googleThinkingLevel} onChange={setGoogleThinkingLevel} options={googleThinkingLevelOptions} optionLabel={(value) => value ? t(`models.customDialog.googleOptions.values.${value}`) : t('models.customDialog.googleOptions.values.default')} />
                      <ToggleField label={t('models.customDialog.googleOptions.includeThoughts')} hint={t('models.customDialog.googleOptions.includeThoughtsHint')} active={googleIncludeThoughts} onChange={setGoogleIncludeThoughts} />
                    </div>
                  </div>
                )}
                {showOpenRouterOptions && (
                  <div className="rounded-xl border border-border/40 bg-sidebar/35 p-4">
                    <div className="mb-3">
                      <h3 className="text-sm font-semibold text-sidebar-foreground">{t('models.customDialog.openrouterOptions.title')}</h3>
                    </div>
                    <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
                      <SelectField label={t('models.customDialog.openrouterOptions.reasoningEffort')} hint={t('models.customDialog.openrouterOptions.reasoningEffortHint')} value={openRouterReasoningEffort} onChange={setOpenRouterReasoningEffort} options={openRouterReasoningEffortOptions} optionLabel={(value) => value ? t(`models.customDialog.openrouterOptions.values.${value}`) : t('models.customDialog.openrouterOptions.values.default')} />
                    </div>
                  </div>
                )}
                {validationError && <div className="text-xs text-red-500">{validationError}</div>}
                <div className="flex flex-wrap gap-2">
                  <TogglePill active={supportsTools} onClick={() => setSupportsTools((value) => !value)} label={t('models.capabilities.tools')} />
                  <TogglePill active={supportsVision} onClick={() => setSupportsVision((value) => !value)} label={t('models.capabilities.vision')} />
                  <TogglePill active={supportsReasoning} onClick={() => setSupportsReasoning((value) => !value)} label={t('models.capabilities.reasoning')} />
                </div>
                <div className="flex items-start justify-between gap-4 pt-2">
                  <p className="min-w-0 flex-1 text-xs leading-5 text-sidebar-foreground/45">{t('models.customDialog.footerHint')}</p>
                  <div className="flex shrink-0 items-center gap-2">
                    <button onClick={onClose} className="h-10 whitespace-nowrap px-4 rounded-xl bg-sidebar-accent/50 text-sidebar-foreground/70 text-sm font-semibold hover:bg-sidebar-accent/80">
                      {t('models.customDialog.cancel')}
                    </button>
                    <button onClick={save} disabled={isSaving || !canSave} className="h-10 min-w-[112px] whitespace-nowrap px-4 rounded-xl bg-sidebar-accent text-sidebar-foreground text-sm font-semibold hover:bg-sidebar-accent/80 disabled:opacity-50">
                      {isSaving ? t('models.customDialog.saving') : editing ? t('models.customDialog.saveChanges') : t('models.customDialog.saveModel')}
                    </button>
                  </div>
                </div>
              </div>
            </motion.div>
          </div>
        </>
      )}
    </AnimatePresence>
  )
}

function RequiredMark() {
  return <span className="ml-0.5 text-red-500" aria-hidden="true">*</span>
}

function FieldLabel({ label, required = false, hint, align = 'start' }: { label: string; required?: boolean; hint?: string; align?: 'start' | 'end' }) {
  return (
    <span className="flex items-center gap-1.5 text-xs font-medium text-sidebar-foreground/55">
      <span>
        {label}
        {required && <RequiredMark />}
      </span>
      {hint && <HintTooltip hint={hint} align={align} />}
    </span>
  )
}

function Field({ label, value, onChange, placeholder, type = 'text', required = false, hint, tooltipAlign = 'start' }: { label: string; value: string; onChange: (value: string) => void; placeholder?: string; type?: string; required?: boolean; hint?: string; tooltipAlign?: 'start' | 'end' }) {
  return (
    <label className="space-y-1.5">
      <FieldLabel label={label} required={required} hint={hint} align={tooltipAlign} />
      <input value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} type={type} autoComplete="off" autoCorrect="off" autoCapitalize="none" spellCheck={false} className="w-full h-10 px-3 rounded-xl border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70" />
    </label>
  )
}

function SelectField({ label, value, onChange, options, optionLabel, hint, tooltipAlign = 'start' }: { label: string; value: string; onChange: (value: string) => void; options: string[]; optionLabel: (value: string) => string; hint?: string; tooltipAlign?: 'start' | 'end' }) {
  return (
    <label className="space-y-1.5">
      <FieldLabel label={label} hint={hint} align={tooltipAlign} />
      <select
        value={value}
        onChange={(event) => onChange(event.target.value)}
        className="w-full h-10 px-3 rounded-xl border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70"
      >
        {options.map((option) => <option key={option || 'default'} value={option}>{optionLabel(option)}</option>)}
      </select>
    </label>
  )
}

function ToggleField({ label, active, onChange, hint }: { label: string; active: boolean; onChange: (value: boolean) => void; hint?: string }) {
  const { t } = useTranslation('settings')
  return (
    <label className="space-y-1.5">
      <FieldLabel label={label} hint={hint} />
      <button
        type="button"
        onClick={() => onChange(!active)}
        className={cn(
          'flex h-10 w-full items-center justify-between rounded-xl border border-border/40 bg-sidebar px-3 text-sm transition-colors',
          active ? 'text-sidebar-foreground' : 'text-sidebar-foreground/50',
        )}
      >
        <span>{active ? t('models.customDialog.toggle.on') : t('models.customDialog.toggle.off')}</span>
        <span className={cn('relative h-5 w-9 rounded-full transition-colors', active ? 'bg-emerald-500' : 'bg-sidebar-accent')}>
          <span className={cn('absolute top-0.5 h-4 w-4 rounded-full bg-background transition-transform', active ? 'translate-x-4.5' : 'translate-x-0.5')} />
        </span>
      </button>
    </label>
  )
}

function RequestURLPreview({ url, warning = false, warningText }: { url: string; warning?: boolean; warningText?: string }) {
  const { t } = useTranslation('settings')

  return (
    <div className={cn('rounded-xl border px-3 py-2.5', warning ? 'border-amber-500/35 bg-amber-500/5' : 'border-border/40 bg-sidebar/70')}>
      <div className="flex items-start gap-2">
        {warning ? (
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-500" />
        ) : (
          <Info className="mt-0.5 h-4 w-4 shrink-0 text-sidebar-foreground/40" />
        )}
        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="text-xs font-medium text-sidebar-foreground/60">{t('models.customDialog.requestPreviewLabel')}</div>
          <div className="break-all rounded-lg border border-border/30 bg-background/65 px-2 py-1.5 font-mono text-xs leading-5 text-sidebar-foreground/75">
            {url}
          </div>
          {warning && warningText && (
            <p className="text-xs leading-5 text-amber-600 dark:text-amber-400">{warningText}</p>
          )}
        </div>
      </div>
    </div>
  )
}

const tooltipWidth = 256

function HintTooltip({ hint, align = 'start', icon = 'help', label, size = 'sm' }: { hint: string; align?: 'start' | 'end'; icon?: 'help' | 'info'; label?: string; size?: 'sm' | 'md' }) {
  const [position, setPosition] = useState<{ top: number; left: number; placement: 'top' | 'bottom' } | null>(null)

  const open = (element: HTMLSpanElement) => {
    const rect = element.getBoundingClientRect()
    const viewportPadding = 16
    const preferredLeft = align === 'end' ? rect.right - tooltipWidth : rect.left
    const left = Math.min(Math.max(viewportPadding, preferredLeft), window.innerWidth - tooltipWidth - viewportPadding)
    const placement = rect.top > 96 ? 'top' : 'bottom'
    setPosition({ top: placement === 'top' ? rect.top - 8 : rect.bottom + 8, left, placement })
  }

  return (
    <span
      role="button"
      tabIndex={0}
      aria-label={label || hint}
      className={cn(
        'inline-flex items-center justify-center rounded-full text-sidebar-foreground/35 transition-colors hover:text-sidebar-foreground/65 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-border/70',
        size === 'md' ? 'h-6 w-6' : 'h-4 w-4',
      )}
      onMouseEnter={(event) => open(event.currentTarget)}
      onMouseLeave={() => setPosition(null)}
      onFocus={(event) => open(event.currentTarget)}
      onBlur={() => setPosition(null)}
      onClick={(event) => event.preventDefault()}
    >
      {icon === 'info'
        ? <Info className={size === 'md' ? 'h-4 w-4' : 'h-3.5 w-3.5'} />
        : <CircleHelp className={size === 'md' ? 'h-4 w-4' : 'h-3.5 w-3.5'} />}
      {position && createPortal(
        <span
          className="pointer-events-none fixed z-[10000] break-all rounded-lg border border-border/60 bg-background px-3 py-2 text-[11px] font-normal leading-4 text-sidebar-foreground/70 shadow-lg"
          style={{ top: position.top, left: position.left, width: tooltipWidth, transform: position.placement === 'top' ? 'translateY(-100%)' : undefined }}
        >
          {hint}
        </span>,
        document.body,
      )}
    </span>
  )
}

function TogglePill({ active, label, onClick }: { active: boolean; label: string; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className={cn('h-8 px-3 rounded-lg text-xs font-medium transition-colors', active ? 'bg-emerald-500/10 text-emerald-500' : 'bg-sidebar-accent text-sidebar-foreground/55 hover:text-sidebar-foreground')}>
      {label}
    </button>
  )
}

function ProviderAuthPanel({ provider, authDraft, setAuthDraft, onSave, onDisconnect }: { provider: ProviderSpecJSON; authDraft: string; setAuthDraft: (value: string) => void; onSave: () => Promise<void> | void; onDisconnect?: () => void }) {
  const { t } = useTranslation('settings')
  const connected = isProviderUsable(provider.auth_status)
  const envConnected = provider.auth_status === 'env'
  const oauth = provider.auth_status === 'oauth_unsupported'
  const envSource = provider.auth_source?.startsWith('env:') ? provider.auth_source.slice(4) : ''
  const [savedKey, setSavedKey] = useState('')
  const [showKey, setShowKey] = useState(false)
  const [editingKey, setEditingKey] = useState(false)
  const [loadingKey, setLoadingKey] = useState(false)
  const [secretVersion, setSecretVersion] = useState(0)

  useEffect(() => {
    let cancelled = false
    setShowKey(false)
    setEditingKey(false)
    setSavedKey('')
    if (!connected || envConnected) {
      return () => {
        cancelled = true
      }
    }
    setLoadingKey(true)
    getProviderSecret(provider.id)
      .then((secret) => {
        if (!cancelled) {
          setSavedKey(secret.key || '')
        }
      })
      .catch(() => {
        if (!cancelled) {
          setSavedKey('')
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoadingKey(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [provider.id, connected, envConnected, secretVersion])

  const maskSecret = (value: string) => '•'.repeat(Math.min(Math.max(value.length, 8), 32))
  const showingSavedKey = Boolean(savedKey) && !editingKey
  const inputValue = showingSavedKey ? (showKey ? savedKey : maskSecret(savedKey)) : authDraft
  const canToggleVisibility = Boolean(savedKey || authDraft)

  const startEditing = (value = '') => {
    if (showingSavedKey) {
      setEditingKey(true)
      setShowKey(false)
      setAuthDraft(value)
    }
  }

  const handleSave = async () => {
    if (showingSavedKey) {
      startEditing()
      return
    }
    await onSave()
    setEditingKey(false)
    setShowKey(false)
    setSecretVersion((version) => version + 1)
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (!showingSavedKey) {
      return
    }
    if (event.metaKey || event.ctrlKey || event.altKey) {
      return
    }
    if (event.key.length === 1) {
      event.preventDefault()
      startEditing(event.key)
    } else if (event.key === 'Backspace' || event.key === 'Delete') {
      event.preventDefault()
      startEditing()
    }
  }

  const handlePaste = (event: ClipboardEvent<HTMLInputElement>) => {
    if (!showingSavedKey) {
      return
    }
    event.preventDefault()
    startEditing(event.clipboardData.getData('text'))
  }

  return (
    <div className="rounded-lg border border-border/35 bg-sidebar/20 px-4 py-3">
      <div className="flex flex-wrap items-center gap-3">
        <span className={cn('px-2 py-1 rounded-lg text-xs font-medium', envConnected ? 'bg-sky-500/10 text-sky-500' : connected ? 'bg-emerald-500/10 text-emerald-500' : oauth ? 'bg-amber-500/10 text-amber-500' : 'bg-sidebar-accent text-sidebar-foreground/55')}>
          {oauth ? t('models.auth.oauthLater') : envConnected ? (envSource ? t('models.auth.usingEnvName', { env: envSource }) : t('models.auth.usingEnv')) : connected ? t('models.auth.connected') : t('models.auth.missingKey')}
        </span>
        {provider.env?.length ? (
          <span className="min-w-0 truncate text-xs text-sidebar-foreground/40">{provider.env.join(', ')}</span>
        ) : (
          <span className="text-xs text-sidebar-foreground/40">{t('models.auth.customProviderOptions')}</span>
        )}
      </div>
      {!oauth && (
        <div className="mt-3 flex flex-wrap items-center gap-3">
          <div className="relative min-w-[260px] flex-1">
            <input
              value={inputValue}
              onKeyDown={handleKeyDown}
              onPaste={handlePaste}
              onChange={(e) => setAuthDraft(e.target.value)}
              placeholder={loadingKey ? t('models.auth.loadingSavedKey') : provider.env?.[0] ? t('models.auth.apiKeyOrUseEnv', { env: provider.env[0] }) : t('models.auth.apiKey')}
              readOnly={showingSavedKey}
              type={showKey ? 'text' : 'password'}
              autoComplete="off"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              className="w-full h-10 pl-3 pr-11 rounded-lg border border-border/40 bg-sidebar text-sm text-sidebar-foreground focus:outline-none focus:border-border/70"
            />
            <Tooltip content={showKey ? t('models.auth.hideKey') : t('models.auth.showKey')} position="top" containerClassName="absolute right-2 top-1/2 -translate-y-1/2">
              <button
                type="button"
                onClick={() => setShowKey((visible) => !visible)}
                disabled={!canToggleVisibility}
                aria-label={showKey ? t('models.auth.hideKey') : t('models.auth.showKey')}
                className="w-8 h-8 rounded-lg flex items-center justify-center text-sidebar-foreground/45 hover:bg-sidebar-accent hover:text-sidebar-foreground disabled:opacity-30 disabled:hover:bg-transparent"
              >
                {showKey ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
              </button>
            </Tooltip>
          </div>
          <button onClick={handleSave} disabled={!showingSavedKey && !authDraft.trim()} className="h-10 shrink-0 whitespace-nowrap px-4 rounded-lg bg-sidebar-accent text-sidebar-foreground text-sm font-semibold hover:bg-sidebar-accent/80 disabled:opacity-50">
            {showingSavedKey ? t('models.auth.change') : t('models.auth.save')}
          </button>
          {showingSavedKey && onDisconnect && (
            <button
              type="button"
              onClick={onDisconnect}
              className="h-10 shrink-0 whitespace-nowrap px-3 rounded-lg border border-red-500/20 text-sm font-semibold text-red-500 hover:bg-red-500/10"
            >
              {t('models.auth.disconnect')}
            </button>
          )}
        </div>
      )}
    </div>
  )
}

function ModelRow({ provider, model, active, onSetDefault, onEdit, onDelete }: { provider: ProviderSpecJSON; model: ProviderModelJSON; active: boolean; onSetDefault: () => void; onEdit?: () => void; onDelete?: () => void }) {
  const { t } = useTranslation('settings')
  const capabilities = model.capabilities
  const adapter = providerAdapterByID(adapterIDFromModel(model, provider))
  const usable = isModelUsable(provider, model)
  const envSource = model.auth_source?.startsWith('env:') ? model.auth_source.slice(4) : ''
  const tags = [
    capabilities?.toolcall && t('models.capabilities.tools'),
    capabilities?.reasoning && t('models.capabilities.reasoning'),
    capabilities?.input?.image && t('models.capabilities.vision'),
    capabilities?.input?.pdf && t('models.capabilities.pdf'),
  ].filter((tag): tag is string => Boolean(tag))
  return (
    <div className="grid grid-cols-[minmax(220px,1.05fr)_minmax(260px,1.35fr)_auto] items-center gap-4 border-b border-border/30 px-4 py-4 last:border-b-0">
      <div className="min-w-0">
        <div className="flex min-w-0 items-center gap-2">
          <StatusDot status={usable ? model.auth_status : 'missing'} />
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h3 className="text-sm font-semibold text-sidebar-foreground truncate">{model.name}</h3>
              {active && <Check className="w-4 h-4 text-emerald-500 shrink-0" />}
            </div>
            <p className="text-xs text-sidebar-foreground/40 mt-1 truncate">{model.id}</p>
          </div>
        </div>
      </div>
      <div className="min-w-0">
        <div className="flex flex-wrap gap-1.5">
          {model.custom && <span className="px-2 py-0.5 rounded-md bg-amber-500/10 text-[11px] text-amber-500">{t('models.badges.custom')}</span>}
          {tags.map((tag) => <span key={tag} className="px-2 py-0.5 rounded-md bg-sidebar-accent/60 text-[11px] text-sidebar-foreground/65">{tag}</span>)}
          <span className="px-2 py-0.5 rounded-md bg-sidebar-accent/60 text-[11px] text-sidebar-foreground/65">{t('models.tokens.context', { value: formatTokens(model.limit.context) })}</span>
          <span className="px-2 py-0.5 rounded-md bg-sidebar-accent/60 text-[11px] text-sidebar-foreground/65">{t('models.tokens.output', { value: formatTokens(model.limit.output) })}</span>
        </div>
        <div className="mt-2 flex min-w-0 items-center gap-3 text-[11px] text-sidebar-foreground/40">
          <span className="truncate">{t(adapter.labelKey)}</span>
          <span className="shrink-0">{usable ? (envSource ? t('models.auth.usingEnvName', { env: envSource }) : t('models.auth.connected')) : t('models.auth.missingKey')}</span>
          {model.status !== 'active' && <span className="shrink-0">{model.status}</span>}
        </div>
      </div>
      <div className="shrink-0 flex items-center gap-1.5">
        {onEdit && (
          <Tooltip content={t('models.customDialog.editTitle')} position="top" containerClassName="shrink-0">
            <button onClick={onEdit} aria-label={t('models.customDialog.editTitle')} className="h-8 w-8 rounded-lg bg-sidebar-accent text-sidebar-foreground/65 hover:bg-sidebar-accent/80 hover:text-sidebar-foreground flex items-center justify-center">
              <Pencil className="w-3.5 h-3.5" />
            </button>
          </Tooltip>
        )}
        {onDelete && (
          <Tooltip content={t('models.delete.title')} position="top" containerClassName="shrink-0">
            <button onClick={onDelete} aria-label={t('models.delete.title')} className="h-8 w-8 rounded-lg bg-red-500/10 text-red-500 hover:bg-red-500/15 flex items-center justify-center">
              <Trash2 className="w-3.5 h-3.5" />
            </button>
          </Tooltip>
        )}
        <button onClick={onSetDefault} disabled={!usable} className={cn('h-8 px-3 rounded-lg text-xs font-medium transition-colors disabled:opacity-40', active ? 'bg-emerald-500/10 text-emerald-500' : 'bg-sidebar-accent text-sidebar-foreground hover:bg-sidebar-accent/80')}>
          {active ? t('models.default') : t('models.use')}
        </button>
      </div>
    </div>
  )
}

function MenuButton({ active, icon, label, onClick }: { active: boolean; icon: ReactNode; label: string; onClick: () => void }) {
  return (
    <button onClick={onClick} className={cn('w-full flex items-center gap-3 px-3 py-2.5 rounded-lg text-sm font-medium transition-all duration-200', active ? 'bg-sidebar-accent text-sidebar-foreground' : 'text-sidebar-foreground/50 hover:text-sidebar-foreground hover:bg-sidebar-accent/30')}>
      {icon}
      {label}
    </button>
  )
}

function SettingsPage({ title, description, titleAction, actions, children, maxWidth = 'max-w-5xl', contentClassName }: { title: string; description: string; titleAction?: ReactNode; actions?: ReactNode; children: ReactNode; maxWidth?: string; contentClassName?: string }) {
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <SettingsHeader title={title} description={description} titleAction={titleAction} actions={actions} maxWidth={maxWidth} />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className={cn('mx-auto w-full px-8 py-6', maxWidth, contentClassName)}>
          {children}
        </div>
      </div>
    </div>
  )
}

function SettingsHeader({ title, description, descriptionNode, titleAction, actions, maxWidth = 'max-w-5xl' }: { title: string; description?: string; descriptionNode?: ReactNode; titleAction?: ReactNode; actions?: ReactNode; maxWidth?: string }) {
  return (
    <div className="drag-region flex-shrink-0 bg-background" onDoubleClick={() => void toggleTitlebarMaximise()}>
      <div className={cn('mx-auto flex w-full items-start justify-between gap-6 px-8 py-6', maxWidth)}>
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <h1 className="text-2xl font-bold text-sidebar-foreground">{title}</h1>
            {titleAction}
          </div>
          {descriptionNode || (description ? <p className="mt-1 text-sm text-sidebar-foreground/50">{description}</p> : null)}
        </div>
        {actions && <div className="no-drag flex shrink-0 items-center gap-2">{actions}</div>}
      </div>
    </div>
  )
}

function SettingRow({ icon, title, titleHint, description, children }: { icon: ReactNode; title: string; titleHint?: string; description: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-6 py-5 border-b border-border/30 last:border-0">
      <div className="min-w-0">
        <div className="flex items-center gap-2">
          <span className="text-sidebar-foreground/50">{icon}</span>
          <span className="text-sm font-medium text-sidebar-foreground">{title}</span>
          {titleHint && <HintTooltip hint={titleHint} align="start" />}
        </div>
        <p className="text-xs text-sidebar-foreground/40 mt-1">{description}</p>
      </div>
      <div className="flex justify-end">{children}</div>
    </div>
  )
}

function PersonalizationSettingRow({ icon, title, titleHint, description, children }: { icon: ReactNode; title: string; titleHint?: string; description: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-5 rounded-md border-b border-border/25 px-4 py-3.5 last:border-0">
      <div className="min-w-0">
        <div className="flex items-center gap-2">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-sidebar-accent/40 text-sidebar-foreground/55">{icon}</span>
          <span className="text-sm font-medium text-sidebar-foreground">{title}</span>
          {titleHint && <HintTooltip hint={titleHint} align="start" />}
        </div>
        <p className="mt-1.5 max-w-xl text-xs leading-5 text-sidebar-foreground/45">{description}</p>
      </div>
      <div className="flex shrink-0 justify-end pl-3">{children}</div>
    </div>
  )
}

function StatusDot({ status }: { status?: string }) {
  const cls = status === 'configured' ? 'bg-emerald-500' : status === 'env' ? 'bg-sky-500' : status === 'oauth_unsupported' ? 'bg-amber-500' : 'bg-sidebar-foreground/25'
  return <span className={cn('w-2 h-2 rounded-full shrink-0', cls)} />
}

function formatTokens(value?: number) {
  if (!value) return '0'
  if (value >= 1_000_000) return `${Math.round(value / 100_000) / 10}M`
  if (value >= 1_000) return `${Math.round(value / 100) / 10}K`
  return String(value)
}
