import { jsonSchema, streamText, tool } from "ai"
import { providerAdapterForRequest } from "./provider-adapters.mjs"

export async function streamChat({ res, provider, languageModel, model, request, trace }) {
  const capabilities = modelCapabilities(model)
  const { system, messages } = buildPrompt(request, capabilities)
  const tools = Object.fromEntries(
    (capabilities.tools ? request.tools ?? [] : []).map((item) => [
      item.name,
      tool({
        description: item.description ?? "",
        inputSchema: jsonSchema(item.input_schema ?? { type: "object", properties: {} }),
      }),
    ]),
  )
  const providerOptions = providerOptionsForRequest(provider, model, capabilities)
  const streamRequest = {
    model: languageModel,
    system,
    messages,
    tools: Object.keys(tools).length ? tools : undefined,
    providerOptions,
    maxOutputTokens: effectiveMaxOutputTokens(request.max_tokens, model),
    temperature: temperatureForRequest(request, capabilities, providerOptions),
    topP: request.top_p || undefined,
    topK: request.top_k || undefined,
    stopSequences: request.stop_sequences?.length ? request.stop_sequences : undefined,
    // Delegate retry to the Go StreamRetryer (DefaultMaxRetries=10) so retry
    // counts and backoff are controlled in one place. The SDK default of 2
    // surfaces as "Failed after 3 attempts" before the Go layer gets a chance.
    maxRetries: 0,
  }
  trace?.recordAIRequest(describeAIRequest(streamRequest))
  const result = streamText(streamRequest)
  const state = {
    toolNames: new Map(),
    currentTextID: undefined,
    currentReasoningID: undefined,
  }
  for await (const event of result.fullStream) {
    for (const normalized of normalizeEvent(event, state)) {
      trace?.recordEvent(normalized)
      writeNDJSON(res, normalized)
    }
  }
}

function describeAIRequest(request) {
  return {
    ...request,
    model: describeLanguageModel(request.model),
  }
}

function describeLanguageModel(model) {
  if (!model || typeof model !== "object") return model
  return {
    provider: model.provider,
    model_id: model.modelId,
    specification_version: model.specificationVersion,
  }
}

export function modelCapabilities(model) {
  const capabilities = model?.capabilities ?? {}
  const capabilityInput = capabilities.input ?? {}
  return {
    tools: capabilities.toolcall !== false,
    vision: Boolean(capabilityInput.image),
    reasoning: Boolean(capabilities.reasoning),
    temperature: capabilities.temperature !== false,
  }
}

// temperatureForRequest resolves the temperature to send, or undefined to omit
// it. Anthropic rejects temperature whenever extended thinking is active (the AI
// SDK warns and drops it), so we suppress it when the resolved provider options
// have anthropic thinking enabled — keeping the request clean and warning-free.
// Thinking explicitly disabled still allows temperature.
function temperatureForRequest(request, capabilities, providerOptions) {
  if (!capabilities.temperature) return undefined
  const value = request.temperature || undefined
  if (value === undefined) return undefined
  if (anthropicThinkingActive(providerOptions)) return undefined
  return value
}

function anthropicThinkingActive(providerOptions) {
  const thinking = providerOptions?.anthropic?.thinking
  if (!isPlainObject(thinking)) return false
  return thinking.type === "adaptive" || thinking.type === "enabled"
}

export function providerOptionsForRequest(provider, model, capabilities = modelCapabilities(model)) {
  const adapter = providerAdapterForRequest(provider, model)
  if (!adapter) return undefined
  const configured = configuredProviderOptions(adapter, provider, model, capabilities)
  const defaults = capabilities.reasoning ? defaultReasoningProviderOptions(adapter) : {}
  return emptyObjectAsUndefined(finalizeProviderOptionsForRequest(deepMerge(defaults, configured), configured))
}

function configuredProviderOptions(adapter, provider, model, capabilities) {
  const options = deepMerge(
    semanticAdapterOptions(provider?.options),
    semanticAdapterOptions(model?.options),
  )
  return providerOptionsFromAdapterOptions(adapter, options, capabilities)
}

function defaultReasoningProviderOptions(adapter) {
  if (adapter.id === "openai_chat_completions") {
    return { openaiCompatible: { reasoningEffort: "medium", textVerbosity: "medium" } }
  }
  if (adapter.id === "openai_responses") {
    return { openai: { reasoningEffort: "medium", reasoningSummary: "auto", textVerbosity: "medium" } }
  }
  if (adapter.id === "anthropic_messages") {
    return { anthropic: { thinking: { type: "adaptive", display: "summarized" }, effort: "high" } }
  }
  if (adapter.id === "google_gemini") {
    return { google: { thinkingConfig: { thinkingLevel: "medium", includeThoughts: true } } }
  }
  if (adapter.id === "openrouter_chat") {
    return { openrouter: { reasoning: { effort: "medium" } } }
  }
  return {}
}

