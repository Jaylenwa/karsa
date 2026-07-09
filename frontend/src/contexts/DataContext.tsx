import { createContext, useContext, useState, useCallback, useEffect, type ReactNode } from 'react'
import { listSkills, listProviders, refreshProviderCatalog, setActiveModelRef, setProviderAuth, upsertCustomModel, upsertCustomProvider, deleteCustomProvider, deleteCustomModel } from '@/services/api'
import type { SkillDefinition, ProviderSpecJSON, ProviderModelJSON, ModelRefJSON, SetProviderAuthRequest, UpsertCustomModelRequest, UpsertCustomProviderRequest, DeleteCustomProviderRequest, DeleteCustomModelRequest } from '@/services/types'

interface SkillsContextValue {
  skills: SkillDefinition[]
  refreshSkills: () => Promise<void>
}

const SkillsContext = createContext<SkillsContextValue | null>(null)

export function SkillsProvider({ children }: { children: ReactNode }) {
  const [skills, setSkills] = useState<SkillDefinition[]>([])

  const refreshSkills = useCallback(async () => {
    try {
      const skillList = await listSkills()
      setSkills(skillList)
    } catch (err) {
      console.error('Failed to load skills:', err)
    }
  }, [])

  useEffect(() => {
    refreshSkills()
  }, [refreshSkills])

  return (
    <SkillsContext.Provider value={{ skills, refreshSkills }}>
      {children}
    </SkillsContext.Provider>
  )
}

export function useSkills(): SkillsContextValue {
  const ctx = useContext(SkillsContext)
  if (!ctx) throw new Error('useSkills must be used within SkillsProvider')
  return ctx
}

interface ModelsContextValue {
  providers: ProviderSpecJSON[]
  activeModel: string
  activeModelRef?: ModelRefJSON
  refreshModels: () => Promise<void>
  refreshCatalog: () => Promise<boolean>
  handleSetActiveModel: (modelId: string) => Promise<boolean>
  handleSetActiveModelRef: (model: ModelRefJSON) => Promise<boolean>
  handleSetProviderAuth: (req: SetProviderAuthRequest) => Promise<boolean>
  handleUpsertCustomProvider: (req: UpsertCustomProviderRequest) => Promise<boolean>
  handleDeleteCustomProvider: (req: DeleteCustomProviderRequest) => Promise<boolean>
  handleUpsertCustomModel: (req: UpsertCustomModelRequest) => Promise<boolean>
  handleDeleteCustomModel: (req: DeleteCustomModelRequest) => Promise<boolean>
}

const ModelsContext = createContext<ModelsContextValue | null>(null)

export function modelRefToString(ref?: ModelRefJSON | null): string {
  if (!ref?.provider_id || !ref?.model_id) return ''
  return `${ref.provider_id}/${ref.model_id}${ref.variant ? `#${ref.variant}` : ''}`
}

export function modelStringToRef(value: string): ModelRefJSON | undefined {
  if (!value) return undefined
  const [base, variant] = value.split('#')
  const slash = base.indexOf('/')
  if (slash <= 0) return undefined
  return {
    provider_id: base.slice(0, slash),
    model_id: base.slice(slash + 1),
    variant,
  }
}

function isProviderUsable(authStatus?: string) {
  return authStatus === 'configured' || authStatus === 'env'
}

export function isModelUsable(provider: ProviderSpecJSON, model: ProviderModelJSON) {
  return isProviderUsable(model.auth_status || (model.custom ? undefined : provider.auth_status))
}

function modelRefExists(providers: ProviderSpecJSON[], ref?: ModelRefJSON): boolean {
  if (!ref?.provider_id || !ref?.model_id) return false
  return providers.some((provider) =>
    provider.id === ref.provider_id &&
    provider.models.some((model) => model.id === ref.model_id && isModelUsable(provider, model)),
  )
}

function normalizeActiveModelRef(providers: ProviderSpecJSON[], ref?: ModelRefJSON): ModelRefJSON | undefined {
  return modelRefExists(providers, ref) ? ref : undefined
}

