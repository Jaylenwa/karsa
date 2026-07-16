import { createContext, useCallback, useContext, useEffect, useState, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { getConfig, setSetting } from '@/services/api'
import { languageDirection, supportedLanguageCodes, type SupportedLanguage } from '@/locales/config'

const AUTO_LANGUAGE = 'auto'
const FALLBACK_LANGUAGE = 'en-US'
type LanguagePreference = SupportedLanguage | typeof AUTO_LANGUAGE

interface LanguageContextValue {
  language: string
  resolvedLanguage: string
  changeLanguage: (lang: string) => Promise<void>
  isLoading: boolean
}

const LanguageContext = createContext<LanguageContextValue | null>(null)

function isSupportedLanguage(value?: string | null): value is SupportedLanguage {
  return supportedLanguageCodes.includes(value as SupportedLanguage)
}

function mapLanguageTag(tag?: string | null): SupportedLanguage | null {
  if (!tag) return null

  const normalized = tag.replace(/_/g, '-').toLowerCase()
  const direct = supportedLanguageCodes.find((lang) => lang.toLowerCase() === normalized)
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
  if (normalized.startsWith('de')) return 'de-DE'
  if (normalized.startsWith('fr')) return 'fr-FR'
  if (normalized.startsWith('pt')) return 'pt-BR'
  if (normalized.startsWith('es')) return 'es-ES'
  if (normalized.startsWith('pl')) return 'pl-PL'
  if (normalized.startsWith('it')) return 'it-IT'
  if (normalized.startsWith('id')) return 'id-ID'
  if (normalized.startsWith('vi')) return 'vi-VN'
  if (normalized.startsWith('tr')) return 'tr-TR'
  if (normalized.startsWith('ru')) return 'ru-RU'
  if (normalized.startsWith('ar')) return 'ar'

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
    document.documentElement.lang = resolved
    document.documentElement.dir = languageDirection(resolved)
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
      document.documentElement.lang = nextResolved
      document.documentElement.dir = languageDirection(nextResolved)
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