function semanticAdapterOptions(options) {
  if (!isPlainObject(options)) return {}
  if (isPlainObject(options.adapter_options)) return options.adapter_options
  if (isPlainObject(options.adapterOptions)) return options.adapterOptions
  return {}
}

function providerOptionsFromAdapterOptions(adapter, options, capabilities) {
  if (!isPlainObject(options)) return {}
  switch (adapter.id) {
    case "openai_responses":
      return namedProviderOptions("openai", openAIOptions(options, capabilities, true))
    case "openai_chat_completions":
      return namedProviderOptions("openaiCompatible", openAIOptions(options, capabilities, false))
    case "anthropic_messages":
      return namedProviderOptions("anthropic", anthropicOptions(options, capabilities))
    case "google_gemini":
      return namedProviderOptions("google", googleOptions(options, capabilities))
    case "openrouter_chat":
      return namedProviderOptions("openrouter", openRouterOptions(options, capabilities))
    default:
      return {}
  }
}

function namedProviderOptions(name, options) {
  return Object.keys(options).length ? { [name]: options } : {}
}

function openAIOptions(options, capabilities, supportsSummary) {
  return pruneUndefined({
    reasoningEffort: capabilities.reasoning ? options.reasoning_effort : undefined,
    reasoningSummary: capabilities.reasoning && supportsSummary ? options.reasoning_summary : undefined,
    textVerbosity: options.text_verbosity,
  })
}

function anthropicOptions(options, capabilities) {
  if (!capabilities.reasoning) return {}
  const thinking = anthropicThinking(options)
  return pruneUndefined({
    thinking,
    effort: options.thinking_type === "enabled" ? undefined : options.effort,
  })
}

function anthropicThinking(options) {
  switch (options.thinking_type) {
    case "adaptive":
      return pruneUndefined({
        type: "adaptive",
        display: options.thinking_display,
      })
    case "enabled":
      return pruneUndefined({
        type: "enabled",
        budgetTokens: options.thinking_budget_tokens,
      })
    case "disabled":
      return { type: "disabled" }
    default:
      return undefined
  }
}

function googleOptions(options, capabilities) {
  if (!capabilities.reasoning) return {}
  const thinkingLevel = options.thinking_level
  const includeThoughts = typeof options.include_thoughts === "boolean" ? options.include_thoughts : undefined
  if (!thinkingLevel && includeThoughts === undefined) return {}
  return {
    thinkingConfig: pruneUndefined({
      thinkingLevel,
      includeThoughts,
    }),
  }
}

function openRouterOptions(options, capabilities) {
  if (!capabilities.reasoning || !options.reasoning_effort) return {}
  return { reasoning: { effort: options.reasoning_effort } }
}

function finalizeProviderOptionsForRequest(options, configured) {
  if (!isPlainObject(options)) return options
  const anthropic = options.anthropic
  const configuredAnthropic = configured?.anthropic
  const configuredThinkingType = isPlainObject(configuredAnthropic?.thinking)
    ? configuredAnthropic.thinking.type
    : undefined
  const configuredEffort = isPlainObject(configuredAnthropic)
    && Object.prototype.hasOwnProperty.call(configuredAnthropic, "effort")
  if (
    isPlainObject(anthropic)
    && (configuredThinkingType === "disabled" || configuredThinkingType === "enabled")
    && !configuredEffort
  ) {
    delete anthropic.effort
  }
  return options
}

function pruneUndefined(value) {
  return Object.fromEntries(
    Object.entries(value).filter(([, item]) => item !== undefined),
  )
}

function deepMerge(base, override) {
  const result = {}
  for (const source of arguments) {
    if (!isPlainObject(source)) continue
    for (const [key, value] of Object.entries(source ?? {})) {
      if (key === "thinking" && isPlainObject(value) && "type" in value) {
        result[key] = value
        continue
      }
      result[key] = isPlainObject(result[key]) && isPlainObject(value)
        ? deepMerge(result[key], value)
        : value
    }
  }
  return result
}

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value)
}

function emptyObjectAsUndefined(value) {
  return value && Object.keys(value).length ? value : undefined
}

