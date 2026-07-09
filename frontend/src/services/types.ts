export interface ModelRefJSON {
  provider_id: string
  model_id: string
  variant?: string
}

export interface ModelModalitiesJSON {
  text: boolean
  audio: boolean
  image: boolean
  video: boolean
  pdf: boolean
}

export interface ModelCapabilitiesJSON {
  temperature: boolean
  reasoning: boolean
  attachment: boolean
  toolcall: boolean
  input: ModelModalitiesJSON
  output: ModelModalitiesJSON
  interleaved?: unknown
}

export interface ModelLimitJSON {
  context: number
  input?: number
  output: number
}

export interface ModelCostJSON {
  input: number
  output: number
  cache: {
    read: number
    write: number
  }
}

export interface ProviderAPIJSON {
  id: string
  url: string
  npm: string
  adapter_id?: string
}

export interface ProviderAuthJSON {
  type?: string
  key?: string
  env?: string
  metadata?: Record<string, unknown>
}

export interface ProviderModelJSON {
  id: string
  provider_id: string
  name: string
  family?: string
  custom?: boolean
  auth?: ProviderAuthJSON
  auth_status?: string
  auth_source?: string
  api: ProviderAPIJSON
  capabilities: ModelCapabilitiesJSON
  limit: ModelLimitJSON
  cost: ModelCostJSON
  status: string
  options?: Record<string, unknown>
  headers?: Record<string, string>
  release_date?: string
  variants?: Record<string, Record<string, unknown>>
}

export interface ProviderSpecJSON {
  id: string
  name: string
  source?: string
  env: string[]
  key?: string
  auth_status?: string
  auth_source?: string
  options?: Record<string, unknown>
  models: ProviderModelJSON[]
  oauth?: boolean
}

export interface ProvidersResponse {
  model?: ModelRefJSON
  providers: ProviderSpecJSON[]
}

export interface ProviderSecretResponse {
  provider_id: string
  model_id?: string
  key?: string
  env?: string
  has_key: boolean
}

export interface SetProviderAuthRequest {
  provider_id: string
  clear?: boolean
  type?: string
  key?: string
  env?: string
  options?: Record<string, unknown>
  metadata?: Record<string, unknown>
}

export interface UpsertCustomModelRequest {
  provider_id: string
  provider_name?: string
  previous_provider_id?: string
  previous_model_id?: string
  base_url?: string
  adapter_id?: string
  api_key?: string
  env?: string
  model: ProviderModelJSON
  adapter_options?: Record<string, unknown>
}

export interface UpsertCustomProviderRequest {
  provider_id: string
  provider_name: string
}

export interface DeleteCustomProviderRequest {
  provider_id: string
}

export interface DeleteCustomModelRequest {
  provider_id: string
  model_id: string
}

export interface Message {
  id: string
  type: 'user' | 'assistant' | 'system' | 'tool'
  content: string
  timestamp: string
  processingDurationMs?: number
  usage?: TokenUsage
  toolName?: string
  toolUseId?: string
  attachments?: MessageAttachment[]
  // Original input for skill commands - when a skill is expanded, this stores the original "/skill-name args"
  originalInput?: string
  // Streaming events for rendering - 按时间顺序排列
  streamBlocks?: StreamBlock[]
  // Backward compatibility fields
  thinkingBlocks?: ThinkingBlock[]
  toolCallBlocks?: ToolCallBlock[]
}

export interface CompactMarker {
  compactedAt?: string
  summarizedThroughMessageId?: string
  retainedFromMessageId: string
  originalTokens?: number
  compactedTokens?: number
}

export interface TokenUsage {
  input_tokens: number
  output_tokens: number
  cache_read_tokens: number
  cache_create_tokens: number
}

export type TodoStatus = 'pending' | 'in_progress' | 'completed' | 'cancelled'
export type TodoPriority = 'high' | 'medium' | 'low'

export interface TodoItem {
  content: string
  status: TodoStatus
  priority: TodoPriority
}

// SubAgentInfo describes a currently running sub-agent, surfaced in the swarm
// panel so the user can message or shut one down mid-flight.
export interface SubAgentInfo {
  id: string
  agentType: string
  description: string
  parentId: string
  parentAgentId?: string
  parentToolUseId?: string
}

export interface SubAgentTranscript {
  agentId: string
  parentChatId: string
  parentAgentId?: string
  parentToolUseId?: string
  agentType?: string
  description?: string
  status?: string
  startedAt?: string
  completedAt?: string
  messages: Message[]
}

