import type { StreamEvent, ChatInfo, ChatDetail, SkillDefinition, ProjectInfo, GlobalInstructionsResponse, ProjectInstructionsResponse, ChatStreamRequest, ListFilesResponse, FileTreeChangeEvent, FilePreviewChangeEvent, LocalFileAttachmentResponse, ProvidersResponse, ProviderSecretResponse, SetProviderAuthRequest, UpsertCustomModelRequest, UpsertCustomProviderRequest, DeleteCustomProviderRequest, DeleteCustomModelRequest, ModelRefJSON, TodoItem, SubAgentInfo, SubAgentTranscript, BackgroundCommandUpdate, AutomationsResponse, CreateAutomationRequest, UpdateAutomationRequest } from './types'

export type { ProvidersResponse, ProviderSecretResponse, SetProviderAuthRequest, UpsertCustomModelRequest, UpsertCustomProviderRequest, DeleteCustomProviderRequest, DeleteCustomModelRequest, ModelRefJSON }
import {
  DeleteCustomProvider,
  GetProviders,
  GetCustomModelSecret,
  GetProviderSecret,
  RefreshCatalog,
  SetProviderAuth,
  UpsertCustomModel,
  UpsertCustomProvider,
  DeleteCustomModel,
  SetActiveModelRef,
  TestModelRef,
  SetSetting,
  ListChats,
  CreateChat,
  CreateProject,
  ListProjects,
  GetGlobalInstructions,
  GetProjectInstructions,
  ListAutomations,
  CreateAutomation,
  UpdateAutomation,
  DeleteAutomation,
  RunAutomationNow,
  SetAutomationEnabled,
  SaveGlobalInstructions,
  SaveProjectInstructions,
  ListProjectFiles,
  StartFilePreviewWatch,
  StartFileTreeWatch,
  StopFilePreviewWatch,
  StopFileTreeWatch,
  RenameProject,
  DeleteProject,
  SelectDirectory,
  GetChat,
  GetSubAgentTranscript,
  DeleteChat,
  RenameChat,
  SetChatArchived,
  SetChatPinned,
  AbortChat,
  ClearChat,
  GuideChat,
  ListSkills,
  ListSessionFiles,
  DeleteSkill,
  SetSkillEnabled,
  UploadSkill,
  ChatStream,
  GetConfig,
  ResolveApproval,
  GetPendingApprovals,
  GetSessionTodos,
  GetPlanContent,
  ResolvePlanApproval,
  ResolveAskUser,
  ListRunningSubAgents,
  SendMessageToSubAgent,
  RequestSubAgentShutdown,
  ResetMemory,
  ReadLocalFile,
  ReadLocalFileAttachment,
  RenameLocalFile,
  RevealLocalFile,
  TrashLocalFile,
  UpdateLastAssistantProcessingDuration,
  CreateLocalFile,
  CreateLocalDirectory,
  Rewind,
  GetRewindDiffStats,
  ReadBackgroundCommandOutput,
  GetIMConfig,
  SetFeishuConfig,
  SetFeishuEnabled,
  UnbindFeishu,
  GetWeChatConfig,
  StartWeChatLogin,
  PollWeChatLoginStatus,
  SetWeChatEnabled,
  UnbindWeChat,
  GetTelegramConfig,
  SetTelegramConfig,
  SetTelegramEnabled,
  UnbindTelegram,
  GetIMStatus,
  ListIMAllowlist,
  RevokeIMPeer,
  GenerateIMPairingCode,
  GetIMChatID,
  EnsureIMChat,
  GetIMReadiness,
  IMChannelBound,
} from '@/wailsjs/go/app/App'
import { EventsOn } from '@/wailsjs/runtime/runtime'

// ============================================================================
// API Functions — Wails Bindings
// ============================================================================

const toEventType = (value: unknown): StreamEvent['type'] => {
  const validTypes: StreamEvent['type'][] = [
    'text_delta',
    'thought',
    'tool_call',
    'tool_update',
    'tool_result',
    'context_compaction',
    'done',
    'error',
    'chat_created',
    'aborted',
    'approval_request',
    'auto_review_update',
    'plan_enter',
    'plan_exit',
    'plan_content_update',
    'plan_approval_request',
    'ask_user',
    'todo_updated',
    'guidance_applied',
    'subagent_transcript_update',
    'llm_retry',
  ]
  if (typeof value === 'string' && validTypes.includes(value as StreamEvent['type'])) {
    return value as StreamEvent['type']
  }
  return 'error'
}

