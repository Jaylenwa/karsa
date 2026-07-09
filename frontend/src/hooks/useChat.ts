import { useState, useCallback, useEffect, useRef } from 'react'
import type {
  Message,
  ChatInfo,
  CompactMarker,
  StreamEvent,
  ThinkingBlock,
  ToolCallBlock,
  StreamBlock,
  ApprovalStreamBlock,
  AutoReviewStreamBlock,
  ContextCompactionStreamBlock,
  PlanApprovalStreamBlock,
  AskUserStreamBlock,
  LLMRetryStreamBlock,
  TodoItem,
  AutomationChatStartedEvent,
  MessageAttachment,
} from '../services/types'
import { listChats, getChat, getSessionTodos, deleteChat, renameChat, setChatPinned, setChatArchived, sendMessageStream, subscribeChatStream, abortChat, clearChat as clearChatAPI, guideChat, resolveApproval, getPendingApprovals, resolvePlanApproval, resolveAskUser, deleteProject, renameProject, updateLastAssistantProcessingDuration, prefetchRewindDiffStats, getIMChatID, invalidateRewindDiffStatsCache } from '../services/api'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import type { Attachment, QueuedChatMessage } from '../components/chat/ChatInput'

function bytesToBase64(bytes: Uint8Array) {
  const chunkSize = 0x8000
  let binary = ''
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize))
  }
  return btoa(binary)
}

function mergeAssistantMessages(messages: Message[]): Message[] {
  const result: Message[] = []
  for (const msg of messages) {
    if (msg.type !== 'user' && msg.type !== 'assistant' && msg.type !== 'system' && msg.type !== 'tool') {
      continue
    }
    if (msg.type === 'assistant' && result.length > 0 && result[result.length - 1].type === 'assistant') {
      const prev = result[result.length - 1]
      prev.streamBlocks = [
        ...(prev.streamBlocks || []),
        ...(msg.streamBlocks || []),
      ]
      prev.content = (prev.content || '') + (msg.content || '')
      prev.thinkingBlocks = [
        ...(prev.thinkingBlocks || []),
        ...(msg.thinkingBlocks || []),
      ]
      prev.toolCallBlocks = [
        ...(prev.toolCallBlocks || []),
        ...(msg.toolCallBlocks || []),
      ]
      prev.processingDurationMs = msg.processingDurationMs || prev.processingDurationMs
    } else {
      result.push({ ...msg })
    }
  }
  return result
}

function attachmentMatchKey(att: MessageAttachment): string {
  return `${att.name}|${att.mimeType}|${att.sizeBytes}`
}

function attachmentsMatch(left: MessageAttachment, right: MessageAttachment): boolean {
  return left.id === right.id || attachmentMatchKey(left) === attachmentMatchKey(right)
}

function messagesHaveMatchingAttachments(persisted: Message, live: Message): boolean {
  const persistedAttachments = persisted.attachments || []
  const liveAttachments = live.attachments || []
  if (persistedAttachments.length === 0 && liveAttachments.length === 0) return true
  if (persistedAttachments.length === 0 || liveAttachments.length === 0) return false

  return liveAttachments.every((liveAtt) =>
    persistedAttachments.some((persistedAtt) => attachmentsMatch(persistedAtt, liveAtt))
  )
}

function userMessagesMatchForLivePreview(persisted: Message, live: Message): boolean {
  if (persisted.type !== 'user' || live.type !== 'user') return false
  if (persisted.id === live.id) return true

  const persistedContent = persisted.originalInput || persisted.content || ''
  const liveContent = live.originalInput || live.content || ''
  if (persistedContent !== liveContent) return false

  const hasAttachments = Boolean(persisted.attachments?.length || live.attachments?.length)
  return hasAttachments ? messagesHaveMatchingAttachments(persisted, live) : persistedContent.length > 0
}

function findLiveUserMessageIndex(messages: Message[], live: Message): number {
  const idIndex = messages.findIndex((message) => message.type === 'user' && message.id === live.id)
  if (idIndex >= 0) return idIndex

  // Content fallback is only safe inside the current unfinished turn. Without
  // this, repeated text like "我" gets folded into an older user bubble.
  let lastAssistantIndex = -1
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    if (messages[index].type === 'assistant') {
      lastAssistantIndex = index
      break
    }
  }
  return messages.findIndex((message, index) =>
    index > lastAssistantIndex && userMessagesMatchForLivePreview(message, live)
  )
}

function upsertLiveUserMessage(messages: Message[], live: Message, beforeAssistantId?: string): void {
  const index = findLiveUserMessageIndex(messages, live)
  if (index >= 0) {
    messages[index] = mergeUserLivePreview(messages[index], live)
    return
  }
  const assistantIndex = beforeAssistantId
    ? messages.findIndex((message) => message.id === beforeAssistantId && message.type === 'assistant')
    : -1
  if (assistantIndex >= 0) {
    messages.splice(assistantIndex, 0, live)
    return
  }
  messages.push(live)
}

function mergeLiveSeedMessages(messages: Message[], states: Record<string, ChatStreamState>, chatId: string): Message[] {
  const state = states[chatId]
  if (!state?.loading || !state.seedUserMessage) return messages

  const next = [...messages]
  upsertLiveUserMessage(next, state.seedUserMessage, state.assistantMessageId)
  return next
}

function mergeAttachmentPreviews(persisted?: MessageAttachment[], live?: MessageAttachment[]): MessageAttachment[] | undefined {
  if (!persisted?.length) return live?.length ? live : persisted
  if (!live?.length) return persisted

  const liveById = new Map(live.map((att) => [att.id, att]))
  const liveByShape = new Map(live.map((att) => [attachmentMatchKey(att), att]))
  const merged = persisted.map((att) => {
    if (att.dataUrl) return att
    const liveAtt = liveById.get(att.id) || liveByShape.get(attachmentMatchKey(att))
    return liveAtt?.dataUrl ? { ...att, dataUrl: liveAtt.dataUrl } : att
  })

  for (const liveAtt of live) {
    const exists = merged.some((att) => attachmentsMatch(att, liveAtt))
    if (!exists) merged.push(liveAtt)
  }
  return merged
}

function mergeUserLivePreview(persisted: Message, live: Message): Message {
  if (persisted.type !== 'user' || live.type !== 'user') return live
  return {
    ...persisted,
    content: persisted.content || live.content,
    originalInput: persisted.originalInput || live.originalInput,
    attachments: mergeAttachmentPreviews(persisted.attachments, live.attachments),
  }
}

function isProjectChat(chat: ChatInfo | undefined): boolean {
  return chat?.sessionType === 'project'
}

function rewindCandidateMessageIds(messages: Message[]): string[] {
  const messageIds: string[] = []
  for (let index = 0; index < messages.length; index++) {
    if (messages[index].type !== 'assistant') continue

    let previousUserMessageId: string | undefined
    for (let previousIndex = index - 1; previousIndex >= 0; previousIndex--) {
      if (messages[previousIndex].type === 'user') {
        previousUserMessageId = messages[previousIndex].id
        break
      }
    }
    if (!previousUserMessageId) continue

    let isTurnClosingAssistant = true
    for (let nextIndex = index + 1; nextIndex < messages.length; nextIndex++) {
      if (messages[nextIndex].type === 'user') break
      if (messages[nextIndex].type === 'assistant') {
        isTurnClosingAssistant = false
        break
      }
    }

    if (isTurnClosingAssistant) messageIds.push(previousUserMessageId)
  }
  return messageIds
}

function normalizeAutomationChatStarted(raw: unknown): AutomationChatStartedEvent | null {
  if (!raw || typeof raw !== 'object') return null
  const event = raw as Record<string, unknown>
  const chatId = typeof event.chatId === 'string'
    ? event.chatId.trim()
    : typeof event.chat_id === 'string'
      ? event.chat_id.trim()
      : ''
  if (!chatId) return null
  return {
    automationId: typeof event.automationId === 'string'
      ? event.automationId
      : typeof event.automation_id === 'string'
        ? event.automation_id
        : undefined,
    chatId,
    runId: typeof event.runId === 'string'
      ? event.runId
      : typeof event.run_id === 'string'
        ? event.run_id
        : undefined,
    title: typeof event.title === 'string' ? event.title : undefined,
    text: typeof event.text === 'string' ? event.text : undefined,
    userMessageId: typeof event.userMessageId === 'string'
      ? event.userMessageId
      : typeof event.user_message_id === 'string'
        ? event.user_message_id
        : undefined,
    projectId: typeof event.projectId === 'string'
      ? event.projectId
      : typeof event.project_id === 'string'
        ? event.project_id
        : undefined,
    projectPath: typeof event.projectPath === 'string'
      ? event.projectPath
      : typeof event.project_path === 'string'
        ? event.project_path
        : undefined,
    isNewChat: typeof event.isNewChat === 'boolean'
      ? event.isNewChat
      : typeof event.is_new_chat === 'boolean'
        ? event.is_new_chat
        : undefined,
    attachments: Array.isArray(event.attachments)
      ? (event.attachments as MessageAttachment[])
      : undefined,
  }
}

interface ChatStreamState {
  runId: string
  streamBlocks: StreamBlock[]
  thinkingBlocks: ThinkingBlock[]
  toolCallBlocks: ToolCallBlock[]
  activeThinkingBlockId: string | null
  activeTextBlockId: string | null
  activeTextKind: 'response' | 'thought' | null
  finalText: string
  assistantMessageId: string
  startedAt: number
  processingDurationMs?: number
  loading: boolean
  seedUserMessage?: Message
}

interface SendMessageOptions {
  userMessageId?: string
  optimisticAttachments?: MessageAttachment[]
  reuseAttachmentsFromMessageId?: string
  rewindBeforeMessageId?: string
}

function normalizeIMQueuedMessage(raw: unknown): QueuedChatMessage | null {
  if (!raw || typeof raw !== 'object') return null
  const event = raw as Record<string, unknown>
  const id = typeof event.id === 'string' ? event.id.trim() : ''
  if (!id) return null

  const text = typeof event.text === 'string' ? event.text : ''
  const attachments = Array.isArray(event.attachments)
    ? (event.attachments as MessageAttachment[])
    : []
  const files = attachments.map((att) => {
    const blob = new Blob([], { type: att.mimeType })
    const file = new File([blob], att.name || 'attachment', { type: att.mimeType })
    return {
      id: att.id,
      file,
      name: att.name,
      type: att.mimeType,
      size: att.sizeBytes,
      preview: att.dataUrl,
    } as Attachment
  })

  return {
    id,
    content: text,
    attachments: files,
    createdAt: new Date().toISOString(),
    source: 'im',
    senderName: typeof event.senderName === 'string' ? event.senderName : undefined,
    senderId: typeof event.senderId === 'string' ? event.senderId : undefined,
    channel: typeof event.channel === 'string' ? event.channel : undefined,
  }
}

