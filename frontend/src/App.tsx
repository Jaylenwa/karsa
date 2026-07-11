import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { motion, AnimatePresence } from 'motion/react'
import { cn } from '@/utils/cn'
import { Github, PanelLeftOpen, PanelLeftClose, PanelRightOpen, PanelRightClose, Terminal, Smartphone } from 'lucide-react'
import { CheckForUpdates, Health, OpenRepositoryPage, OpenUpdatePage } from '@/wailsjs/go/app/App'
import type { app as appModels } from '@/wailsjs/go/models'
import { useSkills } from '@/contexts/DataContext'
import { useChat } from './hooks/useChat'
import { Sidebar } from './components/chat/Sidebar'
import { MessageList } from './components/chat/MessageList'
import type { FileManagerRoot } from './components/chat/FileManagerPanel'
import type { PendingFileAttachment } from './components/chat/ChatInput'
import { RightWorkspacePanel, type RightWorkspaceTab } from './components/chat/RightWorkspacePanel'
import { TerminalPanel } from './components/chat/TerminalPanel'
import { SkillPanel } from './components/chat/SkillPanel'
import { AutomationPanel } from './components/automation/AutomationPanel'
import { SettingsPanel } from './components/settings/SettingsPanel'
import { OverviewToggleButton } from './components/chat/OverviewToggleButton'
import { OverviewPanel } from './components/chat/OverviewPanel'
import { QuestionRail, type QuestionRailItem } from './components/chat/QuestionRail'
import { ChannelsPopover } from './components/channels/ChannelsPopover'
import { MCPElicitationModal } from './components/mcp/MCPElicitationModal'
import type { AutomationChatStartedEvent, Message, ProjectInfo, StreamBlock, SubAgentTranscript, ToolCallBlock } from './services/types'
import { listProjects, rewind, getChat, getSubAgentTranscript, getIMChatID, ensureIMChat, getIMReadiness, invalidateRewindDiffStatsCache, type IMReadiness, type RewindMode } from './services/api'
import { useToast } from './contexts/ToastContext'
import { toggleTitlebarMaximise } from './utils/windowControls'
import { getBrowserPlatform, getRuntimePlatform, type RuntimePlatform } from './utils/platform'
import { displayPathLabel, pathBasename } from './utils/pathDisplay'
import { EventsOn, WindowIsFullscreen } from './wailsjs/runtime/runtime'
import { useTranslation } from 'react-i18next'

const SIDEBAR_MIN_WIDTH = 200
const SIDEBAR_MAX_WIDTH = 480
const SIDEBAR_DEFAULT_WIDTH = 240

type SubAgentOpenInfo = {
  agentType?: string
  description?: string
  status?: string
}

function clampSidebarWidth(width: number): number {
  return Math.min(Math.max(width, SIDEBAR_MIN_WIDTH), SIDEBAR_MAX_WIDTH)
}

function getInitialSidebarWidth(): number {
  const stored = Number(localStorage.getItem('sidebar-width'))
  return Number.isFinite(stored) && stored > 0 ? clampSidebarWidth(stored) : SIDEBAR_DEFAULT_WIDTH
}

function stringValue(value: unknown) {
  return typeof value === 'string' && value.trim() ? value : undefined
}

function parseJSONPayload(raw?: string) {
  if (!raw) return null
  const trimmed = raw.trim()
  if (!trimmed) return null
  try {
    const parsed = JSON.parse(trimmed)
    if (typeof parsed === 'string') {
      try {
        return JSON.parse(parsed) as unknown
      } catch {
        return parsed
      }
    }
    return parsed as unknown
  } catch {
    return null
  }
}

function agentIdFromToolBlock(block: ToolCallBlock) {
  const metadataID = stringValue(block.metadata?.agent_id) || stringValue(block.metadata?.agentId)
  if (metadataID) return metadataID
  const parsed = parseJSONPayload(block.result)
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    const payload = parsed as Record<string, unknown>
    return stringValue(payload.agentId) || stringValue(payload.agent_id) || stringValue(payload.id)
  }
  return undefined
}

function statusFromToolBlock(block: ToolCallBlock) {
  if (block.status === 'pending') return 'running'
  const parsed = parseJSONPayload(block.result)
  const payload = parsed && typeof parsed === 'object' && !Array.isArray(parsed)
    ? parsed as Record<string, unknown>
    : null

  const explicitStatus = payload ? stringValue(payload.status) : undefined
  if (explicitStatus) return explicitStatus

  if (block.name === 'AgentResult') return undefined
  if (block.name !== 'Agent' || !payload) return undefined

  const output = stringValue(payload.output) || ''
  if (output.includes('launched in background')) return 'running'
  if (payload.success === false || stringValue(payload.error)) return 'failed'
  if (payload.success === true && (output || typeof payload.duration_ms === 'number')) return 'completed'
  return undefined
}

function mergeSubAgentStatus(previous: string | undefined, next: string | undefined) {
  if (!next) return previous
  if ((previous === 'completed' || previous === 'failed' || previous === 'aborted') && next === 'running') {
    return previous
  }
  return next
}