const normalizeStreamEvent = (raw: Record<string, unknown>): StreamEvent => {
  const type = toEventType(raw.type)
  const base: StreamEvent = {
    type,
    content: typeof raw.content === 'string' ? raw.content : undefined,
    error: typeof raw.error === 'string' ? raw.error : undefined,
    chatId: typeof raw.chatId === 'string'
      ? raw.chatId
      : typeof raw.chat_id === 'string'
        ? raw.chat_id
        : undefined,
    runId: typeof raw.runId === 'string'
      ? raw.runId
      : typeof raw.run_id === 'string'
        ? raw.run_id
        : undefined,
    reason: typeof raw.reason === 'string' ? raw.reason : undefined,
    agentId: typeof raw.agentId === 'string'
      ? raw.agentId
      : typeof raw.agent_id === 'string'
        ? raw.agent_id
        : undefined,
    id: typeof raw.id === 'string' ? raw.id : undefined,
    toolName: typeof raw.toolName === 'string'
      ? raw.toolName
      : typeof raw.tool_name === 'string'
        ? raw.tool_name
        : undefined,
    toolArgs: (raw.toolArgs as Record<string, unknown>) || (raw.tool_args as Record<string, unknown>),
    toolUseId: typeof raw.toolUseId === 'string'
      ? raw.toolUseId
      : typeof raw.tool_use_id === 'string'
        ? raw.tool_use_id
        : undefined,
    isError: typeof raw.isError === 'boolean'
      ? raw.isError
      : typeof raw.is_error === 'boolean'
        ? raw.is_error
        : undefined,
    metadata: raw.metadata && typeof raw.metadata === 'object' && !Array.isArray(raw.metadata)
      ? raw.metadata as Record<string, unknown>
      : undefined,
    rulePattern: typeof raw.rulePattern === 'string'
      ? raw.rulePattern
      : typeof raw.rule_pattern === 'string'
        ? raw.rule_pattern
        : undefined,
    permissionSource: typeof raw.permissionSource === 'string'
      ? raw.permissionSource
      : typeof raw.permission_source === 'string'
        ? raw.permission_source
        : undefined,
    autoReviewStatus: normalizeAutoReviewStatus(raw.autoReviewStatus ?? raw.auto_review_status),
    planFilePath: typeof raw.planFilePath === 'string'
      ? raw.planFilePath
      : typeof raw.plan_file_path === 'string'
        ? raw.plan_file_path
        : undefined,
    questions: Array.isArray(raw.questions) ? raw.questions as StreamEvent['questions'] : undefined,
    todos: Array.isArray(raw.todos) ? normalizeTodos(raw.todos) : undefined,
    retryAttempt: typeof raw.retry_attempt === 'number' ? raw.retry_attempt : undefined,
    retryMax: typeof raw.retry_max === 'number' ? raw.retry_max : undefined,
    retryError: typeof raw.retry_error === 'string' ? raw.retry_error : undefined,
    retryDelayMs: typeof raw.retry_delay_ms === 'number' ? raw.retry_delay_ms : undefined,
    retryStatus: raw.retry_status === 'retrying' || raw.retry_status === 'exhausted' || raw.retry_status === 'recovered'
      ? raw.retry_status
      : undefined,
  }
  // For approval_request, map id -> toolUseId (backend puts toolUseID in the id field)
  if (type === 'approval_request' && base.toolUseId === undefined && base.id !== undefined) {
    base.toolUseId = base.id
  }
  return base
}

const normalizeAutoReviewStatus = (value: unknown): StreamEvent['autoReviewStatus'] => {
  return value === 'reviewing' || value === 'allowed' || value === 'denied' || value === 'failed' || value === 'cancelled'
    ? value
    : undefined
}

const normalizeTodoStatus = (value: unknown): TodoItem['status'] => {
  return value === 'in_progress' || value === 'completed' || value === 'cancelled' || value === 'pending'
    ? value
    : 'pending'
}

const normalizeTodoPriority = (value: unknown): TodoItem['priority'] => {
  return value === 'high' || value === 'low' || value === 'medium'
    ? value
    : 'medium'
}

const normalizeTodos = (rawTodos: unknown[]): TodoItem[] => {
  return rawTodos
    .filter((item): item is Record<string, unknown> => !!item && typeof item === 'object')
    .map((item) => ({
      content: typeof item.content === 'string' ? item.content : '',
      status: normalizeTodoStatus(item.status),
      priority: normalizeTodoPriority(item.priority),
    }))
    .filter((item) => item.content.trim() !== '')
}

export async function listProviders(): Promise<ProvidersResponse> {
  return GetProviders() as Promise<ProvidersResponse>
}