export function useChat() {
  const [chats, setChats] = useState<ChatInfo[]>([])
  const [activeChatId, setActiveChatId] = useState<string | null>(null)
  const activeChatIdRef = useRef<string | null>(null)
  const [messagesMap, setMessagesMap] = useState<Record<string, Message[]>>({})
  const [compactMarkers, setCompactMarkers] = useState<Record<string, CompactMarker | undefined>>({})
  const [loadingChats, setLoadingChats] = useState<Set<string>>(new Set())
  const loadingChatsRef = useRef<Set<string>>(new Set())
  const [queuedMessagesByChat, setQueuedMessagesByChat] = useState<Record<string, QueuedChatMessage[]>>({})
  const [imQueuedMessages, setIMQueuedMessages] = useState<QueuedChatMessage[]>([])
  const imQueuedMessagesRef = useRef<QueuedChatMessage[]>([])
  const imChatIdRef = useRef<string>('')
  const [planModeStates, setPlanModeStates] = useState<Record<string, { isActive: boolean; planFilePath: string; planContent: string }>>({})
  const [todosByChatId, setTodosByChatId] = useState<Record<string, TodoItem[]>>({})
  const [overviewPanelOpen, setOverviewPanelOpenState] = useState(false)
  const streamStatesRef = useRef<Record<string, ChatStreamState>>({})
  const externalStreamDisposersRef = useRef<Record<string, () => void>>({})
  const queuedMessagesRef = useRef<Record<string, QueuedChatMessage[]>>({})
  const guidanceRemovalTimersRef = useRef<Record<string, number>>({})
  const sendMessageImmediatelyRef = useRef<((content: string, attachments?: Attachment[], model?: string, permissionProfile?: string, targetChatId?: string, isNewChat?: boolean, options?: SendMessageOptions) => Promise<void>) | null>(null)
  const [pendingProjectId, setPendingProjectId] = useState<string | null>(null)
  const [pendingProjectPath, setPendingProjectPath] = useState<string | null>(null)

  const messages = activeChatId ? (messagesMap[activeChatId] || []) : []
  const compactMarker = activeChatId ? compactMarkers[activeChatId] : undefined
  const isLoading = activeChatId ? loadingChats.has(activeChatId) : false
  const queuedMessages = activeChatId ? (queuedMessagesByChat[activeChatId] || []) : []
  const activeTodos = activeChatId ? (todosByChatId[activeChatId] || []) : []
  const planModeState = activeChatId
    ? (planModeStates[activeChatId] || { isActive: false, planFilePath: '', planContent: '' })
    : (planModeStates.__new__ || { isActive: false, planFilePath: '', planContent: '' })

  const setActiveChatIdSynced = useCallback((chatId: string | null) => {
    activeChatIdRef.current = chatId
    setActiveChatId(chatId)
  }, [])

  useEffect(() => { activeChatIdRef.current = activeChatId }, [activeChatId])

  useEffect(() => {
    return () => {
      Object.values(guidanceRemovalTimersRef.current).forEach((timer) => window.clearTimeout(timer))
      Object.values(externalStreamDisposersRef.current).forEach((dispose) => dispose())
      externalStreamDisposersRef.current = {}
    }
  }, [])

  const setOverviewPanelOpen = useCallback((open: boolean) => {
    setOverviewPanelOpenState(open)
  }, [])

  const hydrateTodos = useCallback(async (chatId: string) => {
    if (!chatId || chatId === '__new__') return
    try {
      const todos = await getSessionTodos(chatId)
      setTodosByChatId((prev) => ({ ...prev, [chatId]: todos }))
    } catch (err) {
      console.error('Failed to load session todos:', err)
      setTodosByChatId((prev) => ({ ...prev, [chatId]: [] }))
    }
  }, [])

  const sortChats = useCallback((chats: ChatInfo[]): ChatInfo[] => {
    return [...chats].sort((a, b) => b.createdAt.localeCompare(a.createdAt))
  }, [])

  const loadChats = useCallback(async () => {
    try {
      const { chats: chatList } = await listChats()
      setChats(sortChats(chatList))
    } catch (err) {
      console.error('Failed to load chats:', err)
    }
  }, [sortChats])

  const setChatMessages = useCallback((chatId: string, updater: Message[] | ((prev: Message[]) => Message[])) => {
    setMessagesMap((prev) => ({
      ...prev,
      [chatId]: mergeLiveSeedMessages(
        typeof updater === 'function' ? updater(prev[chatId] || []) : mergeAssistantMessages(updater),
        streamStatesRef.current,
        chatId
      ),
    }))
  }, [])

  const setChatLoading = useCallback((chatId: string, loading: boolean) => {
    const next = new Set(loadingChatsRef.current)
    if (loading) {
      next.add(chatId)
    } else {
      next.delete(chatId)
    }
    loadingChatsRef.current = next
    setLoadingChats(next)
  }, [])

  const setQueuedMessagesForChat = useCallback((chatId: string, updater: QueuedChatMessage[] | ((prev: QueuedChatMessage[]) => QueuedChatMessage[])) => {
    const current = queuedMessagesRef.current[chatId] || []
    const nextQueue = typeof updater === 'function' ? updater(current) : updater
    const nextRef = { ...queuedMessagesRef.current }
    if (nextQueue.length === 0) {
      delete nextRef[chatId]
    } else {
      nextRef[chatId] = nextQueue
    }
    queuedMessagesRef.current = nextRef

    setQueuedMessagesByChat((prev) => {
      if (nextQueue.length === 0) {
        const next = { ...prev }
        delete next[chatId]
        return next
      }
      return {
        ...prev,
        [chatId]: nextQueue,
      }
    })
  }, [])

  const setIMQueuedMessagesSynced = useCallback((updater: QueuedChatMessage[] | ((prev: QueuedChatMessage[]) => QueuedChatMessage[])) => {
    const current = imQueuedMessagesRef.current
    const nextQueue = typeof updater === 'function' ? updater(current) : updater
    imQueuedMessagesRef.current = nextQueue
    setIMQueuedMessages(nextQueue)
  }, [])

  const enqueueMessage = useCallback((chatId: string, content: string, attachments: Attachment[], model?: string, permissionProfile?: string) => {
    const queued: QueuedChatMessage = {
      id: crypto.randomUUID(),
      content,
      attachments,
      model,
      permissionProfile,
      createdAt: new Date().toISOString(),
    }
    setQueuedMessagesForChat(chatId, (prev) => [...prev, queued])
  }, [setQueuedMessagesForChat])

  const removeQueuedMessage = useCallback((id: string) => {
    const chatId = activeChatIdRef.current
    if (!chatId) return
    setQueuedMessagesForChat(chatId, (prev) => prev.filter((message) => message.id !== id))
  }, [setQueuedMessagesForChat])

  const reorderQueuedMessage = useCallback((draggedId: string, targetId: string, placement: 'before' | 'after') => {
    const chatId = activeChatIdRef.current
    if (!chatId || draggedId === targetId) return

    setQueuedMessagesForChat(chatId, (prev) => {
      const fromIndex = prev.findIndex((message) => message.id === draggedId)
      if (fromIndex < 0) return prev

      const next = [...prev]
      const [dragged] = next.splice(fromIndex, 1)
      const targetIndex = next.findIndex((message) => message.id === targetId)
      if (targetIndex < 0) return prev

      next.splice(placement === 'after' ? targetIndex + 1 : targetIndex, 0, dragged)
      return next
    })
  }, [setQueuedMessagesForChat])

  const markGuidanceApplied = useCallback((chatId: string, guidanceMessageId: string, content?: string) => {
    if (!chatId || !guidanceMessageId) return
    const timerKey = `${chatId}:${guidanceMessageId}`
    const normalizedContent = content?.trim()
    setQueuedMessagesForChat(chatId, (prev) => {
      let matchedPendingContent = false
      return prev.map((message) => {
        const matchesId = message.guidanceMessageId === guidanceMessageId
        const matchesPendingContent =
          !matchedPendingContent &&
          message.guidanceStatus === 'pending' &&
          !message.guidanceMessageId &&
          Boolean(normalizedContent) &&
          message.content.trim() === normalizedContent
        if (!matchesId && !matchesPendingContent) {
          return message
        }
        if (matchesPendingContent) {
          matchedPendingContent = true
        }
        return { ...message, guidanceStatus: 'applied' as const, guidanceMessageId }
      })
    })
    if (guidanceRemovalTimersRef.current[timerKey] !== undefined) {
      window.clearTimeout(guidanceRemovalTimersRef.current[timerKey])
    }
    guidanceRemovalTimersRef.current[timerKey] = window.setTimeout(() => {
      setQueuedMessagesForChat(chatId, (prev) => prev.filter((message) => message.guidanceMessageId !== guidanceMessageId))
      delete guidanceRemovalTimersRef.current[timerKey]
    }, 900)
  }, [setQueuedMessagesForChat])

  const guideQueuedMessage = useCallback(async (id: string) => {
    const chatId = activeChatIdRef.current
    if (!chatId || !loadingChatsRef.current.has(chatId)) return
    const queuedMessages = queuedMessagesRef.current[chatId] || []
    const queuedIndex = queuedMessages.findIndex((message) => message.id === id)
    const queued = queuedIndex >= 0 ? queuedMessages[queuedIndex] : undefined
    if (!queued || queued.attachments.length > 0 || !queued.content.trim() || queued.guidanceStatus) return
    const runId = streamStatesRef.current[chatId]?.runId
    setQueuedMessagesForChat(chatId, (prev) => prev.map((message) => (
      message.id === id
        ? { ...message, guidanceStatus: 'pending' as const, guidanceMessageId: undefined }
        : message
    )))
    try {
      const result = await guideChat(chatId, runId, queued.content.trim())
      if (!result.success || !result.messageId) {
        throw new Error(result.error || 'Failed to guide current run')
      }
      markGuidanceApplied(chatId, result.messageId, queued.content.trim())
    } catch (err) {
      console.error('Failed to guide current run:', err)
      setQueuedMessagesForChat(chatId, (prev) => {
        const restored = { ...queued, guidanceStatus: undefined, guidanceMessageId: undefined }
        const existingIndex = prev.findIndex((message) => message.id === id)
        if (existingIndex >= 0) {
          const next = [...prev]
          next[existingIndex] = restored
          return next
        }
        const next = [...prev]
        next.splice(Math.min(queuedIndex, next.length), 0, restored)
        return next
      })
    }
  }, [markGuidanceApplied, setQueuedMessagesForChat])

  const releasePendingGuidanceForChat = useCallback((chatId: string) => {
    setQueuedMessagesForChat(chatId, (prev) => prev.map((message) => (
      message.guidanceStatus === 'pending'
        ? { ...message, guidanceStatus: undefined, guidanceMessageId: undefined }
        : message
    )))
  }, [setQueuedMessagesForChat])

  const dedupBlocks = useCallback((blocks: StreamBlock[]): StreamBlock[] => {
    const seen = new Set<string>()
    return blocks.filter((b) => {
      const key = `${b.type}:${b.id}`
      if (seen.has(key)) return false
      seen.add(key)
      return true
    })
  }, [])

  const selectChat = useCallback(async (chatId: string) => {
    // Clear any pending project context when switching to an existing chat
    setPendingProjectId(null)
    setPendingProjectPath(null)
    // Defer setting activeChatId until data is ready to avoid blank render
    try {
      const [chatData, pending] = await Promise.all([
        getChat(chatId),
        getPendingApprovals(chatId),
      ])
      const { chat } = chatData
      let merged = mergeAssistantMessages(chat.messages)
      setCompactMarkers((prev) => ({ ...prev, [chatId]: chat.compactMarker }))

      // Sync with in-flight stream state so updateAssistantMessage can find the message
      const existingState = streamStatesRef.current[chatId]
      if (existingState) {
        if (existingState.loading && existingState.seedUserMessage) {
          upsertLiveUserMessage(merged, existingState.seedUserMessage, existingState.assistantMessageId)
        }
        if (existingState.loading) {
          // Stream is still running — getChat may not include the in-progress assistant message.
          // Reconstruct it from the live streamState and append/replace in merged.
          const liveAssistant: Message = {
            id: existingState.assistantMessageId,
            type: 'assistant',
            content: existingState.finalText,
            timestamp: new Date().toISOString(),
            streamBlocks: dedupBlocks([...existingState.streamBlocks]),
            thinkingBlocks: [...existingState.thinkingBlocks],
            toolCallBlocks: [...existingState.toolCallBlocks],
            processingDurationMs: existingState.processingDurationMs,
          }
          const lastIdx = merged.length - 1
          if (lastIdx >= 0 && merged[lastIdx].type === 'assistant') {
            merged[lastIdx] = liveAssistant
          } else {
            merged.push(liveAssistant)
          }
        } else if (merged.length > 0) {
          // Stream finished — just sync the message ID so updateAssistantMessage can find it
          const lastIdx = merged.length - 1
          if (merged[lastIdx].type === 'assistant') {
            merged[lastIdx] = { ...merged[lastIdx], id: existingState.assistantMessageId }
          }
        }
      }

      if (pending.length > 0) {
        setChatLoading(chatId, true)
        const lastIdx = merged.length - 1
        if (lastIdx >= 0 && merged[lastIdx].type === 'assistant') {
          const msg = { ...merged[lastIdx] }
          const existingReasons = new Set(
            (msg.streamBlocks || [])
              .filter((b) => b.type === 'approval_request')
              .map((b) => (b as ApprovalStreamBlock).reason)
          )
          const newBlocks = pending
            .filter((p) => !existingReasons.has(p.reason))
            .map((p) => ({
              id: `approval-${p.toolUseId}`, // Prefix to avoid dedup collision with tool_call blocks
              type: 'approval_request' as const,
              toolName: p.toolName,
              args: p.toolArgs,
              reason: p.reason,
              status: 'pending' as const,
              permissionSource: p.permissionSource,
            }))
          msg.streamBlocks = dedupBlocks([...(msg.streamBlocks || []), ...newBlocks])
          merged[lastIdx] = msg
          if (existingState) {
            existingState.streamBlocks = dedupBlocks([...existingState.streamBlocks, ...newBlocks])
          }
        }
      } else if (!loadingChatsRef.current.has(chatId)) {
        setChatLoading(chatId, false)
      }

      // If this chat has an in-flight stream still running, restore loading state
      if (existingState && existingState.loading) {
        setChatLoading(chatId, true)
      }

      await Promise.all([
        prefetchRewindDiffStats(chatId, rewindCandidateMessageIds(merged)),
        hydrateTodos(chatId),
      ])

      // Set messages and activeChatId together so there's no blank render
      setChatMessages(chatId, merged)
      setActiveChatIdSynced(chatId)
    } catch (err) {
      console.error('Failed to load chat:', err)
      setChatMessages(chatId, [])
      setActiveChatIdSynced(chatId)
    }
  }, [setChatMessages, setChatLoading, dedupBlocks, setActiveChatIdSynced, hydrateTodos])

  const newChat = useCallback(async () => {
    setActiveChatIdSynced(null)
    setCompactMarkers({})
    setOverviewPanelOpenState(false)
    setPendingProjectId(null)
    setPendingProjectPath(null)
    setPlanModeStates((prev) => {
      if (!prev.__new__) return prev
      const next = { ...prev }
      delete next.__new__
      return next
    })
  }, [setActiveChatIdSynced])

  const newProjectSession = useCallback(async (projectId: string, projectPath: string) => {
    setActiveChatIdSynced(null)
    setOverviewPanelOpenState(false)
    setPendingProjectId(projectId)
    setPendingProjectPath(projectPath)
    setPlanModeStates((prev) => {
      if (!prev.__new__) return prev
      const next = { ...prev }
      delete next.__new__
      return next
    })
  }, [setActiveChatIdSynced])

  const switchPendingProject = useCallback((projectId: string, projectPath: string) => {
    setActiveChatIdSynced(null)
    setOverviewPanelOpenState(false)
    setPendingProjectId(projectId)
    setPendingProjectPath(projectPath)
  }, [setActiveChatIdSynced])

  const clearPendingProject = useCallback(() => {
    setPendingProjectId(null)
    setPendingProjectPath(null)
  }, [])

  const removeChat = useCallback(async (chatId: string) => {
    try {
      await deleteChat(chatId)
      setChats((prev) => prev.filter((c) => c.id !== chatId))
      setMessagesMap((prev) => {
        const next = { ...prev }
        delete next[chatId]
        return next
      })
      setQueuedMessagesForChat(chatId, [])
      setTodosByChatId((prev) => {
        const next = { ...prev }
        delete next[chatId]
        return next
      })
      delete streamStatesRef.current[chatId]
      if (activeChatId === chatId) {
        const deletedChat = chats.find((c) => c.id === chatId)
        const deletedWasProject = isProjectChat(deletedChat)
        const remaining = chats.filter((c) => c.id !== chatId)
        const sameKindRemaining = remaining.filter((c) => isProjectChat(c) === deletedWasProject)
        const nextChat = sameKindRemaining[0]
        if (nextChat) {
          await selectChat(nextChat.id)
        } else {
          setActiveChatIdSynced(null)
        }
      }
    } catch (err) {
      console.error('Failed to delete chat:', err)
    }
  }, [activeChatId, chats, selectChat, setQueuedMessagesForChat, setActiveChatIdSynced])

  const updateChatTitle = useCallback(async (chatId: string, title: string) => {
    try {
      await renameChat(chatId, title)
      setChats((prev) => prev.map((c) => (c.id === chatId ? { ...c, title } : c)))
    } catch (err) {
      console.error('Failed to rename chat:', err)
    }
  }, [])

  const updateChatPinned = useCallback(async (chatId: string, pinned: boolean) => {
    try {
      const result = await setChatPinned(chatId, pinned)
      const pinnedAt = pinned ? (result.pinnedAt || new Date().toISOString()) : undefined
      setChats((prev) => prev.map((c) => (c.id === chatId ? { ...c, pinnedAt } : c)))
    } catch (err) {
      console.error('Failed to update pinned chat:', err)
    }
  }, [])

  const updateChatArchived = useCallback(async (chatId: string, archived: boolean) => {
    try {
      const result = await setChatArchived(chatId, archived)
      const archivedAt = archived ? (result.archivedAt || new Date().toISOString()) : undefined
      setChats((prev) => prev.map((c) => (c.id === chatId ? { ...c, archivedAt } : c)))

      if (archived && activeChatId === chatId) {
        const archivedChat = chats.find((c) => c.id === chatId)
        const archivedWasProject = isProjectChat(archivedChat)
        const remaining = chats.filter((c) => c.id !== chatId && !c.archivedAt)
        const sameKindRemaining = remaining.filter((c) => isProjectChat(c) === archivedWasProject)
        const nextChat = sameKindRemaining[0]
        if (nextChat) {
          await selectChat(nextChat.id)
        } else {
          setActiveChatIdSynced(null)
        }
      }
    } catch (err) {
      console.error('Failed to update archived chat:', err)
    }
  }, [activeChatId, chats, selectChat, setActiveChatIdSynced])

  const removeProject = useCallback(async (projectId: string) => {
    try {
      await deleteProject(projectId)
      setChats((prev) => prev.filter((c) => c.projectId !== projectId))
      if (activeChatId) {
        const activeChat = chats.find((c) => c.id === activeChatId)
        if (activeChat && activeChat.projectId === projectId) {
          setActiveChatIdSynced(null)
        }
      }
    } catch (err) {
      console.error('Failed to delete project:', err)
    }
  }, [activeChatId, chats, setActiveChatIdSynced])

  const updateProjectName = useCallback(async (projectId: string, name: string) => {
    try {
      await renameProject(projectId, name)
    } catch (err) {
      console.error('Failed to rename project:', err)
    }
  }, [])

  const stopMessage = useCallback(async () => {
    if (activeChatId) {
      const chatId = activeChatId
      try {
        await abortChat(chatId)
      } catch (err) {
        console.error('Failed to abort chat:', err)
      }
    }
  }, [activeChatId])

  const clearChatContext = useCallback(async (chatId: string) => {
    if (!chatId) return false
    try {
      const result = await clearChatAPI(chatId)
      if (result.success) {
        // Clear frontend state for this chat
        setMessagesMap((prev) => {
          const next = { ...prev }
          delete next[chatId]
          return next
        })
        setCompactMarkers((prev) => {
          const next = { ...prev }
          delete next[chatId]
          return next
        })
        setPlanModeStates((prev) => {
          const next = { ...prev }
          delete next[chatId]
          return next
        })
        setTodosByChatId((prev) => {
          const next = { ...prev }
          delete next[chatId]
          return next
        })
        // Clear stream state
        delete streamStatesRef.current[chatId]
        return true
      }
      return false
    } catch (err) {
      console.error('Failed to clear chat:', err)
      return false
    }
  }, [])

  const resolveToolApproval = useCallback(async (
    toolUseId: string,
    decision: 'allow' | 'allow_session' | 'deny'
  ) => {
    if (!activeChatId) return
    const chatId = activeChatId
    // Strip "approval-" prefix if present (used for dedup but backend needs raw toolUseId)
    const rawToolUseId = toolUseId.startsWith('approval-') ? toolUseId.slice('approval-'.length) : toolUseId
    try {
      const result = await resolveApproval(
        chatId,
        rawToolUseId,
        decision,
        decision === 'allow_session'
      )
      if (result.success) {
        const state = streamStatesRef.current[chatId]
        const blockId = `approval-${rawToolUseId}`
        if (state) {
          state.streamBlocks = state.streamBlocks.filter(
            (block) => block.id !== blockId
          )
        }
        setChatMessages(chatId, (prev) => {
          const updated = [...prev]
          const lastIdx = updated.length - 1
          if (lastIdx >= 0 && updated[lastIdx].type === 'assistant') {
            const msg = { ...updated[lastIdx] }
            msg.streamBlocks = dedupBlocks(
              msg.streamBlocks?.filter((block) => block.id !== blockId) || []
            )
            updated[lastIdx] = msg
          }
          return updated
        })
      }
    } catch (err) {
      console.error('Failed to resolve approval:', err)
    }
  }, [activeChatId, setChatMessages, dedupBlocks])

  const sendQueuedMessageForChat = useCallback((chatId: string) => {
    if (loadingChatsRef.current.has(chatId)) return
    if (imChatIdRef.current === chatId && imQueuedMessagesRef.current.length > 0) {
      return
    }
    const nextMessage = (queuedMessagesRef.current[chatId] || []).find((message) => !message.guidanceStatus)
    if (!nextMessage) return
    setQueuedMessagesForChat(chatId, (prev) => prev.filter((message) => message.id !== nextMessage.id))
    void sendMessageImmediatelyRef.current?.(nextMessage.content, nextMessage.attachments, nextMessage.model, nextMessage.permissionProfile, chatId, false)
  }, [setQueuedMessagesForChat])

  const attachAutomationChatStream = useCallback(async (event: AutomationChatStartedEvent) => {
    const chatId = event.chatId?.trim()
    if (!chatId) return
    const runId = event.runId?.trim() || `automation-${Date.now()}-${crypto.randomUUID()}`

    const existingState = streamStatesRef.current[chatId]
    if (existingState?.runId === runId && existingState.loading) {
      setChatLoading(chatId, true)
      return
    }

    externalStreamDisposersRef.current[chatId]?.()
    delete externalStreamDisposersRef.current[chatId]

    const now = new Date().toISOString()
    const seedUserMessage: Message | undefined = (event.text || event.attachments?.length)
      ? {
        id: event.userMessageId || crypto.randomUUID(),
        type: 'user',
        content: event.text ?? '',
        timestamp: now,
        attachments: event.attachments,
      }
      : undefined
    const assistantMessage: Message = {
      id: crypto.randomUUID(),
      type: 'assistant',
      content: '',
      timestamp: now,
      streamBlocks: [],
      thinkingBlocks: [],
      toolCallBlocks: [],
    }
    const streamState: ChatStreamState = {
      runId,
      streamBlocks: [],
      thinkingBlocks: [],
      toolCallBlocks: [],
      activeThinkingBlockId: null,
      activeTextBlockId: null,
      activeTextKind: null,
      finalText: '',
      assistantMessageId: assistantMessage.id,
      startedAt: Date.now(),
      loading: true,
      seedUserMessage,
    }
    streamStatesRef.current[chatId] = streamState

    setChatLoading(chatId, true)
    setChatMessages(chatId, (prev) => {
      const next = [...prev]
      if (seedUserMessage) {
        upsertLiveUserMessage(next, seedUserMessage, assistantMessage.id)
      }
      if (!next.some((message) => message.id === assistantMessage.id)) {
        next.push(assistantMessage)
      }
      return next
    })

    const chatTitleSource = event.title || seedUserMessage?.content || '自动化运行'
    const chatTitle = chatTitleSource.length > 50 ? `${chatTitleSource.slice(0, 50)}...` : chatTitleSource
    setChats((prev) => {
      const existing = prev.find((chat) => chat.id === chatId)
      const updated: ChatInfo = existing
        ? {
          ...existing,
          title: existing.title || chatTitle,
          updatedAt: now,
          sessionType: existing.sessionType || (event.projectId ? 'project' : existing.sessionType),
          projectId: existing.projectId || event.projectId,
          projectPath: existing.projectPath || event.projectPath,
        }
        : {
          id: chatId,
          title: chatTitle,
          createdAt: now,
          updatedAt: now,
          sessionType: event.projectId ? 'project' : undefined,
          projectId: event.projectId,
          projectPath: event.projectPath,
        }
      return sortChats([updated, ...prev.filter((chat) => chat.id !== chatId)])
    })

    const syncLegacyBlocks = () => {
      streamState.thinkingBlocks = streamState.streamBlocks
        .filter((block): block is Extract<StreamBlock, { type: 'thinking' }> => block.type === 'thinking')
        .map(({ id, content }) => ({ id, content }))

      streamState.toolCallBlocks = streamState.streamBlocks
        .filter((block): block is Extract<StreamBlock, { type: 'tool_call' }> => block.type === 'tool_call')
        .map(({ type: _type, ...toolBlock }) => toolBlock)
    }

    const closeActiveThinkingBlock = () => {
      if (!streamState.activeThinkingBlockId) return
      const idx = streamState.streamBlocks.findIndex(
        (block) => block.type === 'thinking' && block.id === streamState.activeThinkingBlockId
      )
      if (idx >= 0 && streamState.streamBlocks[idx].type === 'thinking' && !streamState.streamBlocks[idx].content) {
        streamState.streamBlocks.splice(idx, 1)
      }
      streamState.activeThinkingBlockId = null
    }

    const appendTextDelta = (delta: string, textKind: 'response' | 'thought' = 'response') => {
      if (!delta) return
      if (streamState.activeTextBlockId && streamState.activeTextKind === textKind) {
        const idx = streamState.streamBlocks.findIndex(
          (block) => block.type === 'text' && block.id === streamState.activeTextBlockId
        )
        if (idx >= 0 && streamState.streamBlocks[idx].type === 'text') {
          streamState.streamBlocks[idx].content += delta
          return
        }
      }
      streamState.activeTextBlockId = crypto.randomUUID()
      streamState.activeTextKind = textKind
      streamState.streamBlocks.push({
        id: streamState.activeTextBlockId,
        type: 'text',
        textKind,
        content: delta,
      })
    }

    const updateAssistantMessage = () => {
      syncLegacyBlocks()
      setChatMessages(chatId, (prev) => {
        const updated = [...prev]
        const msgIdx = updated.findIndex((message) => message.id === streamState.assistantMessageId)
        if (msgIdx >= 0 && updated[msgIdx].type === 'assistant') {
          updated[msgIdx] = {
            ...updated[msgIdx],
            content: streamState.finalText,
            streamBlocks: dedupBlocks([...streamState.streamBlocks]),
            thinkingBlocks: [...streamState.thinkingBlocks],
            toolCallBlocks: [...streamState.toolCallBlocks],
            processingDurationMs: streamState.processingDurationMs,
          }
          return updated
        }
        updated.push({
          id: streamState.assistantMessageId,
          type: 'assistant',
          content: streamState.finalText,
          timestamp: now,
          streamBlocks: dedupBlocks([...streamState.streamBlocks]),
          thinkingBlocks: [...streamState.thinkingBlocks],
          toolCallBlocks: [...streamState.toolCallBlocks],
          processingDurationMs: streamState.processingDurationMs,
        })
        return updated
      })
    }

    const persistProcessingDuration = () => {
      if (!streamState.processingDurationMs) return
      updateLastAssistantProcessingDuration(chatId, streamState.processingDurationMs).catch((err) => {
        console.error('Failed to persist automation processing duration:', err)
      })
    }

    const finishStream = async (opts?: { removeEmptyAssistant?: boolean }) => {
      streamState.processingDurationMs = Date.now() - streamState.startedAt
      if (opts?.removeEmptyAssistant) {
        const hasSubstantiveContent = Boolean(streamState.finalText) ||
          streamState.streamBlocks.some((b) => b.type === 'text' && b.content) ||
          streamState.streamBlocks.some((b) => b.type === 'tool_call') ||
          streamState.thinkingBlocks.length > 0
        if (!hasSubstantiveContent) {
          setChatMessages(chatId, (prev) => prev.filter((m) => m.id !== streamState.assistantMessageId))
        } else {
          updateAssistantMessage()
          persistProcessingDuration()
        }
      } else {
        updateAssistantMessage()
        persistProcessingDuration()
      }
      setChatLoading(chatId, false)
      streamState.loading = false
      releasePendingGuidanceForChat(chatId)
      externalStreamDisposersRef.current[chatId]?.()
      delete externalStreamDisposersRef.current[chatId]
      await Promise.allSettled([
        loadChats(),
        hydrateTodos(chatId),
      ])
      sendQueuedMessageForChat(chatId)
    }

    externalStreamDisposersRef.current[chatId] = subscribeChatStream(chatId, (streamEvent: StreamEvent) => {
      if (streamEvent.runId && streamEvent.runId !== runId) return
      if (streamEvent.type === 'text_delta') {
        closeActiveThinkingBlock()
        const delta = streamEvent.content || ''
        streamState.finalText += delta
        appendTextDelta(delta, 'response')
        updateAssistantMessage()
      } else if (streamEvent.type === 'thought') {
        closeActiveThinkingBlock()
        const delta = streamEvent.content || ''
        streamState.finalText += delta
        appendTextDelta(delta, 'thought')
        updateAssistantMessage()
      } else if (streamEvent.type === 'tool_call') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        const blockId = streamEvent.id || streamEvent.toolUseId || crypto.randomUUID()
        if (!streamState.streamBlocks.some((block) => block.type === 'tool_call' && block.id === blockId)) {
          streamState.streamBlocks.push({
            id: blockId,
            type: 'tool_call',
            name: streamEvent.toolName || '',
            args: streamEvent.toolArgs || {},
            status: 'pending',
          })
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'tool_update') {
        const updateId = streamEvent.id || streamEvent.toolUseId
        if (updateId) {
          streamState.streamBlocks = streamState.streamBlocks.map((block) =>
            block.type === 'tool_call' && block.id === updateId
              ? {
                ...block,
                result: streamEvent.content || block.result,
                metadata: {
                  ...(block.metadata || {}),
                  ...(streamEvent.metadata || {}),
                },
              }
              : block
          )
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'tool_result') {
        const resultId = streamEvent.id || streamEvent.toolUseId
        if (resultId) {
          streamState.streamBlocks = streamState.streamBlocks.map((block) =>
            block.type === 'tool_call' && block.id === resultId
              ? {
                ...block,
                status: 'completed',
                result: streamEvent.content || '',
                isError: streamEvent.isError,
                metadata: {
                  ...(block.metadata || {}),
                  ...(streamEvent.metadata || {}),
                },
              }
              : block
          )
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'todo_updated') {
        setTodosByChatId((prev) => ({ ...prev, [chatId]: streamEvent.todos || [] }))
      } else if (streamEvent.type === 'guidance_applied') {
        if (streamEvent.id) {
          markGuidanceApplied(chatId, streamEvent.id, streamEvent.content)
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          if (!streamState.streamBlocks.some((block) => block.type === 'guidance_applied' && block.id === streamEvent.id)) {
            streamState.streamBlocks.push({
              id: streamEvent.id,
              type: 'guidance_applied',
              content: streamEvent.content,
            })
          } 
          updateAssistantMessage()
        }
      } else if (streamEvent.type === 'context_compaction') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        const blockId = streamEvent.id || `context-compaction-${streamState.streamBlocks.length}`
        if (!streamState.streamBlocks.some((block) => block.type === 'context_compaction' && block.id === blockId)) {
          streamState.streamBlocks.push({
            id: blockId,
            type: 'context_compaction',
            content: streamEvent.content || undefined,
          } as ContextCompactionStreamBlock)
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'approval_request') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        const rawToolUseId = streamEvent.toolUseId || streamEvent.id || crypto.randomUUID()
        const blockId = `approval-${rawToolUseId}`
        if (!streamState.streamBlocks.some((block) => block.type === 'approval_request' && block.id === blockId)) {
          streamState.streamBlocks.push({
            id: blockId,
            type: 'approval_request',
            toolName: streamEvent.toolName || '',
            args: streamEvent.toolArgs || {},
            reason: streamEvent.content || '',
            status: 'pending',
            rulePattern: streamEvent.rulePattern || undefined,
            permissionSource: streamEvent.permissionSource || undefined,
          } as ApprovalStreamBlock)
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'auto_review_update') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        const rawToolUseId = streamEvent.toolUseId || streamEvent.id || crypto.randomUUID()
        const blockId = `auto-review-${rawToolUseId}`
        const status = streamEvent.autoReviewStatus || 'reviewing'
        if (!streamState.streamBlocks.some((block) => block.type === 'tool_call' && block.id === rawToolUseId)) {
          streamState.streamBlocks.push({
            id: rawToolUseId,
            type: 'tool_call',
            name: streamEvent.toolName || '',
            args: streamEvent.toolArgs || {},
            status: 'pending',
          })
        }
        if (status !== 'reviewing') {
          streamState.streamBlocks = streamState.streamBlocks.map((block) =>
            block.type === 'tool_call' && block.id === rawToolUseId && block.status === 'pending'
              ? {
                ...block,
                status: status === 'allowed' ? 'pending' : 'completed',
                isError: status === 'allowed' ? block.isError : true,
                result: status === 'allowed' ? block.result : (streamEvent.content || block.result || ''),
              }
              : block
          )
        }
        const existingIndex = streamState.streamBlocks.findIndex((block) => block.id === blockId)
        if (existingIndex >= 0) {
          const block = streamState.streamBlocks[existingIndex]
          if (block.type === 'auto_review_update') {
            streamState.streamBlocks[existingIndex] = {
              ...block,
              toolName: streamEvent.toolName || block.toolName,
              args: streamEvent.toolArgs || block.args,
              reason: streamEvent.content || block.reason,
              status,
              toolUseId: rawToolUseId,
              permissionSource: streamEvent.permissionSource || block.permissionSource,
            } as AutoReviewStreamBlock
          }
        } else {
          streamState.streamBlocks.push({
            id: blockId,
            type: 'auto_review_update',
            toolUseId: rawToolUseId,
            toolName: streamEvent.toolName || '',
            args: streamEvent.toolArgs || {},
            reason: streamEvent.content || undefined,
            status,
            permissionSource: streamEvent.permissionSource || undefined,
          } as AutoReviewStreamBlock)
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'plan_enter') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        setPlanModeStates((prev) => ({ ...prev, [chatId]: { isActive: true, planFilePath: streamEvent.planFilePath || '', planContent: '' } }))
        updateAssistantMessage()
      } else if (streamEvent.type === 'plan_exit') {
        setPlanModeStates((prev) => ({ ...prev, [chatId]: { isActive: false, planFilePath: '', planContent: '' } }))
      } else if (streamEvent.type === 'plan_content_update') {
        setPlanModeStates((prev) => ({ ...prev, [chatId]: { ...prev[chatId] || { isActive: false, planFilePath: '', planContent: '' }, planContent: ((prev[chatId]?.planContent || '') + (streamEvent.content || '')) } }))
      } else if (streamEvent.type === 'plan_approval_request') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        const blockId = streamEvent.id || crypto.randomUUID()
        if (!streamState.streamBlocks.some((block) => block.type === 'plan_approval_request' && block.id === blockId)) {
          streamState.streamBlocks.push({
            id: blockId,
            type: 'plan_approval_request',
            planFilePath: streamEvent.planFilePath || undefined,
            content: streamEvent.content || '',
            status: 'pending',
          } as PlanApprovalStreamBlock)
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'ask_user') {
        closeActiveThinkingBlock()
        streamState.activeTextBlockId = null
        streamState.activeTextKind = null
        const blockId = streamEvent.id || crypto.randomUUID()
        if (!streamState.streamBlocks.some((block) => block.id === blockId)) {
          streamState.streamBlocks.push({
            id: blockId,
            type: 'ask_user',
            questions: streamEvent.questions || [],
            status: 'pending',
            agentId: streamEvent.agentId,
          } as AskUserStreamBlock)
        }
        updateAssistantMessage()
      } else if (streamEvent.type === 'done') {
        closeActiveThinkingBlock()
        void finishStream()
      } else if (streamEvent.type === 'aborted') {
        closeActiveThinkingBlock()
        streamState.streamBlocks = streamState.streamBlocks.map((block) =>
          block.type === 'tool_call' && block.status === 'pending'
            ? { ...block, status: 'completed', result: streamEvent.reason ? `Aborted: ${streamEvent.reason}` : 'Aborted', isError: true }
            : block.type === 'approval_request' && block.status === 'pending'
              ? { ...block, status: 'denied' }
              : block.type === 'auto_review_update' && block.status === 'reviewing'
                ? { ...block, status: 'cancelled' }
                : block.type === 'plan_approval_request' && block.status === 'pending'
                  ? { ...block, status: 'rejected' }
                  : block.type === 'ask_user' && block.status === 'pending'
                    ? { ...block, status: 'answered', answers: {} }
                    : block
        )
        void finishStream({ removeEmptyAssistant: true })
      } else if (streamEvent.type === 'llm_retry') {
        const blockId = 'llm-retry'
        if (streamEvent.retryStatus === 'recovered') {
          const idx = streamState.streamBlocks.findIndex((b) => b.type === 'llm_retry' && b.id === blockId)
          if (idx >= 0) {
            streamState.streamBlocks.splice(idx, 1)
            updateAssistantMessage()
          }
        } else {
          // retrying or exhausted: update or create the single block in-place
          const existing = streamState.streamBlocks.find((b) => b.type === 'llm_retry' && b.id === blockId)
          if (existing) {
            const rb = existing as LLMRetryStreamBlock
            rb.attempt = streamEvent.retryAttempt ?? rb.attempt
            rb.max = streamEvent.retryMax ?? rb.max
            rb.error = streamEvent.retryError ?? rb.error
            rb.delayMs = streamEvent.retryDelayMs ?? rb.delayMs
            rb.status = streamEvent.retryStatus || 'retrying'
          } else {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'llm_retry',
              attempt: streamEvent.retryAttempt,
              max: streamEvent.retryMax,
              error: streamEvent.retryError,
              delayMs: streamEvent.retryDelayMs,
              status: streamEvent.retryStatus || 'retrying',
            } as LLMRetryStreamBlock)
          }
          updateAssistantMessage()
        }
      } else if (streamEvent.type === 'error') {
        closeActiveThinkingBlock()
        streamState.finalText = `Error: ${streamEvent.error}`
        void finishStream()
      }
    }, runId)

    try {
      const chatData = await getChat(chatId)
      const merged = mergeAssistantMessages(chatData.chat.messages)
      setCompactMarkers((prev) => ({ ...prev, [chatId]: chatData.chat.compactMarker }))
      setChatMessages(chatId, (prev) => {
        const withLive = [...merged]
        const liveMessages = prev.filter((message) => {
          if (message.id === streamState.assistantMessageId) return true
          if (seedUserMessage && message.id === seedUserMessage.id) return true
          return false
        })
        for (const message of liveMessages) {
          if (message.type === 'user') {
            upsertLiveUserMessage(withLive, message, streamState.assistantMessageId)
            continue
          }
          const existingIndex = withLive.findIndex((item) => item.id === message.id)
          if (existingIndex >= 0) {
            withLive[existingIndex] = message
            continue
          }
          withLive.push(message)
        }
        return withLive
      })
      await hydrateTodos(chatId)
    } catch (err) {
      console.error('Failed to hydrate automation chat:', err)
    }
  }, [dedupBlocks, hydrateTodos, loadChats, markGuidanceApplied, releasePendingGuidanceForChat, sendQueuedMessageForChat, setChatLoading, setChatMessages, sortChats])

  const sendMessageImmediately = useCallback(async (content: string, attachments: Attachment[] = [], model?: string, permissionProfile?: string, targetChatId?: string, isNewChat = !targetChatId, options: SendMessageOptions = {}) => {
    const existingChatId = isNewChat ? undefined : (targetChatId || activeChatIdRef.current || undefined)
    const pendingChatId = targetChatId || existingChatId || crypto.randomUUID()
    setChatLoading(pendingChatId, true)
    if (isNewChat) {
      setActiveChatIdSynced(pendingChatId)
    }

    let payloadAttachments
    try {
      payloadAttachments = await Promise.all(attachments.map(async (att) => {
        const buf = await att.file.arrayBuffer()
        const base64 = bytesToBase64(new Uint8Array(buf))
        return {
          name: att.name,
          mimeType: att.type,
          size: att.size,
          dataBase64: base64,
        }
      }))
    } catch (err) {
      console.error('Failed to read attachments:', err)
      setChatLoading(pendingChatId, false)
      return
    }

    if (existingChatId) {
      const currentChat = chats.find((c) => c.id === existingChatId)
      if (currentChat && !currentChat.title) {
        const titleSource = content || attachments[0]?.name || ''
        const title = titleSource.length > 50 ? titleSource.slice(0, 50) + '...' : titleSource
        setChats((prev) =>
          prev.map((c) => (c.id === existingChatId ? { ...c, title } : c))
        )
      }
    }

    const uploadedAttachmentPreviews: MessageAttachment[] = attachments.map((att, index) => ({
      id: att.id,
      kind: att.type.startsWith('image/') ? 'image' : 'file',
      name: att.name,
      mimeType: att.type,
      sizeBytes: att.size,
      dataUrl: att.type.startsWith('image/')
        ? `data:${att.type};base64,${payloadAttachments[index]?.dataBase64 || ''}`
        : undefined,
    }))

    const userMessage: Message = {
      id: options.userMessageId || crypto.randomUUID(),
      type: 'user',
      content,
      timestamp: new Date().toISOString(),
      attachments: [
        ...(options.optimisticAttachments || []),
        ...uploadedAttachmentPreviews,
      ],
    }
    const runId = `run-${Date.now()}-${crypto.randomUUID()}`

    const assistantMessage: Message = {
      id: crypto.randomUUID(),
      type: 'assistant',
      content: '',
      timestamp: new Date().toISOString(),
      streamBlocks: [],
      thinkingBlocks: [],
      toolCallBlocks: [],
    }

    const streamKey = pendingChatId
    const streamState: ChatStreamState = {
      runId,
      streamBlocks: [],
      thinkingBlocks: [],
      toolCallBlocks: [],
      activeThinkingBlockId: null,
      activeTextBlockId: null,
      activeTextKind: null,
      finalText: '',
      assistantMessageId: assistantMessage.id,
      startedAt: Date.now(),
      loading: true,
      seedUserMessage: userMessage,
    }
    streamStatesRef.current[streamKey] = streamState

    setChatMessages(streamKey, (prev) => {
      if (!existingChatId) return [userMessage, assistantMessage]
      if (options.rewindBeforeMessageId) {
        const rewindIndex = prev.findIndex((message) => message.id === options.rewindBeforeMessageId)
        const retained = rewindIndex >= 0 ? prev.slice(0, rewindIndex) : prev
        return [...retained, userMessage, assistantMessage]
      }
      return [...prev, userMessage, assistantMessage]
    })

    const syncLegacyBlocks = () => {
      streamState.thinkingBlocks = streamState.streamBlocks
        .filter((block): block is Extract<StreamBlock, { type: 'thinking' }> => block.type === 'thinking')
        .map(({ id, content }) => ({ id, content }))

      streamState.toolCallBlocks = streamState.streamBlocks
        .filter((block): block is Extract<StreamBlock, { type: 'tool_call' }> => block.type === 'tool_call')
        .map(({ type: _type, ...toolBlock }) => toolBlock)
    }

    const closeActiveThinkingBlock = () => {
      if (!streamState.activeThinkingBlockId) return
      const idx = streamState.streamBlocks.findIndex(
        (block) => block.type === 'thinking' && block.id === streamState.activeThinkingBlockId
      )
      if (idx >= 0 && streamState.streamBlocks[idx].type === 'thinking' && !streamState.streamBlocks[idx].content) {
        streamState.streamBlocks.splice(idx, 1)
      }
      streamState.activeThinkingBlockId = null
    }

    const appendTextDelta = (delta: string, textKind: 'response' | 'thought' = 'response') => {
      if (!delta) return
      if (streamState.activeTextBlockId && streamState.activeTextKind === textKind) {
        const idx = streamState.streamBlocks.findIndex(
          (block) => block.type === 'text' && block.id === streamState.activeTextBlockId
        )
        if (idx >= 0 && streamState.streamBlocks[idx].type === 'text') {
          streamState.streamBlocks[idx].content += delta
          return
        }
      }
      streamState.activeTextBlockId = crypto.randomUUID()
      streamState.activeTextKind = textKind
      streamState.streamBlocks.push({
        id: streamState.activeTextBlockId,
        type: 'text',
        textKind,
        content: delta,
      })
    }

    const updateAssistantMessage = (targetChatId: string) => {
      syncLegacyBlocks()
      setChatMessages(targetChatId, (prev) => {
        const updated = [...prev]
        const msgIdx = updated.findIndex((m) => m.id === streamState.assistantMessageId)
        if (msgIdx >= 0 && updated[msgIdx].type === 'assistant') {
          updated[msgIdx] = {
            ...updated[msgIdx],
            content: streamState.finalText,
            streamBlocks: dedupBlocks([...streamState.streamBlocks]),
            thinkingBlocks: [...streamState.thinkingBlocks],
            toolCallBlocks: [...streamState.toolCallBlocks],
            processingDurationMs: streamState.processingDurationMs,
          }
        }
        return updated
      })
    }

    const persistProcessingDuration = (targetChatId: string) => {
      if (!targetChatId || targetChatId === '__new__' || !streamState.processingDurationMs) return
      updateLastAssistantProcessingDuration(targetChatId, streamState.processingDurationMs).catch((err) => {
        console.error('Failed to persist processing duration:', err)
      })
    }

    // Smooth typewriter buffer: incoming text deltas are queued and drained at a
    // steady rate via requestAnimationFrame, so uneven backend token timing is
    // smoothed out and multiple deltas within a frame collapse into one render.
    const MIN_CHARS_PER_FRAME = 3
    const MAX_CHARS_PER_FRAME = 64
    const CATCHUP_DIVISOR = 6
    let displayRafId: number | null = null
    let textBuffer = ''
    let bufferKind: 'response' | 'thought' = 'response'
    let bufferChatId = ''

    const drainDisplayBuffer = () => {
      displayRafId = null
      if (!textBuffer) return
      const step = Math.min(
        MAX_CHARS_PER_FRAME,
        Math.max(MIN_CHARS_PER_FRAME, Math.ceil(textBuffer.length / CATCHUP_DIVISOR))
      )
      const chunk = textBuffer.slice(0, step)
      textBuffer = textBuffer.slice(step)
      appendTextDelta(chunk, bufferKind)
      updateAssistantMessage(bufferChatId)
      if (textBuffer) {
        displayRafId = requestAnimationFrame(drainDisplayBuffer)
      }
    }

    const flushDisplayBuffer = () => {
      if (displayRafId != null) {
        cancelAnimationFrame(displayRafId)
        displayRafId = null
      }
      if (textBuffer) {
        appendTextDelta(textBuffer, bufferKind)
        textBuffer = ''
        updateAssistantMessage(bufferChatId)
      }
    }

    const enqueueDisplayText = (delta: string, kind: 'response' | 'thought', targetChatId: string) => {
      if (!delta) return
      if (textBuffer && bufferKind !== kind) {
        flushDisplayBuffer()
      }
      bufferKind = kind
      bufferChatId = targetChatId
      textBuffer += delta
      if (displayRafId == null) {
        displayRafId = requestAnimationFrame(drainDisplayBuffer)
      }
    }

    try {
      const startInPlanMode = isNewChat && Boolean(planModeStates.__new__?.isActive)
      const resolvedChatId = await sendMessageStream({
        text: content,
        chatId: pendingChatId,
        runId,
        model,
        permissionProfile,
        projectId: pendingProjectId || undefined,
        projectPath: pendingProjectPath || undefined,
        startInPlanMode,
        attachments: payloadAttachments,
        userMessageId: userMessage.id,
        reuseAttachmentsFromMessageId: options.reuseAttachmentsFromMessageId,
        rewindBeforeMessageId: options.rewindBeforeMessageId,
      }, (event: StreamEvent) => {
        if (event.runId !== runId) return
        const eventChatId = existingChatId || event.chatId || pendingChatId

        // Any non-text event must show buffered text first to preserve ordering.
        if (event.type !== 'text_delta' && event.type !== 'thought') {
          flushDisplayBuffer()
        }

        if (event.type === 'text_delta') {
          closeActiveThinkingBlock()
          const delta = event.content || ''
          streamState.finalText += delta
          enqueueDisplayText(delta, 'response', eventChatId)
        } else if (event.type === 'thought') {
          closeActiveThinkingBlock()
          const delta = event.content || ''
          streamState.finalText += delta
          enqueueDisplayText(delta, 'thought', eventChatId)
        } else if (event.type === 'tool_call') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          const blockId = event.id || event.toolUseId || crypto.randomUUID()
          if (!streamState.streamBlocks.some((b) => b.type === 'tool_call' && b.id === blockId)) {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'tool_call',
              name: event.toolName || '',
              args: event.toolArgs || {},
              status: 'pending',
            })
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'tool_update') {
          const updateId = event.id || event.toolUseId
          if (updateId) {
            streamState.streamBlocks = streamState.streamBlocks.map((block) =>
              block.type === 'tool_call' && block.id === updateId
                ? {
                  ...block,
                  result: event.content || block.result,
                  metadata: {
                    ...(block.metadata || {}),
                    ...(event.metadata || {}),
                  },
                }
                : block
            )
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'tool_result') {
          const resultId = event.id || event.toolUseId
          if (resultId) {
            streamState.streamBlocks = streamState.streamBlocks.map((block) =>
              block.type === 'tool_call' && block.id === resultId
                ? {
                  ...block,
                  status: 'completed',
                  result: event.content || '',
                  isError: event.isError,
                  metadata: {
                    ...(block.metadata || {}),
                    ...(event.metadata || {}),
                  },
                }
                : block
            )
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'todo_updated') {
          const todos = event.todos || []
          setTodosByChatId((prev) => ({ ...prev, [eventChatId]: todos }))
        } else if (event.type === 'guidance_applied') {
          if (event.id) {
            markGuidanceApplied(eventChatId, event.id, event.content)
            closeActiveThinkingBlock()
            streamState.activeTextBlockId = null
            streamState.activeTextKind = null
            if (!streamState.streamBlocks.some((block) => block.type === 'guidance_applied' && block.id === event.id)) {
              streamState.streamBlocks.push({
                id: event.id,
                type: 'guidance_applied',
                content: event.content,
              })
            }
            updateAssistantMessage(eventChatId)
          }
        } else if (event.type === 'context_compaction') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          const blockId = event.id || `context-compaction-${streamState.streamBlocks.length}`
          if (!streamState.streamBlocks.some((b) => b.type === 'context_compaction' && b.id === blockId)) {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'context_compaction',
              content: event.content || undefined,
            } as ContextCompactionStreamBlock)
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'approval_request') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          // Prefix ID with "approval-" to avoid collision with tool_call blocks that share the same toolUseID
          const rawToolUseId = event.toolUseId || event.id || crypto.randomUUID()
          const blockId = `approval-${rawToolUseId}`
          if (!streamState.streamBlocks.some((b) => b.type === 'approval_request' && b.id === blockId)) {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'approval_request',
              toolName: event.toolName || '',
              args: event.toolArgs || {},
              reason: event.content || '',
              status: 'pending',
              rulePattern: event.rulePattern || undefined,
              permissionSource: event.permissionSource || undefined,
            } as ApprovalStreamBlock)
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'auto_review_update') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          const rawToolUseId = event.toolUseId || event.id || crypto.randomUUID()
          const blockId = `auto-review-${rawToolUseId}`
          const status = event.autoReviewStatus || 'reviewing'
          if (!streamState.streamBlocks.some((block) => block.type === 'tool_call' && block.id === rawToolUseId)) {
            streamState.streamBlocks.push({
              id: rawToolUseId,
              type: 'tool_call',
              name: event.toolName || '',
              args: event.toolArgs || {},
              status: 'pending',
            })
          }
          if (status !== 'reviewing') {
            streamState.streamBlocks = streamState.streamBlocks.map((block) =>
              block.type === 'tool_call' && block.id === rawToolUseId && block.status === 'pending'
                ? {
                  ...block,
                  status: status === 'allowed' ? 'pending' : 'completed',
                  isError: status === 'allowed' ? block.isError : true,
                  result: status === 'allowed' ? block.result : (event.content || block.result || ''),
                }
                : block
            )
          }
          const existingIndex = streamState.streamBlocks.findIndex((b) => b.id === blockId)
          if (existingIndex >= 0) {
            const block = streamState.streamBlocks[existingIndex]
            if (block.type === 'auto_review_update') {
              streamState.streamBlocks[existingIndex] = {
                ...block,
                toolName: event.toolName || block.toolName,
                args: event.toolArgs || block.args,
                reason: event.content || block.reason,
                status,
                toolUseId: rawToolUseId,
                permissionSource: event.permissionSource || block.permissionSource,
              } as AutoReviewStreamBlock
            }
          } else {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'auto_review_update',
              toolUseId: rawToolUseId,
              toolName: event.toolName || '',
              args: event.toolArgs || {},
              reason: event.content || undefined,
              status,
              permissionSource: event.permissionSource || undefined,
            } as AutoReviewStreamBlock)
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'plan_enter') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          setPlanModeStates((prev) => ({ ...prev, [eventChatId]: { isActive: true, planFilePath: event.planFilePath || '', planContent: '' } }))
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'plan_exit') {
          setPlanModeStates((prev) => ({ ...prev, [eventChatId]: { isActive: false, planFilePath: '', planContent: '' } }))
        } else if (event.type === 'plan_content_update') {
          setPlanModeStates((prev) => ({ ...prev, [eventChatId]: { ...prev[eventChatId] || { isActive: false, planFilePath: '', planContent: '' }, planContent: ((prev[eventChatId]?.planContent || '') + (event.content || '')) } }))
        } else if (event.type === 'plan_approval_request') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          const blockId = event.id || crypto.randomUUID()
          if (!streamState.streamBlocks.some((b) => b.type === 'plan_approval_request' && b.id === blockId)) {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'plan_approval_request',
              planFilePath: event.planFilePath || undefined,
              content: event.content || '',
              status: 'pending',
            } as PlanApprovalStreamBlock)
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'ask_user') {
          closeActiveThinkingBlock()
          streamState.activeTextBlockId = null
          streamState.activeTextKind = null
          const blockId = event.id || crypto.randomUUID()
          if (!streamState.streamBlocks.some((b) => b.id === blockId)) {
            streamState.streamBlocks.push({
              id: blockId,
              type: 'ask_user',
              questions: event.questions || [],
              status: 'pending',
              agentId: event.agentId,
            } as AskUserStreamBlock)
          }
          updateAssistantMessage(eventChatId)
        } else if (event.type === 'done') {
          closeActiveThinkingBlock()
          streamState.processingDurationMs = Date.now() - streamState.startedAt
          updateAssistantMessage(eventChatId)
          persistProcessingDuration(eventChatId)
          setChatLoading(eventChatId, false)
          streamState.loading = false
          releasePendingGuidanceForChat(eventChatId)
          loadChats()
          sendQueuedMessageForChat(eventChatId)
        } else if (event.type === 'aborted') {
          closeActiveThinkingBlock()
          streamState.streamBlocks = streamState.streamBlocks.map((block) =>
            block.type === 'tool_call' && block.status === 'pending'
              ? { ...block, status: 'completed', result: event.reason ? `Aborted: ${event.reason}` : 'Aborted', isError: true }
              : block.type === 'approval_request' && block.status === 'pending'
                ? { ...block, status: 'denied' }
                : block.type === 'auto_review_update' && block.status === 'reviewing'
                  ? { ...block, status: 'cancelled' }
                  : block.type === 'plan_approval_request' && block.status === 'pending'
                    ? { ...block, status: 'rejected' }
                    : block.type === 'ask_user' && block.status === 'pending'
                      ? { ...block, status: 'answered', answers: {} }
              : block
          )
          streamState.processingDurationMs = Date.now() - streamState.startedAt
          const hasSubstantiveContent = Boolean(streamState.finalText) ||
            streamState.streamBlocks.some((b) => b.type === 'text' && b.content) ||
            streamState.streamBlocks.some((b) => b.type === 'tool_call') ||
            streamState.thinkingBlocks.length > 0
          if (!hasSubstantiveContent) {
            // Assistant never produced any content before the abort — drop the
            // empty placeholder so the last message is the user's, which makes
            // it eligible for edit-and-resend.
            setChatMessages(eventChatId, (prev) => prev.filter((m) => m.id !== streamState.assistantMessageId))
          } else {
            updateAssistantMessage(eventChatId)
            persistProcessingDuration(eventChatId)
          }
          setChatLoading(eventChatId, false)
          streamState.loading = false
          releasePendingGuidanceForChat(eventChatId)
        } else if (event.type === 'llm_retry') {
          const blockId = 'llm-retry'
          if (event.retryStatus === 'recovered') {
            const idx = streamState.streamBlocks.findIndex((b) => b.type === 'llm_retry' && b.id === blockId)
            if (idx >= 0) {
              streamState.streamBlocks.splice(idx, 1)
              updateAssistantMessage(eventChatId)
            }
          } else {
            const existing = streamState.streamBlocks.find((b) => b.type === 'llm_retry' && b.id === blockId)
            if (existing) {
              const rb = existing as LLMRetryStreamBlock
              rb.attempt = event.retryAttempt ?? rb.attempt
              rb.max = event.retryMax ?? rb.max
              rb.error = event.retryError ?? rb.error
              rb.delayMs = event.retryDelayMs ?? rb.delayMs
              rb.status = event.retryStatus || 'retrying'
            } else {
              streamState.streamBlocks.push({
                id: blockId,
                type: 'llm_retry',
                attempt: event.retryAttempt,
                max: event.retryMax,
                error: event.retryError,
                delayMs: event.retryDelayMs,
                status: event.retryStatus || 'retrying',
              } as LLMRetryStreamBlock)
            }
            updateAssistantMessage(eventChatId)
          }
        } else if (event.type === 'error') {
          closeActiveThinkingBlock()
          streamState.finalText = `Error: ${event.error}`
          streamState.processingDurationMs = Date.now() - streamState.startedAt
          updateAssistantMessage(eventChatId)
          persistProcessingDuration(eventChatId)
          setChatLoading(eventChatId, false)
          streamState.loading = false
          releasePendingGuidanceForChat(eventChatId)
        }
      })

      if (isNewChat && resolvedChatId) {
        setPlanModeStates((prev) => {
          if (!prev.__new__) return prev
          const next = { ...prev, [resolvedChatId]: prev[resolvedChatId] || prev.__new__ }
          delete next.__new__
          return next
        })

        if (resolvedChatId !== pendingChatId) {
          const optimisticMessages = messagesMap[pendingChatId]
          if (optimisticMessages) {
            setMessagesMap((prev) => {
              const next = { ...prev, [resolvedChatId]: prev[resolvedChatId] || optimisticMessages }
              delete next[pendingChatId]
              return next
            })
          }
          const optimisticTodos = todosByChatId[pendingChatId]
          if (optimisticTodos) {
            setTodosByChatId((prev) => {
              const next = { ...prev, [resolvedChatId]: prev[resolvedChatId] || optimisticTodos }
              delete next[pendingChatId]
              return next
            })
          }
          const optimisticQueue = queuedMessagesRef.current[pendingChatId]
          if (optimisticQueue) {
            setQueuedMessagesForChat(resolvedChatId, optimisticQueue)
            setQueuedMessagesForChat(pendingChatId, [])
          }
          const optimisticStreamState = streamStatesRef.current[pendingChatId]
          if (optimisticStreamState) {
            streamStatesRef.current[resolvedChatId] = optimisticStreamState
            delete streamStatesRef.current[pendingChatId]
          }
          if (loadingChatsRef.current.has(pendingChatId)) {
            setChatLoading(pendingChatId, false)
            setChatLoading(resolvedChatId, true)
          }
        }
        setActiveChatIdSynced(resolvedChatId)
        setPendingProjectId(null)
        setPendingProjectPath(null)
        const titleSource = content || attachments[0]?.name || 'Image attachment'
        const title = titleSource.length > 50 ? titleSource.slice(0, 50) + '...' : titleSource
        const newChatInfo: ChatInfo = {
          id: resolvedChatId,
          title,
          createdAt: new Date().toISOString(),
          updatedAt: new Date().toISOString(),
          sessionType: pendingProjectId ? 'project' : undefined,
          projectId: pendingProjectId || undefined,
          projectPath: pendingProjectPath || undefined,
        }
        setChats((prev) => {
          if (prev.some((c) => c.id === resolvedChatId)) return prev
          return [newChatInfo, ...prev]
        })
      }
    } catch (err) {
      const targetChatId = existingChatId || pendingChatId
      closeActiveThinkingBlock()
      streamState.finalText = `Error: ${err instanceof Error ? err.message : 'Unknown error'}`
      streamState.processingDurationMs = Date.now() - streamState.startedAt
      updateAssistantMessage(targetChatId)
      setChatLoading(targetChatId, false)
      streamState.loading = false
      releasePendingGuidanceForChat(targetChatId)
    }
  }, [chats, dedupBlocks, loadChats, markGuidanceApplied, messagesMap, pendingProjectId, pendingProjectPath, planModeStates, releasePendingGuidanceForChat, sendQueuedMessageForChat, setActiveChatIdSynced, setChatLoading, setChatMessages, setQueuedMessagesForChat, todosByChatId])

  useEffect(() => {
    sendMessageImmediatelyRef.current = sendMessageImmediately
  }, [sendMessageImmediately])

  useEffect(() => {
    let disposed = false
    getIMChatID()
      .then((chatId) => {
        if (!disposed) {
          imChatIdRef.current = chatId
        }
      })
      .catch(() => {
        /* none yet */
      })
    return () => {
      disposed = true
    }
  }, [])

  useEffect(() => {
    // Both automation (cron) and IM (Feishu) start runs from outside the UI.
    // They emit the same-shaped event so the chat surfaces and streams live.
    const handle = (raw: unknown) => {
      const event = normalizeAutomationChatStarted(raw)
      if (!event) return
      void attachAutomationChatStream(event)
    }
    const handleIMStarted = (raw: unknown) => {
      const event = normalizeAutomationChatStarted(raw)
      if (!event) return
      imChatIdRef.current = event.chatId
      void attachAutomationChatStream(event)
    }
    const disposeAutomation = EventsOn('automation:chat_started', handle)
    const disposeIM = EventsOn('im:chat_started', handleIMStarted)
    return () => {
      disposeAutomation()
      disposeIM()
    }
  }, [attachAutomationChatStream])

  useEffect(() => {
    const disposeQueued = EventsOn('im:message_queued', (raw: unknown) => {
      const message = normalizeIMQueuedMessage(raw)
      if (!message) return
      setIMQueuedMessagesSynced((prev) => {
        if (prev.some((item) => item.id === message.id)) return prev
        return [...prev, message]
      })
    })
    const disposeDequeued = EventsOn('im:message_dequeued', (raw: unknown) => {
      if (!raw || typeof raw !== 'object') return
      const event = raw as Record<string, unknown>
      const id = typeof event.id === 'string' ? event.id.trim() : ''
      if (!id) return
      setIMQueuedMessagesSynced((prev) => prev.filter((item) => item.id !== id))
      const chatId = imChatIdRef.current
      if (chatId) {
        window.setTimeout(() => {
          sendQueuedMessageForChat(chatId)
        }, 0)
      }
    })
    return () => {
      disposeQueued()
      disposeDequeued()
    }
  }, [sendQueuedMessageForChat, setIMQueuedMessagesSynced])

  const sendMessage = useCallback(async (content: string, attachments: Attachment[] = [], model?: string, permissionProfile?: string) => {
    const chatId = activeChatIdRef.current
    const targetChatId = chatId || crypto.randomUUID()
    if (loadingChatsRef.current.has(targetChatId) || (imChatIdRef.current === targetChatId && imQueuedMessagesRef.current.length > 0)) {
      enqueueMessage(targetChatId, content, attachments, model, permissionProfile)
      return
    }
    if ((queuedMessagesRef.current[targetChatId]?.length || 0) > 0) {
      enqueueMessage(targetChatId, content, attachments, model, permissionProfile)
      sendQueuedMessageForChat(targetChatId)
      return
    }
    await sendMessageImmediately(content, attachments, model, permissionProfile, targetChatId, !chatId)
  }, [enqueueMessage, sendMessageImmediately, sendQueuedMessageForChat])

  const editAndResendMessage = useCallback(async (messageId: string, newText: string) => {
    const chatId = activeChatIdRef.current
    if (!chatId || !messageId) return
    const trimmed = newText.trim()
    if (!trimmed) return
    const originalMessage = (messagesMap[chatId] || []).find((message) => message.id === messageId)
    if (!originalMessage) {
      console.warn('Cannot edit and resend missing message:', messageId)
      return
    }
    invalidateRewindDiffStatsCache(chatId, messageId)
    // Clear the stale seedUserMessage from the old stream state — otherwise
    // mergeLiveSeedMessages in setChatMessages would re-insert the deleted
    // message back into the list.
    const oldState = streamStatesRef.current[chatId]
    if (oldState?.seedUserMessage?.id === messageId) {
      oldState.seedUserMessage = undefined
    }
    await sendMessageImmediately(trimmed, [], undefined, undefined, chatId, false, {
      userMessageId: messageId,
      optimisticAttachments: originalMessage?.attachments || [],
      reuseAttachmentsFromMessageId: messageId,
      rewindBeforeMessageId: messageId,
    })
  }, [messagesMap, sendMessageImmediately])

  const approvePlan = useCallback(async (id: string) => {
    if (!activeChatId) return
    const chatId = activeChatId
    try {
      const result = await resolvePlanApproval(chatId, id, 'approve')
      if (result.success) {
        const state = streamStatesRef.current[chatId]
        if (state) {
          state.streamBlocks = state.streamBlocks.map((block) =>
            block.type === 'plan_approval_request' && block.id === id
              ? { ...block, status: 'approved' }
              : block
          )
        }
        setChatMessages(chatId, (prev) => {
          const updated = [...prev]
          const lastIdx = updated.length - 1
          if (lastIdx >= 0 && updated[lastIdx].type === 'assistant') {
            const msg = { ...updated[lastIdx] }
            msg.streamBlocks = dedupBlocks(
              msg.streamBlocks?.map((block) =>
                block.type === 'plan_approval_request' && block.id === id
                  ? { ...block, status: 'approved' }
                  : block
              ) || []
            )
            updated[lastIdx] = msg
          }
          return updated
        })
        setPlanModeStates((prev) => ({ ...prev, [chatId]: { isActive: false, planFilePath: '', planContent: '' } }))
      }
    } catch (err) {
      console.error('Failed to approve plan:', err)
    }
  }, [activeChatId, setChatMessages, dedupBlocks])

  const rejectPlan = useCallback(async (id: string) => {
    if (!activeChatId) return
    const chatId = activeChatId
    try {
      const result = await resolvePlanApproval(chatId, id, 'reject')
      if (result.success) {
        const state = streamStatesRef.current[chatId]
        if (state) {
          state.streamBlocks = state.streamBlocks.map((block) =>
            block.type === 'plan_approval_request' && block.id === id
              ? { ...block, status: 'rejected' }
              : block
          )
        }
        setChatMessages(chatId, (prev) => {
          const updated = [...prev]
          const lastIdx = updated.length - 1
          if (lastIdx >= 0 && updated[lastIdx].type === 'assistant') {
            const msg = { ...updated[lastIdx] }
            msg.streamBlocks = dedupBlocks(
              msg.streamBlocks?.map((block) =>
                block.type === 'plan_approval_request' && block.id === id
                  ? { ...block, status: 'rejected' }
                  : block
              ) || []
            )
            updated[lastIdx] = msg
          }
          return updated
        })
      }
    } catch (err) {
      console.error('Failed to reject plan:', err)
    }
  }, [activeChatId, setChatMessages, dedupBlocks])

  const planStart = useCallback((planFilePath: string) => {
    const chatId = activeChatIdRef.current || '__new__'
    if (chatId) setPlanModeStates((prev) => ({ ...prev, [chatId]: { isActive: true, planFilePath, planContent: '' } }))
  }, [])

  const planSubmit = useCallback(() => {
    const chatId = activeChatIdRef.current || '__new__'
    if (chatId) setPlanModeStates((prev) => ({ ...prev, [chatId]: { isActive: false, planFilePath: '', planContent: '' } }))
  }, [])

  const resolveAskUserMethod = useCallback(async (
    id: string,
    answers: Record<string, string>
  ) => {
    if (!activeChatId) return
    const chatId = activeChatId
    try {
      const result = await resolveAskUser(chatId, id, answers)
      if (result.success) {
        const state = streamStatesRef.current[chatId]
        if (state) {
          state.streamBlocks = state.streamBlocks.map((block) =>
            block.type === 'ask_user' && block.id === id
              ? { ...block, status: 'answered', answers }
              : block
          )
        }
        setChatMessages(chatId, (prev) => {
          const updated = [...prev]
          const lastIdx = updated.length - 1
          if (lastIdx >= 0 && updated[lastIdx].type === 'assistant') {
            const msg = { ...updated[lastIdx] }
            msg.streamBlocks = dedupBlocks(
              msg.streamBlocks?.map((block) =>
                block.type === 'ask_user' && block.id === id
                  ? { ...block, status: 'answered', answers }
                  : block
              ) || []
            )
            updated[lastIdx] = msg
          }
          return updated
        })
      }
    } catch (err) {
      console.error('Failed to resolve ask user question:', err)
    }
  }, [activeChatId, setChatMessages, dedupBlocks])

  const isChatLoading = useCallback((chatId: string) => loadingChats.has(chatId), [loadingChats])

  useEffect(() => {
    loadChats()
  }, [loadChats])

  return {
    chats,
    activeChatId,
    compactMarker,
    messages,
    isLoading,
    queuedMessages,
    imQueuedMessages,
    isChatLoading,
    loadChats,
    selectChat,
    attachAutomationChatStream,
    newChat,
    newProjectSession,
    switchPendingProject,
    clearPendingProject,
    pendingProjectId,
    pendingProjectPath,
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
    resolveToolApproval,
    approvePlan,
    rejectPlan,
    resolveAskUser: resolveAskUserMethod,
    planModeState,
    todos: activeTodos,
    overviewPanelOpen,
    setOverviewPanelOpen,
    planStart,
    planSubmit,
    setChatMessages,
  }
}