function effectiveMaxOutputTokens(requested, model) {
  const limit = Number(model?.limit?.output || 0)
  const value = Number(requested || 0)
  if (limit > 0 && (value <= 0 || value > limit)) return limit
  return value > 0 ? value : undefined
}

export function buildPrompt(request, capabilities = modelCapabilities()) {
  const systemParts = []
  const messages = []
  if (request.system_prompt) {
    systemParts.push(request.system_prompt)
  }
  for (const msg of request.messages ?? []) {
    const parts = buildParts(msg, capabilities)
    const role = normalizeMessageRole(msg.role, parts)
    if (role === "system") {
      const content = textContent(parts, msg.content)
      if (typeof content === "string") {
        systemParts.push(content)
      }
      continue
    }
    if (!parts.length) continue
    const content = normalizeMessageContent(role, parts)
    if (!content || Array.isArray(content) && content.length === 0) continue
    messages.push({
      role,
      content,
    })
  }
  return {
    system: systemParts.length ? systemParts.join("\n\n") : undefined,
    messages,
  }
}

function normalizeRole(role) {
  if (role === "assistant") return "assistant"
  if (role === "system") return "system"
  if (role === "tool") return "tool"
  return "user"
}

function normalizeMessageRole(role, parts) {
  const normalized = normalizeRole(role)
  if (normalized === "user" && parts.length > 0 && parts.every((part) => part.type === "tool-result" || part.type === "tool-approval-response")) {
    return "tool"
  }
  return normalized
}

function normalizeMessageContent(role, parts) {
  switch (role) {
    case "assistant":
      return coalesceAssistantToolCalls(parts)
    case "tool":
      return parts.filter((part) => part.type === "tool-result" || part.type === "tool-approval-response")
    case "user": {
      const userParts = parts.filter((part) => part.type === "text" || part.type === "file" || part.type === "image")
      return userParts.length === 1 && userParts[0].type === "text" ? userParts[0].text : userParts
    }
    default:
      return textContent(parts)
  }
}

function textContent(parts, fallback = "") {
  const text = parts.filter((part) => part.type === "text" && part.text).map((part) => part.text).join("\n\n")
  return text || fallback || undefined
}

function coalesceAssistantToolCalls(parts) {
  const result = []
  const toolIndexes = new Map()
  for (const part of parts) {
    if (part.type !== "tool-call") {
      result.push(part)
      continue
    }
    if (!part.toolCallId || !part.toolName) continue
    const normalized = { ...part, input: part.input ?? {} }
    const existingIndex = toolIndexes.get(part.toolCallId)
    if (existingIndex === undefined) {
      toolIndexes.set(part.toolCallId, result.length)
      result.push(normalized)
      continue
    }
    result[existingIndex] = {
      ...result[existingIndex],
      ...normalized,
      input: Object.keys(normalized.input ?? {}).length ? normalized.input : result[existingIndex].input,
    }
  }
  return result
}

function buildParts(message, capabilities = modelCapabilities()) {
  if (!message.blocks?.length) {
    return message.content ? [{ type: "text", text: message.content }] : []
  }
  const parts = []
  for (const block of message.blocks) {
    switch (block.type) {
      case "text":
        if (block.text) parts.push({ type: "text", text: block.text })
        break
      case "image":
        if (block.data && capabilities.vision) {
          parts.push({
            type: "file",
            data: Buffer.from(block.data, "base64"),
            mediaType: block.mime_type || "image/png",
          })
        }
        break
      case "tool_use":
        if (!capabilities.tools) break
        parts.push({
          type: "tool-call",
          toolCallId: block.tool_id,
          toolName: block.tool_name,
          input: parseMaybeJSON(block.tool_input),
        })
        break
      case "tool_result":
        if (!capabilities.tools) {
          if (block.text) parts.push({ type: "text", text: block.text })
          break
        }
        if (!block.tool_use_id || !block.tool_name) {
          if (block.text) parts.push({ type: "text", text: block.text })
          break
        }
        parts.push({
          type: "tool-result",
          toolCallId: block.tool_use_id,
          toolName: block.tool_name,
          output: {
            type: block.is_error ? "error-text" : "text",
            value: block.text ?? "",
          },
        })
        break
      case "thinking":
        if (block.thinking && capabilities.reasoning) parts.push({ type: "text", text: block.thinking })
        break
    }
  }
  if (!parts.length && message.content) {
    parts.push({ type: "text", text: message.content })
  }
  return parts
}

function parseMaybeJSON(value) {
  if (!value) return {}
  if (typeof value === "object") return value
  try {
    return JSON.parse(value)
  } catch {
    return {}
  }
}