export async function readBackgroundCommandOutput(bashId: string, waitMs = 0): Promise<BackgroundCommandUpdate> {
  const raw = await ReadBackgroundCommandOutput(bashId, waitMs) as unknown as Record<string, unknown>
  return {
    bashId: typeof raw.bashId === 'string'
      ? raw.bashId
      : typeof raw.bash_id === 'string'
        ? raw.bash_id
        : bashId,
    output: typeof raw.output === 'string' ? raw.output : undefined,
    status: typeof raw.status === 'string' ? raw.status : undefined,
    exited: typeof raw.exited === 'boolean' ? raw.exited : false,
    error: typeof raw.error === 'string' ? raw.error : undefined,
    found: typeof raw.found === 'boolean' ? raw.found : false,
    metadata: raw.metadata && typeof raw.metadata === 'object' && !Array.isArray(raw.metadata)
      ? raw.metadata as Record<string, unknown>
      : undefined,
  }
}

export async function getProviderSecret(providerID: string): Promise<ProviderSecretResponse> {
  return GetProviderSecret(providerID) as Promise<ProviderSecretResponse>
}

export async function getCustomModelSecret(providerID: string, modelID: string): Promise<ProviderSecretResponse> {
  return GetCustomModelSecret(providerID, modelID) as Promise<ProviderSecretResponse>
}

export async function refreshProviderCatalog(): Promise<ProvidersResponse> {
  return RefreshCatalog() as Promise<ProvidersResponse>
}

export async function setProviderAuth(req: SetProviderAuthRequest): Promise<{ success: boolean }> {
  return SetProviderAuth(req as any) as Promise<{ success: boolean }>
}

export async function upsertCustomModel(req: UpsertCustomModelRequest): Promise<ProvidersResponse> {
  return UpsertCustomModel(req as any) as Promise<ProvidersResponse>
}

export async function upsertCustomProvider(req: UpsertCustomProviderRequest): Promise<ProvidersResponse> {
  return UpsertCustomProvider(req as any) as Promise<ProvidersResponse>
}

export async function deleteCustomProvider(req: DeleteCustomProviderRequest): Promise<ProvidersResponse> {
  return DeleteCustomProvider(req as any) as Promise<ProvidersResponse>
}

export async function deleteCustomModel(req: DeleteCustomModelRequest): Promise<ProvidersResponse> {
  return DeleteCustomModel(req as any) as Promise<ProvidersResponse>
}

export async function setActiveModelRef(model: ModelRefJSON): Promise<{ success: boolean }> {
  return SetActiveModelRef({ model } as any) as Promise<{ success: boolean }>
}

export async function testModelRef(model: ModelRefJSON, tool = false): Promise<{ success: boolean; error?: string }> {
  return TestModelRef({ model, tool } as any) as Promise<{ success: boolean; error?: string }>
}

export async function listChats(): Promise<{ chats: ChatInfo[] }> {
  return ListChats() as Promise<{ chats: ChatInfo[] }>
}

export async function createChat(title?: string): Promise<{ chat: ChatInfo }> {
  return CreateChat(title || '') as Promise<{ chat: ChatInfo }>
}

export async function createProject(title: string, projectPath: string): Promise<{ project: ProjectInfo }> {
  return CreateProject(title, projectPath) as Promise<{ project: ProjectInfo }>
}

export async function listProjects(): Promise<{ projects: ProjectInfo[] }> {
  return ListProjects() as Promise<{ projects: ProjectInfo[] }>
}

export async function getGlobalInstructions(): Promise<GlobalInstructionsResponse> {
  return GetGlobalInstructions() as Promise<GlobalInstructionsResponse>
}

export async function saveGlobalInstructions(content: string): Promise<GlobalInstructionsResponse> {
  return SaveGlobalInstructions(content) as Promise<GlobalInstructionsResponse>
}

export async function resetMemory(): Promise<{ success: boolean; error?: string }> {
  return ResetMemory() as Promise<{ success: boolean; error?: string }>
}

export async function getProjectInstructions(projectId: string): Promise<ProjectInstructionsResponse> {
  return GetProjectInstructions(projectId) as Promise<ProjectInstructionsResponse>
}

export async function saveProjectInstructions(projectId: string, content: string): Promise<ProjectInstructionsResponse> {
  return SaveProjectInstructions(projectId, content) as Promise<ProjectInstructionsResponse>
}

export async function listProjectFiles(projectId: string, relativePath = ''): Promise<ListFilesResponse> {
  return ListProjectFiles(projectId, relativePath) as Promise<ListFilesResponse>
}

export async function listSessionFiles(chatId: string, relativePath = ''): Promise<ListFilesResponse> {
  return ListSessionFiles(chatId, relativePath) as Promise<ListFilesResponse>
}

export async function startFileTreeWatch(rootType: 'project' | 'session', rootId: string): Promise<{ success: boolean; error?: string }> {
  return StartFileTreeWatch(rootType, rootId) as Promise<{ success: boolean; error?: string }>
}

