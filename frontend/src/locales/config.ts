export const supportedLanguages = [
  { value: 'zh-CN', label: '中文（中国）', direction: 'ltr' },
  { value: 'zh-TW', label: '中文（台灣）', direction: 'ltr' },
  { value: 'en-US', label: 'English (US)', direction: 'ltr' },
  { value: 'ja-JP', label: '日本語', direction: 'ltr' },
  { value: 'ko-KR', label: '한국어', direction: 'ltr' },
  { value: 'de-DE', label: 'Deutsch', direction: 'ltr' },
  { value: 'fr-FR', label: 'Français', direction: 'ltr' },
  { value: 'pt-BR', label: 'Português (Brasil)', direction: 'ltr' },
  { value: 'es-ES', label: 'Español', direction: 'ltr' },
  { value: 'pl-PL', label: 'Polski', direction: 'ltr' },
  { value: 'it-IT', label: 'Italiano', direction: 'ltr' },
  { value: 'id-ID', label: 'Bahasa Indonesia', direction: 'ltr' },
  { value: 'vi-VN', label: 'Tiếng Việt', direction: 'ltr' },
  { value: 'tr-TR', label: 'Türkçe', direction: 'ltr' },
  { value: 'ru-RU', label: 'Русский', direction: 'ltr' },
  { value: 'ar', label: 'العربية', direction: 'rtl' },
] as const

export type SupportedLanguage = (typeof supportedLanguages)[number]['value']

export const supportedLanguageCodes = supportedLanguages.map(({ value }) => value) as SupportedLanguage[]

export function languageDirection(language: SupportedLanguage) {
  return supportedLanguages.find(({ value }) => value === language)?.direction || 'ltr'
}