export function normalizeEvent(event, state) {
  switch (event.type) {
    case "text-start":
      state.currentTextID = event.id
      return []
    case "text-delta":
      return [{ type: "text_delta", text: event.text ?? event.delta ?? "" }]
    case "text-end":
      state.currentTextID = undefined
      return []
    case "reasoning-start":
      state.currentReasoningID = event.id
      return []
    case "reasoning-delta":
      return [{ type: "thinking_delta", text: event.text ?? event.delta ?? "" }]
    case "reasoning-end":
      state.currentReasoningID = undefined
      return []
    case "tool-input-start":
      state.toolNames.set(event.id, event.toolName)
      return [{ type: "tool_call_start", tool_id: event.id, tool_name: event.toolName }]
    case "tool-input-delta":
      return [{ type: "tool_call_delta", tool_id: event.id, tool_name: state.toolNames.get(event.id), tool_input: event.delta ?? "" }]
    case "tool-input-end":
      return []
    case "tool-call":
      state.toolNames.set(event.toolCallId, event.toolName)
      return [{
        type: "tool_call_end",
        tool_call_id: event.toolCallId,
        tool_call_name: event.toolName,
        tool_call_input: event.input ?? {},
      }]
    case "finish-step":
      return usageEvents(event.usage)
    case "finish":
      return [{
        type: "done",
        stop_reason: stopReason(event.finishReason),
        ...usageFields(event.totalUsage ?? event.usage),
      }]
    case "error":
      return [{ type: "error", error: formatStreamError(event.error) }]
    default:
      return []
  }
}

function formatStreamError(error) {
  if (!error) return "stream error"
  if (typeof error === "string") return error
  if (typeof error === "object") {
    // RetryError from the AI SDK wraps inner errors in an `errors` array.
    // The inner errors carry the statusCode we need for Go retry classification.
    // Unwrap to the last inner error so formatErrorDetail produces "HTTP <code>: ...".
    if (Array.isArray(error.errors) && error.errors.length > 0) {
      const inner = error.errors[error.errors.length - 1]
      const formatted = formatErrorDetail(inner)
      if (formatted) return formatted
    }
    const detail = error.error && typeof error.error === "object" ? error.error : error
    const formatted = formatErrorDetail(detail)
    if (formatted) return formatted
    try {
      return JSON.stringify(error)
    } catch {
      return "stream error"
    }
  }
  return String(error)
}

function formatErrorDetail(detail) {
  const responseBody = stringValue(detail.responseBody) || stringValue(detail.response?.body)
  const message = stringValue(detail.message)
  const statusCode = numberValue(detail.statusCode) ?? numberValue(detail.status)
  const statusText = stringValue(detail.statusText) || stringValue(detail.response?.statusText)
  const url = stringValue(detail.url) || stringValue(detail.request?.url)
  const cause = detail.cause && typeof detail.cause === "object" ? formatErrorDetail(detail.cause) : ""
  const parts = [
    statusCode ? `HTTP ${statusCode}` : "",
    statusText,
    stringValue(detail.type),
    stringValue(detail.code),
    message,
    stringValue(detail.param) ? `param: ${detail.param}` : "",
    url ? `url: ${url}` : "",
    responseBody ? `body: ${responseBody.slice(0, 1000)}` : "",
    cause ? `cause: ${cause}` : "",
  ].filter(Boolean)
  return parts.join(": ")
}

function stringValue(value) {
  return typeof value === "string" && value ? value : ""
}

function numberValue(value) {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined
}

function usageEvents(usage) {
  const fields = usageFields(usage)
  return fields.input_tokens || fields.output_tokens ? [{ type: "usage", ...fields }] : []
}

function usageFields(usage) {
  if (!usage) return {}
  return {
    input_tokens: usage.inputTokens ?? usage.promptTokens ?? 0,
    output_tokens: usage.outputTokens ?? usage.completionTokens ?? 0,
    cache_read_tokens: usage.cachedInputTokens ?? usage.inputTokenDetails?.cacheReadTokens ?? 0,
    cache_create_tokens: usage.inputTokenDetails?.cacheWriteTokens ?? 0,
  }
}

function stopReason(reason) {
  switch (reason) {
    case "tool-calls":
      return "tool_use"
    case "length":
      return "max_tokens"
    case "stop":
      return "end_turn"
    default:
      return reason || "end_turn"
  }
}

export function writeNDJSON(res, value) {
  res.write(`${JSON.stringify(value)}\n`)
}