export async function stopFileTreeWatch(): Promise<{ success: boolean; error?: string }> {
  return StopFileTreeWatch() as Promise<{ success: boolean; error?: string }>
}

export function onFileTreeChanged(callback: (event: FileTreeChangeEvent) => void): () => void {
  return EventsOn('file-tree:changed', (event: FileTreeChangeEvent) => {
    callback(event)
  })
}

export async function startFilePreviewWatch(filePath: string): Promise<{ success: boolean; error?: string }> {
  return StartFilePreviewWatch(filePath) as Promise<{ success: boolean; error?: string }>
}

export async function stopFilePreviewWatch(): Promise<{ success: boolean; error?: string }> {
  return StopFilePreviewWatch() as Promise<{ success: boolean; error?: string }>
}

export function onFilePreviewChanged(callback: (event: FilePreviewChangeEvent) => void): () => void {
  return EventsOn('file-preview:changed', (event: FilePreviewChangeEvent) => {
    callback(event)
  })
}

export async function renameProject(projectID: string, name: string): Promise<{ success: boolean }> {
  const result = await RenameProject(projectID, name)
  return result as unknown as { success: boolean }
}

export async function deleteProject(projectID: string): Promise<{ success: boolean }> {
  return DeleteProject(projectID) as Promise<{ success: boolean }>
}

export async function selectDirectory(): Promise<string> {
  return SelectDirectory() as Promise<string>
}

export async function getChat(chatId: string): Promise<{ chat: ChatDetail }> {
  return GetChat(chatId) as Promise<{ chat: ChatDetail }>
}

export async function getSubAgentTranscript(parentChatId: string, agentId: string): Promise<SubAgentTranscript> {
  return GetSubAgentTranscript(parentChatId, agentId) as Promise<SubAgentTranscript>
}

export async function getSessionTodos(chatId: string): Promise<TodoItem[]> {
  const todos = await GetSessionTodos(chatId)
  return normalizeTodos(Array.isArray(todos) ? todos : [])
}

export async function deleteChat(chatId: string): Promise<{ success: boolean }> {
  return DeleteChat(chatId) as Promise<{ success: boolean }>
}

export async function renameChat(chatId: string, title: string): Promise<{ success: boolean }> {
  const result = await RenameChat(chatId, title)
  return result as { success: boolean }
}

export async function setChatPinned(chatId: string, pinned: boolean): Promise<{ success: boolean; pinnedAt?: string }> {
  const result = await SetChatPinned(chatId, pinned)
  return result as { success: boolean; pinnedAt?: string }
}

export async function setChatArchived(chatId: string, archived: boolean): Promise<{ success: boolean; archivedAt?: string }> {
  const result = await SetChatArchived(chatId, archived)
  return result as { success: boolean; archivedAt?: string }
}

export async function abortChat(chatId: string): Promise<{
  aborted: boolean
  run_ids: string[]
  newly_aborted_ids?: string[]
  already_aborted_ids?: string[]
}> {
  return AbortChat(chatId) as Promise<{
    aborted: boolean
    run_ids: string[]
    newly_aborted_ids?: string[]
    already_aborted_ids?: string[]
  }>
}

export async function clearChat(chatId: string): Promise<{ success: boolean; error?: string }> {
  const result = await ClearChat(chatId) as Record<string, unknown>
  return { success: Boolean(result.success), error: typeof result.error === 'string' ? result.error : undefined }
}

export async function guideChat(chatId: string, runId: string | undefined, text: string): Promise<{
  success: boolean
  error?: string
  messageId?: string
  chatId?: string
  runId?: string
}> {
  return GuideChat(chatId, runId || '', text) as Promise<{
    success: boolean
    error?: string
    messageId?: string
    chatId?: string
    runId?: string
  }>
}

export async function updateLastAssistantProcessingDuration(
  chatId: string,
  durationMs: number
): Promise<{ success: boolean; error?: string; messageId?: string }> {
  return UpdateLastAssistantProcessingDuration(chatId, Math.max(1, Math.round(durationMs))) as Promise<{ success: boolean; error?: string; messageId?: string }>
}

export async function listSkills(): Promise<SkillDefinition[]> {
  return ListSkills() as Promise<SkillDefinition[]>
}

export async function uninstallSkill(skillName: string): Promise<{ success: boolean }> {
  return DeleteSkill(skillName) as Promise<{ success: boolean }>
}

export async function setSkillEnabled(skillName: string, enabled: boolean): Promise<void> {
  return SetSkillEnabled(skillName, enabled) as Promise<void>
}