function collectSubAgentStatuses(messages: Message[]) {
  const statuses: Record<string, string> = {}
  const visitTool = (block: ToolCallBlock) => {
    if (block.name !== 'Agent' && block.name !== 'AgentResult') return
    const agentId = agentIdFromToolBlock(block)
    if (!agentId) return
    const status = statusFromToolBlock(block)
    if (status) {
      statuses[agentId] = mergeSubAgentStatus(statuses[agentId], status) || status
    } else if (!statuses[agentId] && block.name === 'Agent') {
      statuses[agentId] = 'running'
    }
  }
  const visit = (blocks?: StreamBlock[]) => {
    for (const block of blocks || []) {
      if (block.type !== 'tool_call') continue
      visitTool(block)
    }
  }

  for (const message of messages) {
    visit(message.streamBlocks)
    for (const block of message.toolCallBlocks || []) {
      visitTool(block)
    }
  }
  return statuses
}

function subAgentTabId(parentChatId: string, agentId: string) {
  return `subagent:${parentChatId}:${agentId}`
}

function fileTabId(filePath: string) {
  return `file:${filePath}`
}

function rightTabTitleForSubAgent(agentId: string, info?: SubAgentOpenInfo) {
  return info?.description || info?.agentType || `Agent ${agentId.slice(0, 8)}`
}

