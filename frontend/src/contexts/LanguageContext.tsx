import { createContext, useCallback, useContext, useEffect, useState, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { getConfig, setSetting } from '@/services/api'

const AUTO_LANGUAGE = 'auto'
const FALLBACK_LANGUAGE = 'en-US'
const supportedLanguages = ['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR'] as const

type SupportedLanguage = typeof supportedLanguages[number]
type LanguagePreference = SupportedLanguage | typeof AUTO_LANGUAGE

interface LanguageContextValue {
  language: string
  resolvedLanguage: string
  changeLanguage: (lang: string) => Promise<void>
  isLoading: boolean
}

const LanguageContext = createContext<LanguageContextValue | null>(null)

function isSupportedLanguage(value?: string | null): value is SupportedLanguage {
  return supportedLanguages.includes(value as SupportedLanguage)
}

function mapLanguageTag(tag?: string | null): SupportedLanguage | null {
  if (!tag) return null

  const normalized = tag.replace(/_/g, '-').toLowerCase()
  const direct = supportedLanguages.find((lang) => lang.toLowerCase() === normalized)
  if (direct) return direct

  if (normalized.startsWith('zh')) {
    if (normalized.includes('hant') || normalized.includes('-tw') || normalized.includes('-hk') || normalized.includes('-mo')) {
      return 'zh-TW'
    }
    return 'zh-CN'
  }
  if (normalized.startsWith('en')) return 'en-US'
  if (normalized.startsWith('ja')) return 'ja-JP'
  if (normalized.startsWith('ko')) return 'ko-KR'

  return null
}

function detectSystemLanguage(): SupportedLanguage {
  if (typeof navigator === 'undefined') return FALLBACK_LANGUAGE

  const candidates = [
    ...(Array.isArray(navigator.languages) ? navigator.languages : []),
    navigator.language,
  ]

  for (const candidate of candidates) {
    const mapped = mapLanguageTag(candidate)
    if (mapped) return mapped
  }

  return FALLBACK_LANGUAGE
}

function normalizeLanguagePreference(value?: string | null): LanguagePreference {
  if (value === AUTO_LANGUAGE) return AUTO_LANGUAGE
  if (isSupportedLanguage(value)) return value
  return mapLanguageTag(value) || AUTO_LANGUAGE
}

function resolveLanguagePreference(preference: LanguagePreference): SupportedLanguage {
  return preference === AUTO_LANGUAGE ? detectSystemLanguage() : preference
}

export function LanguageProvider({ children }: { children: ReactNode }) {
  const { i18n } = useTranslation()
  const [language, setLanguage] = useState<string>(AUTO_LANGUAGE)
  const [resolvedLanguage, setResolvedLanguage] = useState<string>(() => detectSystemLanguage())
  const [isLoading, setIsLoading] = useState(true)

  const applyLanguagePreference = useCallback(async (preference: LanguagePreference) => {
    const resolved = resolveLanguagePreference(preference)
    setLanguage(preference)
    setResolvedLanguage(resolved)
    await i18n.changeLanguage(resolved)
  }, [i18n])

  useEffect(() => {
    const loadLanguage = async () => {
      try {
        const config = await getConfig()
        await applyLanguagePreference(normalizeLanguagePreference(config.language))
      } catch (err) {
        console.error('Failed to load language setting:', err)
        await applyLanguagePreference(AUTO_LANGUAGE)
      } finally {
        setIsLoading(false)
      }
    }
    loadLanguage()
  }, [applyLanguagePreference])

  useEffect(() => {
    if (language !== AUTO_LANGUAGE || typeof window === 'undefined') return

    const handleLanguageChange = () => {
      const nextResolved = detectSystemLanguage()
      setResolvedLanguage(nextResolved)
      void i18n.changeLanguage(nextResolved)
    }

    window.addEventListener('languagechange', handleLanguageChange)
    return () => window.removeEventListener('languagechange', handleLanguageChange)
  }, [i18n, language])

  const changeLanguage = async (newLang: string) => {
    try {
      const preference = normalizeLanguagePreference(newLang)
      await setSetting('language', preference)
      await applyLanguagePreference(preference)
    } catch (err) {
      console.error('Failed to change language:', err)
    }
  }

  return (
    <LanguageContext.Provider value={{ language, resolvedLanguage, changeLanguage, isLoading }}>
      {children}
    </LanguageContext.Provider>
  )
}

export function useLanguage() {
  const context = useContext(LanguageContext)
  if (!context) {
    throw new Error('useLanguage must be used within LanguageProvider')
  }
  return context
}