export async function uploadSkill(
  uploadType: string,
  name: string,
  fileTreeJSON: string,
  fileDataBase64: string
): Promise<{ success: boolean; skill_name?: string; error?: string }> {
  return UploadSkill(uploadType, name, fileTreeJSON, fileDataBase64) as Promise<{
    success: boolean
    skill_name?: string
    error?: string
  }>
}

export async function sendMessageStream(
  req: ChatStreamRequest,
  onEvent: (event: StreamEvent) => void
): Promise<string> {
  const requestedChatId = typeof req.chatId === 'string' ? req.chatId.trim() : ''
  const expectedRunId = typeof req.runId === 'string' ? req.runId.trim() : ''
  const eventName = requestedChatId ? `stream:${requestedChatId}` : ''
  let dispose: (() => void) | undefined

  const handleEvent = (rawEvent: Record<string, unknown>) => {
    const event = normalizeStreamEvent(rawEvent)
    if (expectedRunId && event.runId !== expectedRunId) return
    onEvent(event)

    // Auto-cleanup on terminal events
    if (event.type === 'done' || event.type === 'error' || event.type === 'aborted') {
      dispose?.()
      dispose = undefined
    }
  }

  if (eventName) {
    dispose = EventsOn(eventName, handleEvent)
  }

  // Call Go ChatStream — returns chatID immediately, engine runs in goroutine
  const resolvedChatId = await ChatStream(req as any)
  if (!resolvedChatId) {
    dispose?.()
    throw new Error('Failed to start chat stream')
  }

  if (!eventName) {
    const resolvedEventName = `stream:${resolvedChatId}`
    dispose = EventsOn(resolvedEventName, handleEvent)
  }

  return resolvedChatId
}

export function subscribeChatStream(
  chatId: string,
  onEvent: (event: StreamEvent) => void,
  expectedRunId?: string
): () => void {
  const eventName = `stream:${chatId}`
  let dispose: (() => void) | undefined
  const runId = expectedRunId?.trim()

  const handleEvent = (rawEvent: Record<string, unknown>) => {
    const event = normalizeStreamEvent(rawEvent)
    if (runId && event.runId !== runId) return
    onEvent(event)
    if (event.type === 'done' || event.type === 'error' || event.type === 'aborted') {
      dispose?.()
      dispose = undefined
    }
  }

  dispose = EventsOn(eventName, handleEvent)
  return () => {
    dispose?.()
    dispose = undefined
  }
}

export async function setSetting(key: string, value: string): Promise<{ success: boolean; error?: string }> {
  return SetSetting(key, value) as Promise<{ success: boolean; error?: string }>
}

export async function getConfig(): Promise<Record<string, any>> {
  return GetConfig() as Promise<Record<string, any>>
}

export async function listAutomations(): Promise<AutomationsResponse> {
  return ListAutomations() as Promise<AutomationsResponse>
}

export async function createAutomation(req: CreateAutomationRequest): Promise<{ success: boolean; automation?: import('./types').Automation; error?: string }> {
  return CreateAutomation(req as any) as Promise<{ success: boolean; automation?: import('./types').Automation; error?: string }>
}

export async function updateAutomation(id: string, req: UpdateAutomationRequest): Promise<{ success: boolean; automation?: import('./types').Automation; error?: string }> {
  return UpdateAutomation(id, req as any) as Promise<{ success: boolean; automation?: import('./types').Automation; error?: string }>
}

export async function deleteAutomation(id: string): Promise<{ success: boolean; error?: string }> {
  return DeleteAutomation(id) as Promise<{ success: boolean; error?: string }>
}

export async function runAutomationNow(id: string): Promise<{ success: boolean; run?: import('./types').AutomationRun; error?: string }> {
  return RunAutomationNow(id) as Promise<{ success: boolean; run?: import('./types').AutomationRun; error?: string }>
}

export async function setAutomationEnabled(id: string, enabled: boolean): Promise<{ success: boolean; automation?: import('./types').Automation; error?: string }> {
  return SetAutomationEnabled(id, enabled) as Promise<{ success: boolean; automation?: import('./types').Automation; error?: string }>
}

export async function resolveApproval(
  chatId: string,
  toolUseId: string,
  decision: 'allow' | 'allow_session' | 'deny',
  sessionScope: boolean = false
): Promise<{ success: boolean; error?: string }> {
  return ResolveApproval(chatId, toolUseId, decision, sessionScope) as Promise<{ success: boolean; error?: string }>
}

export interface PendingApproval {
  toolUseId: string
  toolName: string
  toolArgs: Record<string, unknown>
  reason: string
  permissionSource?: string
}

export async function getPendingApprovals(chatId: string): Promise<PendingApproval[]> {
  const result = await GetPendingApprovals(chatId)
  return (result || []) as PendingApproval[]
}