export interface MessageAttachment {
  id: string
  kind: 'image' | 'file'
  name: string
  mimeType: string
  sizeBytes: number
  dataUrl?: string
  summary?: string
}

export interface ChatStreamAttachmentPayload {
  name: string
  mimeType: string
  size: number
  dataBase64: string
}

export interface ChatStreamRequest {
  text: string
  chatId?: string
  runId?: string
  model?: string
  permissionProfile?: string
  projectId?: string
  projectPath?: string
  startInPlanMode?: boolean
  attachments?: ChatStreamAttachmentPayload[]
  userMessageId?: string
  reuseAttachmentsFromMessageId?: string
  rewindBeforeMessageId?: string
  originIm?: boolean
}

export interface ThinkingBlock {
  id: string
  content: string
}

export interface ToolCallBlock {
  id: string
  name: string
  args: Record<string, unknown>
  status: 'pending' | 'completed' | 'cancelled'
  result?: string
  isError?: boolean
  metadata?: Record<string, unknown>
}

export interface ToolFileReference {
  path: string
  name: string
  action: 'read' | 'edited' | 'created' | 'matched' | 'written'
  sourceToolId?: string
  startLine?: number
  endLine?: number
}

export interface ThinkingStreamBlock {
  id: string
  type: 'thinking'
  content: string
}

export interface ToolCallStreamBlock extends ToolCallBlock {
  type: 'tool_call'
}

export interface ApprovalStreamBlock {
  id: string
  type: 'approval_request'
  toolName: string
  args: Record<string, unknown>
  reason: string
  status: 'pending' | 'approved' | 'denied'
  rulePattern?: string
  permissionSource?: string
}

export type AutoReviewStatus = 'reviewing' | 'allowed' | 'denied' | 'failed' | 'cancelled'

export interface AutoReviewStreamBlock {
  id: string
  type: 'auto_review_update'
  toolUseId?: string
  toolName: string
  args: Record<string, unknown>
  reason?: string
  status: AutoReviewStatus
  permissionSource?: string
}

export interface TextStreamBlock {
  id: string
  type: 'text'
  content: string
  textKind?: 'response' | 'thought'
}

export interface ContextCompactionStreamBlock {
  id: string
  type: 'context_compaction'
  content?: string
  status?: 'running' | 'completed'
}

export interface PlanEnterStreamBlock {
  id: string
  type: 'plan_enter'
  planFilePath: string
  content?: string
}

export interface PlanExitStreamBlock {
  id: string
  type: 'plan_exit'
  content?: string
}

export interface PlanContentUpdateStreamBlock {
  id: string
  type: 'plan_content_update'
  content: string
}

export interface PlanApprovalStreamBlock {
  id: string
  type: 'plan_approval_request'
  planFilePath?: string
  content?: string
  status: 'pending' | 'approved' | 'rejected' | 'cancelled'
}

export interface QuestionOption {
  label: string
  description: string
  preview?: string
}

export interface Question {
  question: string
  header: string
  options: QuestionOption[]
  multiSelect?: boolean
}

export interface AskUserStreamBlock {
  id: string
  type: 'ask_user'
  questions: Question[]
  status: 'pending' | 'answered'
  // Set when the question originated from a running sub-agent.
  agentId?: string
  answers?: Record<string, string>
}

export interface LLMRetryStreamBlock {
  id: string
  type: 'llm_retry'
  attempt?: number
  max?: number
  error?: string
  delayMs?: number
  status: 'retrying' | 'exhausted' | 'recovered'
}

export interface GuidanceAppliedStreamBlock {
  id: string
  type: 'guidance_applied'
  content?: string
}

export type StreamBlock = ThinkingStreamBlock | ToolCallStreamBlock | ApprovalStreamBlock | AutoReviewStreamBlock | TextStreamBlock | ContextCompactionStreamBlock | PlanEnterStreamBlock | PlanExitStreamBlock | PlanContentUpdateStreamBlock | PlanApprovalStreamBlock | AskUserStreamBlock | LLMRetryStreamBlock | GuidanceAppliedStreamBlock

export interface BackgroundCommandUpdate {
  bashId: string
  output?: string
  status?: string
  exited: boolean
  error?: string
  found: boolean
  metadata?: Record<string, unknown>
}

