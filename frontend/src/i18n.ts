import i18n, { type Resource } from 'i18next'
import { initReactI18next } from 'react-i18next'

const modules = import.meta.glob('./locales/*/*.json', { eager: true, import: 'default' }) as Record<string, object>
const resources: Resource = {}

for (const [file, messages] of Object.entries(modules)) {
  const match = file.match(/^\.\/locales\/([^/]+)\/([^/]+)\.json$/)
  if (!match) continue
  const [, namespace, locale] = match
  resources[locale] ||= {}
  resources[locale][namespace] = messages
}

i18n.use(initReactI18next).init({
  resources,
  fallbackLng: 'en-US',
  defaultNS: 'common',
  ns: ['common', 'settings', 'chat', 'skills', 'markdown', 'swarm', 'automation'],
  interpolation: { escapeValue: false },
})

export default i18n