export async function getPlanContent(chatId: string): Promise<{ active: boolean; planFilePath?: string; planContent?: string; error?: string }> {
  return GetPlanContent(chatId) as Promise<{ active: boolean; planFilePath?: string; planContent?: string; error?: string }>
}

export async function resolvePlanApproval(chatId: string, toolUseId: string, decision: 'approve' | 'reject'): Promise<{ success: boolean; approved?: boolean; error?: string }> {
  return ResolvePlanApproval(chatId, toolUseId, decision) as Promise<{ success: boolean; approved?: boolean; error?: string }>
}

export async function resolveAskUser(
  chatId: string,
  toolUseId: string,
  answers: Record<string, string>
): Promise<{ success: boolean; error?: string }> {
  const answersJSON = JSON.stringify({ answers, annotations: {} })
  return ResolveAskUser(chatId, toolUseId, answersJSON) as Promise<{ success: boolean; error?: string }>
}

// ============================================================================
// Sub-agent swarm — list running sub-agents and message/shutdown them.
// ============================================================================

export async function listRunningSubAgents(): Promise<SubAgentInfo[]> {
  const raw = await ListRunningSubAgents()
  if (!Array.isArray(raw)) return []
  return raw.map((r) => ({
    id: r.id ?? '',
    agentType: r.agent_type ?? '',
    description: r.description ?? '',
    parentId: r.parent_id ?? '',
    parentAgentId: r.parent_agent_id || undefined,
    parentToolUseId: r.parent_tool_use_id || undefined,
  }))
}

export async function sendMessageToSubAgent(
  agentId: string,
  text: string
): Promise<{ success: boolean; messageId?: string; error?: string }> {
  return SendMessageToSubAgent(agentId, text) as Promise<{ success: boolean; messageId?: string; error?: string }>
}

export async function requestSubAgentShutdown(
  agentId: string,
  reason: string
): Promise<{ success: boolean; messageId?: string; error?: string }> {
  return RequestSubAgentShutdown(agentId, reason) as Promise<{ success: boolean; messageId?: string; error?: string }>
}

export async function readLocalFile(
  filePath: string
): Promise<{ success: boolean; content?: string; error?: string }> {
  return ReadLocalFile(filePath) as Promise<{ success: boolean; content?: string; error?: string }>
}

export async function readLocalFileAttachment(filePath: string): Promise<LocalFileAttachmentResponse> {
  return ReadLocalFileAttachment(filePath) as Promise<LocalFileAttachmentResponse>
}

export async function revealLocalFile(filePath: string): Promise<{ success: boolean; error?: string }> {
  return RevealLocalFile(filePath) as Promise<{ success: boolean; error?: string }>
}

export async function renameLocalFile(filePath: string, newName: string): Promise<{ success: boolean; path?: string; error?: string }> {
  return RenameLocalFile(filePath, newName) as Promise<{ success: boolean; path?: string; error?: string }>
}

export async function trashLocalFile(filePath: string): Promise<{ success: boolean; error?: string }> {
  return TrashLocalFile(filePath) as Promise<{ success: boolean; error?: string }>
}

export async function createLocalFile(filePath: string): Promise<{ success: boolean; error?: string }> {
  return CreateLocalFile(filePath) as Promise<{ success: boolean; error?: string }>
}

export async function createLocalDirectory(dirPath: string): Promise<{ success: boolean; error?: string }> {
  return CreateLocalDirectory(dirPath) as Promise<{ success: boolean; error?: string }>
}

// ============================================================================
// File History / Rewind
// ============================================================================

export type RewindMode = 'code' | 'conversation' | 'both'
export type RewindSkippedItem = { path: string; type?: string; reason?: string; message?: string }
export type RewindDiffLine = { type: 'context' | 'add' | 'delete'; oldLine?: number; newLine?: number; content: string }
export type RewindFileDiffStat = { path: string; fullPath?: string; type?: string; changeType?: string; insertions?: number; deletions?: number; binary?: boolean; skipped?: boolean; skipReason?: string; lines?: RewindDiffLine[]; truncated?: boolean }
export type RewindResult = { success?: boolean; restored?: number; deleted?: number; skipped?: RewindSkippedItem[]; conversationRewound?: boolean; transactionId?: string; rolledBack?: boolean; error?: string }
export type RewindDiffStats = { filesChanged?: RewindFileDiffStat[]; insertions?: number; deletions?: number; skipped?: RewindSkippedItem[]; error?: string }

const rewindDiffStatsCache = new Map<string, RewindDiffStats>()
const pendingRewindDiffStats = new Map<string, Promise<RewindDiffStats>>()
let rewindDiffStatsCacheGeneration = 0

