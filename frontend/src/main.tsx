import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import '@/i18n'
import { LanguageProvider } from '@/contexts/LanguageContext'
import { ToastProvider } from '@/contexts/ToastContext'
import { SkillsProvider, ModelsProvider } from '@/contexts/DataContext'
import App from './App'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ToastProvider>
      <LanguageProvider>
        <SkillsProvider>
          <ModelsProvider>
            <App />
          </ModelsProvider>
        </SkillsProvider>
      </LanguageProvider>
    </ToastProvider>
  </StrictMode>,
)