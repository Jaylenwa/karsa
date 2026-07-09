import { useRef, useState, useEffect, useMemo } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence } from 'motion/react'
import { AlertTriangle, Check, ChevronDown, Plus, Search } from 'lucide-react'
import { cn } from '@/utils/cn'
import { isModelUsable, modelRefToString, useModels } from '@/contexts/DataContext'
import { useToast } from '@/contexts/ToastContext'
import { useTranslation } from 'react-i18next'
import { GetSessionModel, SetSessionModel } from '@/wailsjs/go/app/App'
import { getFloatingMenuPosition } from '@/utils/floatingMenuPosition'
import { AnimatedFloatingMenu } from './AnimatedFloatingMenu'

interface ModelSelectorProps {
  chatId?: string
  disabled?: boolean
  pendingModel?: string
  onModelChange?: (modelName: string) => void
  onValidityChange?: (valid: boolean) => void
  onNavigateToSettings?: () => void
}

export function ModelSelector({ chatId, disabled, pendingModel, onModelChange, onValidityChange, onNavigateToSettings }: ModelSelectorProps) {
  const { t } = useTranslation('chat')
  const toast = useToast()
  const { providers, activeModel } = useModels()
  const [sessionModel, setSessionModel] = useState<string | null>(null)
  const [isModelMenuOpen, setIsModelMenuOpen] = useState(false)
  const [query, setQuery] = useState('')
  const modelMenuRef = useRef<HTMLDivElement>(null)
  const modelButtonRef = useRef<HTMLButtonElement>(null)
  const configuredProviders = useMemo(() => providers
    .map((provider) => ({
      ...provider,
      models: provider.models.filter((model) => isModelUsable(provider, model)),
    }))
    .filter((provider) => provider.models.length > 0), [providers])

  useEffect(() => {
    if (pendingModel) {
      setSessionModel(pendingModel)
      return
    }
    if (chatId) {
      GetSessionModel(chatId).then((m) => {
        setSessionModel(m || null)
      }).catch(() => {
        setSessionModel(null)
      })
    } else {
      setSessionModel(null)
    }
  }, [chatId, pendingModel])

  useEffect(() => {
    if (!isModelMenuOpen) return
    const handleClickOutside = (e: MouseEvent) => {
      if (modelMenuRef.current && !modelMenuRef.current.contains(e.target as Node) &&
          modelButtonRef.current && !modelButtonRef.current.contains(e.target as Node)) {
        setIsModelMenuOpen(false)
      }
    }
    document.addEventListener('mousedown', handleClickOutside)
    return () => document.removeEventListener('mousedown', handleClickOutside)
  }, [isModelMenuOpen])

  const options = useMemo(() => configuredProviders.flatMap((provider) =>
    provider.models.map((model) => ({
      provider,
      model,
      value: modelRefToString({ provider_id: provider.id, model_id: model.id }),
    })),
  ), [configuredProviders])

  const firstConfiguredModel = options[0]?.value || ''
  const activeConfiguredModel = options.some((item) => item.value === activeModel) ? activeModel : ''
  const pendingConfiguredModel = pendingModel && options.some((item) => item.value === pendingModel) ? pendingModel : ''
  const sessionConfiguredModel = sessionModel && options.some((item) => item.value === sessionModel) ? sessionModel : ''
  const currentModel = pendingConfiguredModel || sessionConfiguredModel || activeConfiguredModel || firstConfiguredModel
  const isValid = currentModel ? options.some((m) => m.value === currentModel) : true
  const noModels = options.length === 0

  const filteredProviders = useMemo(() => {
    const q = query.trim().toLowerCase()
    const modelScore = (model: typeof providers[number]['models'][number]) => {
      const name = model.name.toLowerCase()
      const id = model.id.toLowerCase()
      if (name === q || id === q) return 60
      if (name.startsWith(q) || id.startsWith(q)) return 45
      if (name.includes(q) || id.includes(q)) return 25
      return 0
    }
    const providerScore = (provider: typeof providers[number]) => {
      const name = provider.name.toLowerCase()
      const id = provider.id.toLowerCase()
      if (name === q || id === q) return 100
      if (name.startsWith(q) || id.startsWith(q)) return 85
      if (name.includes(q) || id.includes(q)) return 70
      return 0
    }

    const groups = configuredProviders.map((provider, index) => {
      const scoredModels = provider.models
        .map((model, modelIndex) => ({ model, score: q ? modelScore(model) : 1, modelIndex }))
        .filter((item) => {
          if (!q) return true
          return providerScore(provider) > 0 || item.score > 0
        })
        .sort((a, b) => q ? (b.score - a.score || a.modelIndex - b.modelIndex) : a.modelIndex - b.modelIndex)
      const models = scoredModels.map((item) => item.model).slice(0, q ? 40 : 12)
      const score = q ? Math.max(providerScore(provider), ...scoredModels.map((item) => item.score)) : 1
      return { provider, models, score, index }
    }).filter((group) => group.models.length > 0)

    return q
      ? groups.sort((a, b) => b.score - a.score || a.provider.name.localeCompare(b.provider.name))
      : groups.sort((a, b) => a.index - b.index)
  }, [configuredProviders, query])

  useEffect(() => {
    onValidityChange?.(noModels ? false : isValid)
  }, [isValid, noModels, onValidityChange])

  if (noModels) {
    return (
      <button type='button' onClick={onNavigateToSettings} className='h-8 px-2.5 rounded-lg inline-flex items-center gap-1.5 text-xs font-medium text-primary hover:bg-primary/10 transition-colors'>
        <Plus className='w-3.5 h-3.5' />
        <span>{t('addModel')}</span>
      </button>
    )
  }

  const currentLabel = options.find((item) => item.value === currentModel)

  const handleSelect = async (modelName: string) => {
    const previousModel = currentModel
    setIsModelMenuOpen(false)
    setSessionModel(modelName)
    onModelChange?.(modelName)
    if (chatId) {
      try {
        const result = await SetSessionModel(chatId, modelName)
        if (result?.success === false) {
          throw new Error(String(result.error || 'Failed to switch model'))
        }
      } catch (error) {
        setSessionModel(previousModel)
        onModelChange?.(previousModel || '')
        toast.error(error instanceof Error ? error.message : 'Failed to switch model')
      }
    }
  }

  return (
    <div className='relative'>
      <button
        ref={modelButtonRef}
        type='button'
        onClick={() => { if (!disabled) setIsModelMenuOpen(!isModelMenuOpen) }}
        className={cn(
          'h-8 px-2.5 rounded-lg inline-flex items-center gap-1.5 text-xs font-medium transition-colors',
          !isValid
            ? 'text-destructive hover:bg-destructive/10'
            : disabled
              ? 'text-muted-foreground/50 cursor-not-allowed'
              : 'text-muted-foreground hover:text-foreground hover:bg-muted/50',
        )}
      >
        {!isValid && <AlertTriangle className='w-3.5 h-3.5 flex-shrink-0' />}
        <span className={cn('max-w-[160px] truncate', !isValid && 'text-destructive')}>
          {currentLabel ? currentLabel.model.name : currentModel || t('selectModel')}
        </span>
        {!disabled && <ChevronDown className={cn('w-3 h-3 transition-transform duration-200', isModelMenuOpen && 'rotate-180')} />}
      </button>
      {typeof document !== 'undefined' && createPortal(
        <AnimatePresence>
          {isModelMenuOpen && !disabled && (
            <AnimatedFloatingMenu
              ref={modelMenuRef}
              className='fixed z-50 max-h-[310px] w-[360px] overflow-hidden rounded-[11px] border border-[#ececec] bg-white px-[9px] py-[9px] shadow-[0_3px_11px_rgba(0,0,0,0.12)]'
              style={getFloatingMenuPosition(modelButtonRef.current, {
                align: 'right',
                estimatedHeight: 310,
                estimatedWidth: 360,
              })}
            >
              <div className='relative mb-[8px]'>
                <Search className='absolute left-[10px] top-1/2 h-[14px] w-[14px] -translate-y-1/2 text-[#9a9a9a]' strokeWidth={1.9} />
                <input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder='Search models'
                  autoComplete='off'
                  autoCorrect='off'
                  autoCapitalize='none'
                  spellCheck={false}
                  className='h-[32px] w-full rounded-md border border-[#ececec] bg-white pl-[32px] pr-[10px] text-[13px] leading-[18px] text-[#202020] outline-none placeholder:text-[#b2b2b2] focus:border-[#d8d8d8]'
                />
              </div>
              <div className='max-h-[248px] overflow-y-auto'>
                {filteredProviders.map(({ provider, models }) => (
                  <div key={provider.id} className='pb-[6px] last:pb-0'>
                    <div className='px-[2px] py-[5px] text-[10.5px] font-normal leading-[14px] text-[#b2b2b2]'>{provider.name}</div>
                    {models.map((model) => {
                      const value = modelRefToString({ provider_id: provider.id, model_id: model.id })
                      return (
                        <button
                          key={value}
                          onClick={() => handleSelect(value)}
                          className={cn(
                            'flex min-h-[38px] w-full items-center gap-[8px] overflow-visible rounded-md px-[7px] text-left transition-colors',
                            'text-[#202020] hover:bg-[#f7f7f7]',
                          )}
                        >
                          <div className='min-w-0 flex-1'>
                            <div className='truncate text-[13px] font-normal leading-[18px]'>{model.name}</div>
                            <div className='truncate text-[10.5px] font-normal leading-[14px] text-[#9a9a9a]'>{model.id}</div>
                          </div>
                          {value === currentModel && <Check className='h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />}
                        </button>
                      )
                    })}
                  </div>
                ))}
              </div>
            </AnimatedFloatingMenu>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </div>
  )
}