export function rewindDiffStatsCacheKey(chatId?: string, messageId?: string): string | null {
  return chatId && messageId ? `${chatId}:${messageId}` : null
}

export async function rewind(chatId: string, messageId: string, mode: RewindMode): Promise<RewindResult> {
  return Rewind(chatId, messageId, mode) as Promise<RewindResult>
}

export async function getRewindDiffStats(chatId: string, messageId: string): Promise<RewindDiffStats> {
  const cacheKey = rewindDiffStatsCacheKey(chatId, messageId)
  const requestGeneration = rewindDiffStatsCacheGeneration
  if (cacheKey) {
    const cached = rewindDiffStatsCache.get(cacheKey)
    if (cached) return cached

    const pending = pendingRewindDiffStats.get(cacheKey)
    if (pending) return pending
  }

  const request = (GetRewindDiffStats(chatId, messageId) as Promise<RewindDiffStats>)
    .then((stats) => {
      if (cacheKey && requestGeneration === rewindDiffStatsCacheGeneration) {
        rewindDiffStatsCache.set(cacheKey, stats)
      }
      return stats
    })
    .catch((error) => {
      const failedStats = { error: error instanceof Error ? error.message : 'failed' }
      if (cacheKey && requestGeneration === rewindDiffStatsCacheGeneration) {
        rewindDiffStatsCache.set(cacheKey, failedStats)
      }
      return failedStats
    })
    .finally(() => {
      if (cacheKey) pendingRewindDiffStats.delete(cacheKey)
    })

  if (cacheKey) pendingRewindDiffStats.set(cacheKey, request)
  return request
}

export function getCachedRewindDiffStats(chatId?: string, messageId?: string): RewindDiffStats | undefined {
  const cacheKey = rewindDiffStatsCacheKey(chatId, messageId)
  return cacheKey ? rewindDiffStatsCache.get(cacheKey) : undefined
}

export function invalidateRewindDiffStatsCache(chatId?: string, messageId?: string): void {
  rewindDiffStatsCacheGeneration++
  if (!chatId) {
    rewindDiffStatsCache.clear()
    pendingRewindDiffStats.clear()
    return
  }

  const cacheKey = rewindDiffStatsCacheKey(chatId, messageId)
  if (cacheKey) {
    rewindDiffStatsCache.delete(cacheKey)
    pendingRewindDiffStats.delete(cacheKey)
    return
  }

  const prefix = `${chatId}:`
  for (const key of rewindDiffStatsCache.keys()) {
    if (key.startsWith(prefix)) rewindDiffStatsCache.delete(key)
  }
  for (const key of pendingRewindDiffStats.keys()) {
    if (key.startsWith(prefix)) pendingRewindDiffStats.delete(key)
  }
}

export async function prefetchRewindDiffStats(chatId: string, messageIds: string[]): Promise<void> {
  const uniqueMessageIds = Array.from(new Set(messageIds))
  await Promise.all(uniqueMessageIds.map((messageId) => getRewindDiffStats(chatId, messageId)))
}

// ============================================================================
// IM (Feishu) — "Connect Phone" settings
// ============================================================================

export interface IMConnectionStatus {
  state: string // 'connected' | 'connecting' | 'reconnecting' | 'disconnected' | 'error'
  detail: string
}

export type IMReadinessState = 'none' | 'unpaired' | 'ready' | 'connecting' | 'error'

export interface IMReadiness {
  state: IMReadinessState
  connectedCount: number
  pairedCount: number
  connectedChannel: string
  channelStates?: Record<string, IMReadinessState>
}

export interface IMConfig {
  enabled: boolean
  appId: string
  appSecretSet: boolean
  status?: IMConnectionStatus
}

export interface IMAllowlistPeer {
  channel: string
  accountId: string
  imUserId: string
  displayName: string
  addedAt: number
}

export async function getIMConfig(): Promise<IMConfig> {
  return GetIMConfig() as Promise<IMConfig>
}

export async function setFeishuConfig(
  enabled: boolean,
  appId: string,
  appSecret: string,
): Promise<{ success: boolean; error?: string }> {
  return SetFeishuConfig(enabled, appId, appSecret) as Promise<{ success: boolean; error?: string }>
}

// setFeishuEnabled flips only the enabled flag (leaving stored credentials
// untouched) and hot-reconnects, so the settings toggle takes effect immediately.
export async function setFeishuEnabled(enabled: boolean): Promise<{ success: boolean; error?: string }> {
  return SetFeishuEnabled(enabled) as Promise<{ success: boolean; error?: string }>
}