function App() {
  const { t } = useTranslation('common')
  const { t: chatT } = useTranslation('chat')
  const { skills, refreshSkills } = useSkills()
  const toast = useToast()
  const [connected, setConnected] = useState(true)
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const [showSkillPanel, setShowSkillPanel] = useState(false)
  const [showAutomationPanel, setShowAutomationPanel] = useState(false)
  const [showSettingsPanel, setShowSettingsPanel] = useState(false)
  const [settingsDefaultMenu, setSettingsDefaultMenu] = useState<string>('general')
  const [showChannelsPopover, setShowChannelsPopover] = useState(false)
  const [channelsInitialView, setChannelsInitialView] = useState<'list' | 'feishu' | 'wechat'>('list')
  const [imChatId, setImChatId] = useState<string>('')
  const [imReadiness, setImReadiness] = useState<IMReadiness>({ state: 'none', connectedCount: 0, pairedCount: 0, connectedChannel: '' })
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const [sidebarWidth, setSidebarWidth] = useState(getInitialSidebarWidth)
  const [sidebarResizing, setSidebarResizing] = useState(false)
  const sidebarResizeStartRef = useRef<{ x: number; width: number } | null>(null)
  const [rightTabs, setRightTabs] = useState<RightWorkspaceTab[]>([])
  const [activeRightTabId, setActiveRightTabId] = useState<string | null>(null)
  const [rightWorkspaceOpen, setRightWorkspaceOpen] = useState(false)
  const [subAgentStatuses, setSubAgentStatuses] = useState<Record<string, string>>({})
  const [fileManagerOpen, setFileManagerOpen] = useState(false)
  const [fileManagerRoot, setFileManagerRoot] = useState<FileManagerRoot | null>(null)
  const [terminalOpen, setTerminalOpen] = useState(false)
  const [selectedFilePath, setSelectedFilePath] = useState<string | null>(null)
  const [pendingFileAttachment, setPendingFileAttachment] = useState<PendingFileAttachment | null>(null)
  const [pendingRewindInput, setPendingRewindInput] = useState<string | undefined>(undefined)
  const [rewindStatuses, setRewindStatuses] = useState<Record<string, RewindMode>>({})
  const [rewindDiffVersion, setRewindDiffVersion] = useState(0)
  const [projects, setProjects] = useState<ProjectInfo[]>([])
  const [windowFullscreen, setWindowFullscreen] = useState(false)
  const [runtimePlatform, setRuntimePlatform] = useState<RuntimePlatform>(() => getBrowserPlatform())
  const [updateInfo, setUpdateInfo] = useState<appModels.UpdateInfo | null>(null)
  const previousActiveChatIdRef = useRef<string | null>(null)

  const loadProjects = useCallback(async () => {
    try {
      const result = await listProjects()
      const projects = result.projects || []
      projects.sort((a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime())
      setProjects(projects)
    } catch (err) {
      console.error('Failed to load projects:', err)
    }
  }, [])

  // The single IM conversation's chat id (if one has been created). Used to give
  // 手机操控 a first-class sidebar entry and to hide that chat from the normal list.
  useEffect(() => {
    getIMChatID()
      .then(setImChatId)
      .catch(() => {
        /* none yet */
      })
  }, [])

  useEffect(() => {
    let disposed = false
    const timer = window.setTimeout(() => {
      CheckForUpdates()
        .then((info) => {
          if (!disposed && info.available) setUpdateInfo(info)
        })
        .catch(() => {
          // Update checks are best-effort and must never interrupt app startup.
        })
    }, 2500)
    return () => {
      disposed = true
      window.clearTimeout(timer)
    }
  }, [])

  useEffect(() => {
    const dispose = EventsOn('im:chat_started', (raw: unknown) => {
      if (!raw || typeof raw !== 'object') return
      const event = raw as Record<string, unknown>
      const chatId = typeof event.chatId === 'string'
        ? event.chatId
        : typeof event.chat_id === 'string'
          ? event.chat_id
          : ''
      if (chatId) setImChatId(chatId)
    })
    return () => {
      dispose()
    }
  }, [])

  useEffect(() => {
    let disposed = false
    getIMReadiness()
      .then((next) => {
        if (!disposed) setImReadiness(next)
      })
      .catch(() => {
        /* keep default */
      })
    const dispose = EventsOn('im:readiness', (payload: IMReadiness) => {
      if (!payload) return
      setImReadiness({
        state: payload.state || 'none',
        connectedCount: payload.connectedCount || 0,
        pairedCount: payload.pairedCount || 0,
        connectedChannel: payload.connectedChannel || '',
        channelStates: payload.channelStates || {},
      })
    })
    return () => {
      disposed = true
      dispose()
    }
  }, [])

  const {
    chats,
    activeChatId,
    compactMarker,
    messages,
    isLoading,
    queuedMessages,
    imQueuedMessages,
    isChatLoading,
    newChat,
    newProjectSession,
    switchPendingProject,
    clearPendingProject,
    pendingProjectId,
    pendingProjectPath,
    selectChat,
    attachAutomationChatStream,
    removeChat,
    updateChatTitle,
    updateChatPinned,
    updateChatArchived,
    removeProject,
    updateProjectName,
    sendMessage,
    removeQueuedMessage,
    reorderQueuedMessage,
    guideQueuedMessage,
    stopMessage,
    editAndResendMessage,
    clearChatContext,
    loadChats,
    resolveToolApproval,
    approvePlan,
    rejectPlan,
    resolveAskUser,
    planModeState,
    todos,
    overviewPanelOpen,
    setOverviewPanelOpen,
    planStart,
    planSubmit,
    setChatMessages,
  } = useChat()

  const activeChat = activeChatId ? chats.find(c => c.id === activeChatId) : undefined
  const activeChatTitle = imChatId && activeChatId === imChatId
    ? chatT('mobileControl')
    : activeChat?.title
  const isProjectSession = activeChat?.sessionType === 'project' || !!pendingProjectId
  const activeProjectPath = pendingProjectPath || activeChat?.projectPath || undefined
  const pendingProject = pendingProjectId ? projects.find(p => p.id === pendingProjectId) : undefined
  const activeProject = activeChat?.projectId ? projects.find(p => p.id === activeChat.projectId) : undefined
  const pendingProjectName = pendingProjectId
    ? (displayPathLabel(pendingProject?.name, pendingProject?.path || pendingProjectPath) || '')
    : null
  const activeProjectName = pendingProjectName
    || (activeChat?.sessionType === 'project'
      ? (displayPathLabel(activeProject?.name, activeProject?.path || activeChat.projectPath) || '')
      : null)

  // The QuestionRail on the chat surface's left edge mirrors the current
  // conversation's user messages: one bar per question, in order. We map
  // here (rather than inside QuestionRail) so the rail stays a generic
  // list-of-strings component.
  //
  // Edge case: a user message that contains *only* an image attachment
  // has empty content/originalInput, so the rail bar would otherwise
  // show a blank bubble. Substitute a localized "image asset" label
  // so the user can still see *that* a question exists, even if the
  // question itself was an image upload rather than text.
  const IMAGE_ASSET_LABEL = '图片素材'
  const railQuestions = useMemo<QuestionRailItem[]>(() => {
    if (!activeChatId) return []
    const userMessages = messages.filter((m) => m.type === 'user')
    return userMessages.map((m) => {
      const text = (m.originalInput || m.content || '').trim()
      const attachments = m.attachments || []
      const hasImage = attachments.some((a) => a.kind === 'image')
      const isImageOnly = !text && hasImage
      return {
        // The id matches the message id so the rail's onSelect handler can
        // anchor on the same DOM id that MessageList writes (#msg-<id>).
        id: m.id,
        prompt: isImageOnly ? IMAGE_ASSET_LABEL : (m.originalInput || m.content || ''),
        // Mark image-only entries so the tooltip layer can prepend an
        // image icon and make the stand-in label unambiguous.
        kind: isImageOnly ? ('image' as const) : undefined,
      }
    })
  }, [activeChatId, messages])

  const handleRailSelect = useCallback((id: string) => {
    // Each row's id is the source message id; MessageList wraps every
    // message in a div with id="msg-<id>", so we can locate and scroll to
    // the matching question directly without extra plumbing.
    const target = typeof document !== 'undefined' ? document.getElementById(`msg-${id}`) : null
    if (target) {
      target.scrollIntoView({ behavior: 'smooth', block: 'center' })
    } else {
      toast.info('问题不在当前对话中')
    }
  }, [toast])
  const rightPanelOpen = rightWorkspaceOpen
  const isMacLikeTitlebar = runtimePlatform === 'darwin'
  const sidebarToggleLeft = isMacLikeTitlebar
    ? (windowFullscreen ? 18 : 95)
    : (sidebarCollapsed ? 12 : Math.max(12, sidebarWidth - 42))

  const pendingFileAttachmentIdRef = useRef(0)

  const clearRightWorkspace = useCallback(() => {
    setRightWorkspaceOpen(false)
    setActiveRightTabId(null)
    setRightTabs([])
  }, [])

  useEffect(() => {
    if (!activeChatId) return
    const previous = previousActiveChatIdRef.current
    previousActiveChatIdRef.current = activeChatId
    if (previous && previous !== activeChatId) {
      clearRightWorkspace()
    }
  }, [activeChatId, clearRightWorkspace])

  useEffect(() => {
    const discovered = collectSubAgentStatuses(messages)
    if (Object.keys(discovered).length === 0) return
    setSubAgentStatuses((prev) => {
      let changed = false
      const next = { ...prev }
      for (const [agentId, status] of Object.entries(discovered)) {
        const merged = mergeSubAgentStatus(next[agentId], status)
        if (merged && merged !== next[agentId]) {
          next[agentId] = merged
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [messages])

  useEffect(() => {
    if (rightTabs.length === 0) {
      if (activeRightTabId !== null) setActiveRightTabId(null)
      return
    }
    if (!activeRightTabId || !rightTabs.some((tab) => tab.id === activeRightTabId)) {
      setActiveRightTabId(rightTabs[rightTabs.length - 1]?.id || null)
    }
  }, [activeRightTabId, rightTabs])

  const handleSubAgentTranscriptChange = useCallback((transcript: SubAgentTranscript) => {
    if (!transcript.agentId) return
    setSubAgentStatuses((prev) => {
      const merged = mergeSubAgentStatus(prev[transcript.agentId], transcript.status)
      if (!merged || merged === prev[transcript.agentId]) return prev
      return { ...prev, [transcript.agentId]: merged }
    })
    setRightTabs((tabs) => {
      let changed = false
      const nextTabs = tabs.map((tab) => {
        if (tab.kind !== 'subagent' || tab.agentId !== transcript.agentId || tab.parentChatId !== transcript.parentChatId) {
          return tab
        }
        const nextAgentType = transcript.agentType || tab.agentType
        const nextDescription = transcript.description || tab.description
        const nextTitle = transcript.description || tab.title
        const nextStatus = transcript.status || tab.status
        if (
          nextAgentType === tab.agentType &&
          nextDescription === tab.description &&
          nextTitle === tab.title &&
          nextStatus === tab.status
        ) {
          return tab
        }
        changed = true
        return {
          ...tab,
          agentType: nextAgentType,
          description: nextDescription,
          title: nextTitle,
          status: nextStatus,
        }
      })
      return changed ? nextTabs : tabs
    })
  }, [])

  useEffect(() => {
    if (!activeChatId) return

    let disposed = false
    const refreshTranscript = (agentId: string) => {
      getSubAgentTranscript(activeChatId, agentId)
        .then((transcript) => {
          if (!disposed) handleSubAgentTranscriptChange(transcript)
        })
        .catch(() => {
          if (!disposed) {
            setSubAgentStatuses((prev) => prev[agentId] ? prev : { ...prev, [agentId]: 'running' })
          }
        })
    }

    const dispose = EventsOn(`stream:${activeChatId}`, (raw: Record<string, unknown>) => {
      const eventType = typeof raw?.type === 'string' ? raw.type : ''
      if (eventType !== 'subagent_transcript_update') return
      const agentId = typeof raw?.agentId === 'string'
        ? raw.agentId
        : typeof raw?.agent_id === 'string'
          ? raw.agent_id
          : ''
      if (agentId) refreshTranscript(agentId)
    })

    return () => {
      disposed = true
      dispose()
    }
  }, [activeChatId, handleSubAgentTranscriptChange])

  const handleSidebarResizeStart = useCallback((event: React.MouseEvent<HTMLDivElement>) => {
    event.preventDefault()
    sidebarResizeStartRef.current = { x: event.clientX, width: sidebarWidth }
    setSidebarResizing(true)
  }, [sidebarWidth])

  useEffect(() => {
    if (!sidebarResizing) return

    const handleMouseMove = (event: MouseEvent) => {
      const start = sidebarResizeStartRef.current
      if (!start) return
      setSidebarWidth(clampSidebarWidth(start.width + event.clientX - start.x))
    }

    const handleMouseUp = () => {
      sidebarResizeStartRef.current = null
      setSidebarResizing(false)
    }

    const previousCursor = document.body.style.cursor
    const previousUserSelect = document.body.style.userSelect
    document.body.style.cursor = 'col-resize'
    document.body.style.userSelect = 'none'
    window.addEventListener('mousemove', handleMouseMove)
    window.addEventListener('mouseup', handleMouseUp)

    return () => {
      document.body.style.cursor = previousCursor
      document.body.style.userSelect = previousUserSelect
      window.removeEventListener('mousemove', handleMouseMove)
      window.removeEventListener('mouseup', handleMouseUp)
    }
  }, [sidebarResizing])

  useEffect(() => {
    localStorage.setItem('sidebar-width', String(sidebarWidth))
  }, [sidebarWidth])

  useEffect(() => {
    loadChats()
    loadProjects()

    getRuntimePlatform().then(setRuntimePlatform)

    Promise.resolve()
      .then(() => Health())
      .then((health) => setConnected(health.status === 'ok'))
      .catch(() => setConnected(false))
  }, [loadChats, loadProjects])

  useEffect(() => {
    const disposeAuth = EventsOn('mcp:auth_required', (event: { server?: string; host?: string }) => {
      const server = event?.server || t('mcp.serverFallback')
      const host = event?.host ? ` (${event.host})` : ''
      toast.warning(t('mcp.authRequired', { server, host }))
    })
    return () => {
      disposeAuth()
    }
  }, [t, toast])

  useEffect(() => {
    let disposed = false
    let timer: number | undefined

    const syncFullscreen = () => {
      WindowIsFullscreen()
        .then((fullscreen) => {
          if (!disposed) setWindowFullscreen(Boolean(fullscreen))
        })
        .catch(() => {
          if (!disposed) setWindowFullscreen(false)
        })
    }
    const scheduleSync = () => {
      syncFullscreen()
      window.clearTimeout(timer)
      timer = window.setTimeout(syncFullscreen, 450)
    }

    syncFullscreen()
    window.addEventListener('resize', scheduleSync)
    window.addEventListener('focus', scheduleSync)
    document.addEventListener('visibilitychange', scheduleSync)
    return () => {
      disposed = true
      window.clearTimeout(timer)
      window.removeEventListener('resize', scheduleSync)
      window.removeEventListener('focus', scheduleSync)
      document.removeEventListener('visibilitychange', scheduleSync)
    }
  }, [])

  const handleDeleteChat = useCallback(async (chatId: string) => {
    await removeChat(chatId)
  }, [removeChat])

  const handleRenameChat = useCallback(async (chatId: string, title: string) => {
    await updateChatTitle(chatId, title)
  }, [updateChatTitle])

  const handleToggleChatPinned = useCallback(async (chatId: string, pinned: boolean) => {
    await updateChatPinned(chatId, pinned)
  }, [updateChatPinned])

  const handleArchiveChat = useCallback(async (chatId: string) => {
    await updateChatArchived(chatId, true)
  }, [updateChatArchived])

  const handleUnarchiveChat = useCallback(async (chatId: string) => {
    await updateChatArchived(chatId, false)
  }, [updateChatArchived])

  const handleDeleteProject = useCallback(async (projectId: string) => {
    await removeProject(projectId)
    loadProjects()
  }, [removeProject, loadProjects])

  const handleRenameProject = useCallback(async (projectId: string, name: string) => {
    await updateProjectName(projectId, name)
    loadProjects()
  }, [updateProjectName, loadProjects])

  const handleCopy = useCallback((text: string, id: string) => {
    navigator.clipboard.writeText(text)
    setCopiedId(id)
    setTimeout(() => setCopiedId(null), 2000)
  }, [])

  const handleRewind = useCallback(async (messageId: string, mode: RewindMode) => {
    if (!activeChatId) return false
    // Find the user message text before rewinding
    const msg = messages.find(m => m.id === messageId)
    const msgText = msg?.originalInput || msg?.content || ''
    try {
      const result = await rewind(activeChatId, messageId, mode)
      if (result.error) {
        console.error('Rewind failed:', result.error)
        toast.error(chatT('rewindFailed', { error: result.error }))
        return false
      }
      // Put the rewound message back in the input box FIRST,
      // before setChatMessages causes a re-render that could consume it
      if ((mode === 'conversation' || mode === 'both') && msgText) {
        setPendingRewindInput(msgText)
      }
      if (mode === 'code') {
        setRewindStatuses((prev) => ({ ...prev, [messageId]: mode }))
      }
      if (mode === 'code' || mode === 'both') {
        invalidateRewindDiffStatsCache(activeChatId)
        setRewindDiffVersion((version) => version + 1)
      }
      // Reload chat to reflect restored file state and truncated messages
      const chat = await getChat(activeChatId)
      if (chat?.chat?.messages) {
        setChatMessages(activeChatId, chat.chat.messages)
      }
      toast.success(chatT('rewindComplete'))
      return true
    } catch (err) {
      console.error('Rewind failed:', err)
      toast.error(chatT('rewindFailed', { error: err instanceof Error ? err.message : String(err) }))
      return false
    }
  }, [activeChatId, chatT, messages, setChatMessages, toast])

  const handleDefaultInputConsumed = useCallback(() => {
    setPendingRewindInput(undefined)
  }, [])

  const handleClickSkills = useCallback(() => {
    setFileManagerOpen(false)
    clearRightWorkspace()
    setShowAutomationPanel(false)
    setShowSkillPanel(true)
  }, [clearRightWorkspace])

  const handleClickAutomations = useCallback(() => {
    setFileManagerOpen(false)
    clearRightWorkspace()
    setShowSkillPanel(false)
    setShowAutomationPanel(true)
  }, [clearRightWorkspace])

  const handleClickSettings = useCallback(() => {
    setShowSettingsPanel(true)
  }, [])

  const handleCloseSettings = useCallback(() => {
    setShowSettingsPanel(false)
    setSettingsDefaultMenu('general')
  }, [])

  const handleNavigateToSettingsModels = useCallback(() => {
    setSettingsDefaultMenu('models')
    setShowSettingsPanel(true)
  }, [])

  const handleOpenPhonePairing = useCallback(() => {
    const channel = imReadiness.connectedChannel
    setChannelsInitialView(channel === 'wechat' ? 'wechat' : channel === 'feishu' ? 'feishu' : 'list')
    setShowChannelsPopover(true)
  }, [imReadiness.connectedChannel])

  const handleOpenFile = useCallback((filePath: string) => {
    setSelectedFilePath(filePath)
    const tabId = fileTabId(filePath)
    setRightTabs((tabs) => {
      const existing = tabs.find((tab) => tab.id === tabId)
      if (existing) {
        return tabs.map((tab) => tab.id === tabId
          ? { ...tab, filePath, title: pathBasename(filePath) || filePath }
          : tab)
      }
      return [
        ...tabs,
        {
          id: tabId,
          kind: 'file',
          filePath,
          title: pathBasename(filePath) || filePath,
        },
      ]
    })
    setActiveRightTabId(tabId)
    setRightWorkspaceOpen(true)
  }, [])

  const handleOpenSubAgent = useCallback((agentId: string, info?: SubAgentOpenInfo) => {
    if (!activeChatId || !agentId) return
    const tabId = subAgentTabId(activeChatId, agentId)
    if (rightWorkspaceOpen && activeRightTabId === tabId) {
      setRightWorkspaceOpen(false)
      return
    }

    const inferredStatus = info?.status || subAgentStatuses[agentId] || 'running'
    setSubAgentStatuses((prev) => {
      const merged = mergeSubAgentStatus(prev[agentId], inferredStatus)
      if (!merged || merged === prev[agentId]) return prev
      return { ...prev, [agentId]: merged }
    })
    setRightTabs((tabs) => {
      const existing = tabs.find((tab) => tab.id === tabId)
      if (existing) {
        return tabs.map((tab) => tab.id === tabId && tab.kind === 'subagent'
          ? {
            ...tab,
            agentType: info?.agentType || tab.agentType,
            description: info?.description || tab.description,
            title: rightTabTitleForSubAgent(agentId, info) || tab.title,
            status: inferredStatus || tab.status,
          }
          : tab)
      }
      return [
        ...tabs,
        {
          id: tabId,
          kind: 'subagent',
          parentChatId: activeChatId,
          agentId,
          title: rightTabTitleForSubAgent(agentId, info),
          agentType: info?.agentType,
          description: info?.description,
          status: inferredStatus,
        },
      ]
    })
    setActiveRightTabId(tabId)
    setRightWorkspaceOpen(true)

    getSubAgentTranscript(activeChatId, agentId)
      .then(handleSubAgentTranscriptChange)
      .catch(() => undefined)
  }, [activeChatId, activeRightTabId, handleSubAgentTranscriptChange, rightWorkspaceOpen, subAgentStatuses])

  const handleToggleRightPanel = useCallback(() => {
    setRightWorkspaceOpen((open) => !open)
  }, [])

  const handleSelectRightTab = useCallback((tabId: string) => {
    setActiveRightTabId(tabId)
    setRightWorkspaceOpen(true)
  }, [])

  const handleCloseRightTab = useCallback((tabId: string) => {
    setRightTabs((tabs) => {
      const index = tabs.findIndex((tab) => tab.id === tabId)
      if (index < 0) return tabs
      const next = tabs.filter((tab) => tab.id !== tabId)
      if (activeRightTabId === tabId) {
        const replacement = next[Math.min(index, next.length - 1)]
        setActiveRightTabId(replacement?.id || null)
      }
      // When the last remaining tab is closed, collapse the right workspace panel
      // so the user is not left with an empty panel taking up screen space.
      if (tabs.length === 1 && next.length === 0) {
        setRightWorkspaceOpen(false)
      }
      return next
    })
  }, [activeRightTabId])

  const handleAddFileToChat = useCallback((filePath: string) => {
    pendingFileAttachmentIdRef.current += 1
    setPendingFileAttachment({ id: pendingFileAttachmentIdRef.current, path: filePath })
  }, [])

  const handlePendingFileAttachmentConsumed = useCallback(() => {
    setPendingFileAttachment(null)
  }, [])

  const handleOpenFileManager = useCallback(async (root: FileManagerRoot) => {
    setShowSkillPanel(false)
    setShowAutomationPanel(false)
    if (root.type === 'session' && activeChatId !== root.id) {
      await selectChat(root.id)
    }
    setFileManagerRoot(root)
    setFileManagerOpen(true)
  }, [activeChatId, selectChat])

  const handleSelectChat = useCallback(async (chatId: string) => {
    setShowSkillPanel(false)
    setShowAutomationPanel(false)
    setFileManagerOpen(false)
    setPendingFileAttachment(null)
    clearRightWorkspace()
    await selectChat(chatId)
  }, [clearRightWorkspace, selectChat])

  const handleAutomationChatStarted = useCallback(async (event: AutomationChatStartedEvent) => {
    await attachAutomationChatStream(event)
    if (event.chatId) {
      await handleSelectChat(event.chatId)
    }
  }, [attachAutomationChatStream, handleSelectChat])

  // 手机操控: no connected IM opens the channel popover; a connected-but-unpaired
  // IM still opens the chat so the empty state can guide pairing.
  const handleClickPhoneControl = useCallback(async () => {
    let readiness: IMReadiness = imReadiness
    try {
      readiness = await getIMReadiness()
      setImReadiness(readiness)
    } catch {
      /* keep current state */
    }
    if (readiness.state === 'none') {
      setChannelsInitialView('list')
      setShowChannelsPopover(true)
      return
    }
    try {
      const id = await ensureIMChat()
      if (id) {
        setImChatId(id)
        await handleSelectChat(id)
      }
    } catch (err) {
      console.error('Failed to open phone control chat:', err)
    }
  }, [handleSelectChat, imReadiness])

  const handleNewChat = useCallback(async () => {
    setShowSkillPanel(false)
    setShowAutomationPanel(false)
    setFileManagerOpen(false)
    setPendingFileAttachment(null)
    clearRightWorkspace()
    await newChat()
  }, [clearRightWorkspace, newChat])

  const handleNewProject = useCallback(async (): Promise<ProjectInfo | null> => {
    setShowSkillPanel(false)
    setShowAutomationPanel(false)
    const { selectDirectory, createProject } = await import('@/services/api')
    const dir = await selectDirectory()
    if (dir) {
      const dirName = pathBasename(dir) || dir
      const result = await createProject(dirName, dir)
      if (result.project) {
        await loadProjects()
        return result.project
      }
    }
    return null
  }, [loadProjects])

  const handleNewProjectSession = useCallback(async (projectId: string, projectPath: string) => {
    setShowSkillPanel(false)
    setShowAutomationPanel(false)
    setFileManagerOpen(false)
    setPendingFileAttachment(null)
    clearRightWorkspace()
    await newProjectSession(projectId, projectPath)
  }, [clearRightWorkspace, newProjectSession])

  return (
    <div className='relative flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-background text-foreground font-sans'>
          <div className='relative flex min-h-0 min-w-0 flex-1 bg-sidebar'>
          <button
            onClick={() => setSidebarCollapsed(!sidebarCollapsed)}
            className={cn(
              'absolute top-[8px] z-40 inline-flex h-7 w-7 items-center justify-center rounded-md transition-[left,background-color] duration-200 hover:bg-muted'
            )}
            style={{ '--wails-draggable': 'no-drag', left: sidebarToggleLeft } as React.CSSProperties}
          >
            {sidebarCollapsed
              ? <PanelLeftOpen className='w-4 h-4 text-muted-foreground' />
              : <PanelLeftClose className='w-4 h-4 text-muted-foreground' />
            }
          </button>
          <div
            className={cn(
              'shrink-0 overflow-hidden',
              !sidebarResizing && 'transition-[width] duration-300 ease-in-out'
            )}
            style={{ width: sidebarCollapsed ? 0 : sidebarWidth }}
          >
          <Sidebar
            chats={chats}
            projects={projects}
            activeChatId={showSkillPanel || showAutomationPanel ? null : activeChatId}
            isChatLoading={isChatLoading}
            onNewChat={handleNewChat}
            onNewProjectSession={handleNewProjectSession}
            onSelectChat={handleSelectChat}
            onDeleteChat={handleDeleteChat}
            onRenameChat={handleRenameChat}
            onToggleChatPinned={handleToggleChatPinned}
            onArchiveChat={handleArchiveChat}
            onDeleteProject={handleDeleteProject}
            onRenameProject={handleRenameProject}
            onOpenFileManager={handleOpenFileManager}
            fileManagerOpen={fileManagerOpen}
            fileManagerRoot={fileManagerRoot}
            selectedFilePath={selectedFilePath}
            onOpenFile={handleOpenFile}
            onAddFileToChat={handleAddFileToChat}
            onCloseFileManager={() => setFileManagerOpen(false)}
            onClickSkills={handleClickSkills}
            onClickAutomations={handleClickAutomations}
            onClickPhoneControl={handleClickPhoneControl}
            imChatId={imChatId}
            isSkillPanelOpen={showSkillPanel}
            isAutomationPanelOpen={showAutomationPanel}
            onClickSettings={handleClickSettings}
            updateInfo={updateInfo}
            onOpenUpdatePage={() => updateInfo && void OpenUpdatePage(updateInfo.releaseUrl)}
            platform={runtimePlatform}
          />
          </div>
          {!sidebarCollapsed && (
            <div
              onMouseDown={handleSidebarResizeStart}
              className="relative z-40 -mx-1 w-2 shrink-0 cursor-col-resize"
              style={{ '--wails-draggable': 'no-drag' } as React.CSSProperties}
              aria-hidden="true"
            />
          )}

          <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden">
            {!showSkillPanel && !showAutomationPanel && !rightPanelOpen && (
              <button
                type="button"
                onClick={handleToggleRightPanel}
                className='absolute right-3 top-[8px] z-40 inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
                style={{ '--wails-draggable': 'no-drag' } as React.CSSProperties}
                aria-label={rightPanelOpen ? 'Collapse right panel' : 'Expand right panel'}
              >
                {rightPanelOpen
                  ? <PanelRightClose className='h-4 w-4' />
                  : <PanelRightOpen className='h-4 w-4' />
                }
              </button>
            )}

          <main className='relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden
            rounded-l-[14px] border-l border-border bg-background
            transition-[border-radius,border-color] duration-300
            data-[collapsed=true]:rounded-l-none data-[collapsed=true]:border-l-0'
data-collapsed={sidebarCollapsed || undefined}>
            {!showSkillPanel && !showAutomationPanel && (
              <QuestionRail
                questions={railQuestions}
                onSelect={handleRailSelect}
              />
            )}
            {!showSkillPanel && !showAutomationPanel && (
              <div
                className={cn(
                  'absolute top-[8px] z-40 flex items-center gap-1 transition-[right] duration-300 ease-out',
                  rightPanelOpen ? 'right-3' : 'right-12'
                )}
                style={{ '--wails-draggable': 'no-drag' } as React.CSSProperties}
              >
                <OverviewToggleButton
                  open={overviewPanelOpen}
                  onToggle={setOverviewPanelOpen}
                />
                <button
                  type="button"
                  onClick={() => {
                    setChannelsInitialView('list')
                    setShowChannelsPopover((open) => !open)
                  }}
                  className={`inline-flex h-7 w-7 items-center justify-center rounded-md transition-colors hover:bg-muted hover:text-foreground ${showChannelsPopover ? 'bg-muted text-foreground' : 'text-muted-foreground'}`}
                  aria-label="Channels"
                >
                  <Smartphone className='h-4 w-4' />
                </button>
                <button
                  type="button"
                  onClick={() => void OpenRepositoryPage()}
                  className='inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
                  aria-label="GitHub"
                  title="GitHub"
                >
                  <Github className='h-4 w-4' />
                </button>
                {isProjectSession && (
                  <button
                    type="button"
                    onClick={() => setTerminalOpen((open) => !open)}
                    className={`inline-flex h-7 w-7 items-center justify-center rounded-md transition-colors hover:bg-muted hover:text-foreground ${terminalOpen ? 'bg-muted text-foreground' : 'text-muted-foreground'}`}
                    aria-label={terminalOpen ? 'Close terminal' : 'Open terminal'}
                  >
                    <Terminal className='h-4 w-4' />
                  </button>
                )}
              </div>
            )}
            <ChannelsPopover
              open={showChannelsPopover}
              initialView={channelsInitialView}
              onClose={() => setShowChannelsPopover(false)}
            />
            {showAutomationPanel ? (
                <div className="flex-1 flex min-h-0 flex-col overflow-hidden">
                  <AutomationPanel projects={projects} onOpenChat={handleSelectChat} onRunChatStarted={handleAutomationChatStarted} />
                </div>
              ) : showSkillPanel ? (
                <div className="flex-1 flex min-h-0 flex-col overflow-hidden">
                  <SkillPanel skills={skills} onRefresh={refreshSkills} />
                </div>
              ) : (
                <div className='relative flex-1 flex min-h-0 flex-col overflow-hidden'>
                  <div
                    className={cn('drag-region h-[44px] shrink-0 flex items-center justify-center', activeChatTitle && 'border-b border-border')}
                    onDoubleClick={() => void toggleTitlebarMaximise()}
                  >
                    <span
                      key={activeChatId}
                      className='text-sm font-medium text-foreground/70 truncate max-w-[60%] pointer-events-none inline-block animate-[reveal_0.3s_ease-out_forwards]'
                      style={{ clipPath: 'inset(0 100% 0 0)' }}
                    >
                      {activeChatTitle}
                    </span>
                  </div>
                  <MessageList
                    messages={messages}
                    compactMarker={compactMarker}
                    isLoading={isLoading}
                    copiedId={copiedId}
                    onCopy={handleCopy}
                    skills={skills}
                    onResolveApproval={resolveToolApproval}
                    onApprovePlan={approvePlan}
                    onRejectPlan={rejectPlan}
                    onResolveAskUser={resolveAskUser}
                    onSend={sendMessage}
                    onStop={stopMessage}
                    onEditAndResend={editAndResendMessage}
                    queuedMessages={!!imChatId && activeChatId === imChatId ? [...imQueuedMessages, ...queuedMessages] : queuedMessages}
                    onRemoveQueuedMessage={removeQueuedMessage}
                    onReorderQueuedMessage={reorderQueuedMessage}
                    onGuideQueuedMessage={guideQueuedMessage}
                    disabled={!connected}
                    chatId={activeChatId ?? ''}
                    dockedInputOnly={!!imChatId && activeChatId === imChatId}
                    imReadiness={!!imChatId && activeChatId === imChatId ? imReadiness : undefined}
                    onOpenPhonePairing={handleOpenPhonePairing}
                    onNavigateToSettings={handleNavigateToSettingsModels}
                    planModeActive={planModeState.isActive}
                    onPlanStart={planStart}
                    onPlanSubmit={planSubmit}
                    onClearChat={clearChatContext}
                    projectName={pendingProjectName}
                    projects={projects}
                    pendingProjectId={pendingProjectId}
                    onSwitchPendingProject={switchPendingProject}
                    onClearPendingProject={clearPendingProject}
                    onCreatePendingProject={handleNewProject}
                    onOpenFile={handleOpenFile}
                    onOpenSubAgent={handleOpenSubAgent}
                    subAgentStatuses={subAgentStatuses}
                    pendingFileAttachment={pendingFileAttachment}
                    onPendingFileAttachmentConsumed={handlePendingFileAttachmentConsumed}
                    onRewind={handleRewind}
                    rewindStatuses={rewindStatuses}
                    rewindDiffVersion={rewindDiffVersion}
                    defaultInput={pendingRewindInput}
                    onDefaultInputConsumed={handleDefaultInputConsumed}
                    todos={todos}
                  />
                  <AnimatePresence>
                    {overviewPanelOpen && (
                      <motion.div
                        key="overview-panel"
                        className='pointer-events-none absolute right-4 top-[52px] z-30 w-[340px]'
                        // Match the ChannelsPopover ("手机") animation so the two
                        // top-right popovers feel like the same UI family:
                        // short fade + tiny drop-in from above + slight scale.
                        initial={{ opacity: 0, y: -8, scale: 0.98 }}
                        animate={{ opacity: 1, y: 0, scale: 1 }}
                        exit={{ opacity: 0, y: -8, scale: 0.98 }}
                        transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
                      >
                        <div className='pointer-events-auto'>
                          <OverviewPanel />
                        </div>
                      </motion.div>
                    )}
                  </AnimatePresence>
                </div>
              )}
            <TerminalPanel
              visible={isProjectSession && terminalOpen && !showSkillPanel && !showAutomationPanel}
              cwd={activeProjectPath}
              projectName={activeProjectName}
              onCollapse={() => setTerminalOpen(false)}
            />
          </main>
          {!showSkillPanel && !showAutomationPanel && (
            <AnimatePresence initial={false}>
              {rightPanelOpen && (
                <RightWorkspacePanel
                  key="right-workspace"
                  tabs={rightTabs}
                  activeTabId={activeRightTabId}
                  open={rightPanelOpen}
                  onSelectTab={handleSelectRightTab}
                  onCloseTab={handleCloseRightTab}
                  onClose={() => setRightWorkspaceOpen(false)}
                  onSubAgentTranscriptChange={handleSubAgentTranscriptChange}
                />
              )}
            </AnimatePresence>
          )}
          </div>
          </div>
          <AnimatePresence>
            {showSettingsPanel && (
              <motion.div
                key="settings"
                className="absolute inset-0 z-50 flex bg-background"
                initial={{ opacity: 0, x: 24 }}
                animate={{ opacity: 1, x: 0 }}
                exit={{ opacity: 0, x: 24 }}
                transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
              >
                <SettingsPanel
                  onClose={handleCloseSettings}
                  defaultMenu={settingsDefaultMenu}
                  chats={chats}
                  projects={projects}
                  onUnarchiveChat={handleUnarchiveChat}
                  onDeleteChat={handleDeleteChat}
                  platform={runtimePlatform}
                />
              </motion.div>
            )}
          </AnimatePresence>
          <MCPElicitationModal />
    </div>
  )
}

export default App