export interface StreamEvent {
  type: 'text_delta' | 'thought' | 'tool_call' | 'tool_update' | 'tool_result' | 'context_compaction' | 'done' | 'error' | 'chat_created' | 'aborted' | 'approval_request' | 'auto_review_update' | 'plan_enter' | 'plan_exit' | 'plan_content_update' | 'plan_approval_request' | 'ask_user' | 'todo_updated' | 'guidance_applied' | 'subagent_transcript_update' | 'llm_retry'
  content?: string
  error?: string
  chatId?: string
  runId?: string
  // Identifies the sub-agent that originated this event, when re-emitted
  // from a running sub-agent's interactive stream.
  agentId?: string
  // For correlation
  id?: string
  toolName?: string
  toolArgs?: Record<string, unknown>
  toolUseId?: string
  isError?: boolean
  metadata?: Record<string, unknown>
  // For abort events
  reason?: string
  // For approval_request events: the pattern that would be generated for "allow this session"
  rulePattern?: string
  permissionSource?: string
  // For auto_review_update events
  autoReviewStatus?: AutoReviewStatus
  // For plan events: the path to the plan file
  planFilePath?: string
  // For ask_user events: the questions to present
  questions?: Question[]
  // For todo_updated events: the complete current session todo list
  todos?: TodoItem[]
  // For llm_retry events: retry status for LLM calls
  retryAttempt?: number
  retryMax?: number
  retryError?: string
  retryDelayMs?: number
  retryStatus?: 'retrying' | 'exhausted' | 'recovered'
}

export interface ChatInfo {
  id: string
  title: string
  createdAt: string
  updatedAt: string
  sessionType?: string  // 'project' or 'chat'
  projectId?: string    // FK to project
  projectPath?: string  // user-selected folder for project sessions
  pinnedAt?: string
  archivedAt?: string
}

export interface ProjectInfo {
  id: string
  name: string
  path: string
  defaultModel?: string
  permissionProfile?: string
  gitUrl?: string
  defaultBranch?: string
  createdAt: string
  updatedAt: string
}

export interface AutomationRun {
  id: string
  automationId: string
  chatId?: string
  status: string
  startedAt: string
  finishedAt?: string
  error?: string
  skipReason?: string
}

export interface AutomationChatStartedEvent {
  automationId?: string
  chatId: string
  runId?: string
  title?: string
  text?: string
  userMessageId?: string
  projectId?: string
  projectPath?: string
  isNewChat?: boolean
  attachments?: MessageAttachment[]
}

export interface Automation {
  id: string
  title: string
  description?: string
  prompt: string
  cron: string
  timezone: string
  enabled: boolean
  chatId?: string
  projectId?: string
  projectPath?: string
  model?: string
  permissionProfile?: string
  template?: string
  createdAt: string
  updatedAt: string
  nextRunAt?: string
  lastRunAt?: string
  lastStatus?: string
  lastError?: string
  lastChatId?: string
  runningRunId?: string
  runCount: number
  failureCount: number
  missedCount: number
  skippedOverlapCount: number
  history?: AutomationRun[]
}

export interface AutomationsResponse {
  automations: Automation[]
  error?: string
}

export interface CreateAutomationRequest {
  title: string
  description?: string
  prompt: string
  cron: string
  timezone?: string
  enabled?: boolean
  projectId?: string
  projectPath?: string
  model?: string
  template?: string
}

export interface UpdateAutomationRequest {
  title?: string
  description?: string
  prompt?: string
  cron?: string
  timezone?: string
  enabled?: boolean
  projectId?: string
  projectPath?: string
  model?: string
  template?: string
}

export interface GlobalInstructionsResponse {
  success: boolean
  content?: string
  path?: string
  exists: boolean
  error?: string
}

export interface ProjectInstructionsResponse {
  success: boolean
  content?: string
  path?: string
  exists: boolean
  error?: string
}

export interface FileTreeEntry {
  name: string
  path: string
  relativePath: string
  isDir: boolean
  size: number
  modTime: string
}

export interface ListFilesResponse {
  success: boolean
  root?: string
  path?: string
  files?: FileTreeEntry[]
  error?: string
}

export interface FileTreeChangeEvent {
  rootType: 'project' | 'session'
  rootId: string
  relativeDir: string
  path: string
  op: string
}

export interface FilePreviewChangeEvent {
  path: string
  op: string
  exists: boolean
}

export interface LocalFileAttachmentResponse {
  success: boolean
  name?: string
  mimeType?: string
  size?: number
  dataBase64?: string
  error?: string
}

export interface ChatDetail {
  id: string
  title: string
  messages: Message[]
  compactMarker?: CompactMarker
  createdAt: string
  updatedAt: string
}

export interface SkillDefinition {
  name: string
  description: string
  when_to_use?: string
  argument_hint?: string
  loaded_from?: string
  content?: string
  enabled: boolean
}