// unbindFeishu clears the Feishu channel entirely (disables it and drops the
// stored credentials) and disconnects.
export async function unbindFeishu(): Promise<{ success: boolean; error?: string }> {
  return UnbindFeishu() as Promise<{ success: boolean; error?: string }>
}

// ----------------------------------------------------------------------------
// WeChat (iLink / ClawBot) — QR-login channel
// ----------------------------------------------------------------------------

export interface WeChatConfig {
  enabled: boolean
  bound: boolean
  botId: string
  status?: IMConnectionStatus
}

export interface WeChatLoginStart {
  success: boolean
  qrcode?: string
  qrContent?: string // payload string to render into a QR image client-side
  error?: string
}

export interface WeChatLoginPoll {
  success: boolean
  status?: string // 'wait' | 'confirmed' | 'expired'
  botId?: string
  error?: string
}

export async function getWeChatConfig(): Promise<WeChatConfig> {
  return GetWeChatConfig() as Promise<WeChatConfig>
}

// startWeChatLogin requests a fresh login QR. The caller renders imageUrl and
// then polls pollWeChatLoginStatus(qrcode) until status is confirmed/expired.
export async function startWeChatLogin(): Promise<WeChatLoginStart> {
  return StartWeChatLogin() as Promise<WeChatLoginStart>
}

export async function pollWeChatLoginStatus(qrcode: string): Promise<WeChatLoginPoll> {
  return PollWeChatLoginStatus(qrcode) as Promise<WeChatLoginPoll>
}

// setWeChatEnabled flips only the enabled flag (leaving the stored bot token
// untouched) and hot-reconnects.
export async function setWeChatEnabled(enabled: boolean): Promise<{ success: boolean; error?: string }> {
  return SetWeChatEnabled(enabled) as Promise<{ success: boolean; error?: string }>
}

// unbindWeChat clears the WeChat channel entirely (disables it and drops the
// stored bot token) and disconnects.
export async function unbindWeChat(): Promise<{ success: boolean; error?: string }> {
  return UnbindWeChat() as Promise<{ success: boolean; error?: string }>
}

// ----------------------------------------------------------------------------
// Telegram — Bot API channel
// ----------------------------------------------------------------------------

export interface TelegramConfig {
  enabled: boolean
  bound: boolean
  botId: string
  username: string
  status?: IMConnectionStatus
}

export async function getTelegramConfig(): Promise<TelegramConfig> {
  return GetTelegramConfig() as Promise<TelegramConfig>
}

export async function setTelegramConfig(
  enabled: boolean,
  botToken: string,
): Promise<{ success: boolean; error?: string; username?: string; botId?: string }> {
  return SetTelegramConfig(enabled, botToken) as Promise<{ success: boolean; error?: string; username?: string; botId?: string }>
}

export async function setTelegramEnabled(enabled: boolean): Promise<{ success: boolean; error?: string }> {
  return SetTelegramEnabled(enabled) as Promise<{ success: boolean; error?: string }>
}

export async function unbindTelegram(): Promise<{ success: boolean; error?: string }> {
  return UnbindTelegram() as Promise<{ success: boolean; error?: string }>
}

export async function getIMStatus(): Promise<Record<string, IMConnectionStatus>> {
  return GetIMStatus() as Promise<Record<string, IMConnectionStatus>>
}

export async function listIMAllowlist(): Promise<IMAllowlistPeer[]> {
  return ListIMAllowlist() as Promise<IMAllowlistPeer[]>
}

export async function revokeIMPeer(
  channel: string,
  accountId: string,
  imUserId: string,
): Promise<{ success: boolean; error?: string }> {
  return RevokeIMPeer(channel, accountId, imUserId) as Promise<{ success: boolean; error?: string }>
}

export async function generateIMPairingCode(): Promise<string> {
  return GenerateIMPairingCode()
}

// getIMChatID returns the karsa chat id all IM input funnels into, or '' if no
// IM conversation has been established yet.
export async function getIMChatID(): Promise<string> {
  return GetIMChatID()
}

// ensureIMChat returns the single karsa chat all IM input funnels into, creating
// it if it does not yet exist. Used by the "手机操控" entry to focus that chat.
export async function ensureIMChat(): Promise<string> {
  return EnsureIMChat()
}

// getIMReadiness reports the effective phone-control state: no connected IM,
// connected but no paired user, or connected and ready to drive karsa.
export async function getIMReadiness(): Promise<IMReadiness> {
  return GetIMReadiness() as Promise<IMReadiness>
}

// imChannelBound is the legacy boolean form. It now means "ready", not merely
// "transport configured/connected".
export async function imChannelBound(): Promise<boolean> {
  try {
    return (await getIMReadiness()).state === 'ready'
  } catch {
    return IMChannelBound()
  }
}
