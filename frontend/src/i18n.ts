import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'

import common_zhCN from './locales/common/zh-CN.json'
import common_zhTW from './locales/common/zh-TW.json'
import common_enUS from './locales/common/en-US.json'
import common_jaJP from './locales/common/ja-JP.json'
import common_koKR from './locales/common/ko-KR.json'

import settings_zhCN from './locales/settings/zh-CN.json'
import settings_zhTW from './locales/settings/zh-TW.json'
import settings_enUS from './locales/settings/en-US.json'
import settings_jaJP from './locales/settings/ja-JP.json'
import settings_koKR from './locales/settings/ko-KR.json'

import chat_zhCN from './locales/chat/zh-CN.json'
import chat_zhTW from './locales/chat/zh-TW.json'
import chat_enUS from './locales/chat/en-US.json'
import chat_jaJP from './locales/chat/ja-JP.json'
import chat_koKR from './locales/chat/ko-KR.json'

import skills_zhCN from './locales/skills/zh-CN.json'
import skills_zhTW from './locales/skills/zh-TW.json'
import skills_enUS from './locales/skills/en-US.json'
import skills_jaJP from './locales/skills/ja-JP.json'
import skills_koKR from './locales/skills/ko-KR.json'

import markdown_zhCN from './locales/markdown/zh-CN.json'
import markdown_zhTW from './locales/markdown/zh-TW.json'
import markdown_enUS from './locales/markdown/en-US.json'
import markdown_jaJP from './locales/markdown/ja-JP.json'
import markdown_koKR from './locales/markdown/ko-KR.json'

import swarm_zhCN from './locales/swarm/zh-CN.json'
import swarm_zhTW from './locales/swarm/zh-TW.json'
import swarm_enUS from './locales/swarm/en-US.json'
import swarm_jaJP from './locales/swarm/ja-JP.json'
import swarm_koKR from './locales/swarm/ko-KR.json'

import automation_zhCN from './locales/automation/zh-CN.json'
import automation_zhTW from './locales/automation/zh-TW.json'
import automation_enUS from './locales/automation/en-US.json'
import automation_jaJP from './locales/automation/ja-JP.json'
import automation_koKR from './locales/automation/ko-KR.json'

const resources = {
  'zh-CN': { common: common_zhCN, settings: settings_zhCN, chat: chat_zhCN, skills: skills_zhCN, markdown: markdown_zhCN, swarm: swarm_zhCN, automation: automation_zhCN },
  'zh-TW': { common: common_zhTW, settings: settings_zhTW, chat: chat_zhTW, skills: skills_zhTW, markdown: markdown_zhTW, swarm: swarm_zhTW, automation: automation_zhTW },
  'en-US': { common: common_enUS, settings: settings_enUS, chat: chat_enUS, skills: skills_enUS, markdown: markdown_enUS, swarm: swarm_enUS, automation: automation_enUS },
  'ja-JP': { common: common_jaJP, settings: settings_jaJP, chat: chat_jaJP, skills: skills_jaJP, markdown: markdown_jaJP, swarm: swarm_jaJP, automation: automation_jaJP },
  'ko-KR': { common: common_koKR, settings: settings_koKR, chat: chat_koKR, skills: skills_koKR, markdown: markdown_koKR, swarm: swarm_koKR, automation: automation_koKR },
}

i18n.use(initReactI18next).init({
  resources,
  fallbackLng: 'en-US',
  defaultNS: 'common',
  ns: ['common', 'settings', 'chat', 'skills', 'markdown', 'swarm', 'automation'],
  interpolation: { escapeValue: false },
})

export default i18n