export function ModelsProvider({ children }: { children: ReactNode }) {
  const [providers, setProviders] = useState<ProviderSpecJSON[]>([])
  const [activeModelRef, setActiveModelRefState] = useState<ModelRefJSON | undefined>(undefined)

  const refreshModels = useCallback(async () => {
    try {
      const providerRes = await listProviders()
      const nextProviders = providerRes.providers || []
      setProviders(nextProviders)
      setActiveModelRefState(normalizeActiveModelRef(nextProviders, providerRes.model))
    } catch (err) {
      console.error('Failed to load providers:', err)
    }
  }, [])

  useEffect(() => {
    refreshModels()
  }, [refreshModels])

  const refreshCatalog = useCallback(async (): Promise<boolean> => {
    try {
      const providerRes = await refreshProviderCatalog()
      const nextProviders = providerRes.providers || []
      setProviders(nextProviders)
      setActiveModelRefState(normalizeActiveModelRef(nextProviders, providerRes.model))
      return true
    } catch (err) {
      console.error('Failed to refresh provider catalog:', err)
      return false
    }
  }, [])

  const handleSetActiveModelRef = useCallback(async (model: ModelRefJSON): Promise<boolean> => {
    const prev = activeModelRef
    setActiveModelRefState(model)
    try {
      await setActiveModelRef(model)
      await refreshModels()
      return true
    } catch {
      setActiveModelRefState(prev)
      return false
    }
  }, [activeModelRef, refreshModels])

  const handleSetActiveModel = useCallback(async (modelId: string): Promise<boolean> => {
    const ref = modelStringToRef(modelId)
    if (!ref) return false
    return handleSetActiveModelRef(ref)
  }, [handleSetActiveModelRef])

  const handleSetProviderAuth = useCallback(async (req: SetProviderAuthRequest): Promise<boolean> => {
    try {
      const res = await setProviderAuth(req)
      if (res.success) {
        await refreshModels()
        return true
      }
      return false
    } catch {
      return false
    }
  }, [refreshModels])

  const handleUpsertCustomProvider = useCallback(async (req: UpsertCustomProviderRequest): Promise<boolean> => {
    try {
      const providerRes = await upsertCustomProvider(req)
      const nextProviders = providerRes.providers || []
      setProviders(nextProviders)
      setActiveModelRefState(normalizeActiveModelRef(nextProviders, providerRes.model))
      return true
    } catch (err) {
      console.error('Failed to save custom provider:', err)
      return false
    }
  }, [])

  const handleUpsertCustomModel = useCallback(async (req: UpsertCustomModelRequest): Promise<boolean> => {
    try {
      const providerRes = await upsertCustomModel(req)
      const nextProviders = providerRes.providers || []
      setProviders(nextProviders)
      setActiveModelRefState(normalizeActiveModelRef(nextProviders, providerRes.model))
      return true
    } catch (err) {
      console.error('Failed to save custom model:', err)
      return false
    }
  }, [])

  const handleDeleteCustomProvider = useCallback(async (req: DeleteCustomProviderRequest): Promise<boolean> => {
    try {
      const providerRes = await deleteCustomProvider(req)
      const nextProviders = providerRes.providers || []
      setProviders(nextProviders)
      setActiveModelRefState(normalizeActiveModelRef(nextProviders, providerRes.model))
      return true
    } catch (err) {
      console.error('Failed to delete custom provider:', err)
      return false
    }
  }, [])

  const handleDeleteCustomModel = useCallback(async (req: DeleteCustomModelRequest): Promise<boolean> => {
    try {
      const providerRes = await deleteCustomModel(req)
      const nextProviders = providerRes.providers || []
      setProviders(nextProviders)
      setActiveModelRefState(normalizeActiveModelRef(nextProviders, providerRes.model))
      return true
    } catch (err) {
      console.error('Failed to delete custom model:', err)
      return false
    }
  }, [])

  return (
    <ModelsContext.Provider
      value={{
        providers,
        activeModel: modelRefToString(activeModelRef),
        activeModelRef,
        refreshModels,
        refreshCatalog,
        handleSetActiveModel,
        handleSetActiveModelRef,
        handleSetProviderAuth,
        handleUpsertCustomProvider,
        handleDeleteCustomProvider,
        handleUpsertCustomModel,
        handleDeleteCustomModel,
      }}
    >
      {children}
    </ModelsContext.Provider>
  )
}

export function useModels(): ModelsContextValue {
  const ctx = useContext(ModelsContext)
  if (!ctx) throw new Error('useModels must be used within ModelsProvider')
  return ctx
}
