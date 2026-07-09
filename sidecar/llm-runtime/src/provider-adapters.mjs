export const PROVIDER_ADAPTERS = {
  openai_chat_completions: {
    id: "openai_chat_completions",
    npm: "@ai-sdk/openai-compatible",
    providerOptionsName: "openaiCompatible",
    endpointPath: "/chat/completions",
    protocol: "openai-chat-completions",
    defaultBaseURL: "https://api.example.com/v1",
  },
  anthropic_messages: {
    id: "anthropic_messages",
    npm: "@ai-sdk/anthropic",
    providerOptionsName: "anthropic",
    endpointPath: "/messages",
    protocol: "anthropic-messages",
    defaultBaseURL: "https://api.anthropic.com/v1",
  },
  openai_responses: {
    id: "openai_responses",
    npm: "@ai-sdk/openai",
    providerOptionsName: "openai",
    endpointPath: "/responses",
    protocol: "openai-responses",
    defaultBaseURL: "https://api.openai.com/v1",
  },
  google_gemini: {
    id: "google_gemini",
    npm: "@ai-sdk/google",
    providerOptionsName: "google",
    endpointPath: "/models/{model}:streamGenerateContent?alt=sse",
    protocol: "google-generative-ai",
    defaultBaseURL: "https://generativelanguage.googleapis.com/v1beta",
  },
  openrouter_chat: {
    id: "openrouter_chat",
    npm: "@openrouter/ai-sdk-provider",
    providerOptionsName: "openrouter",
    endpointPath: "/chat/completions",
    protocol: "openrouter-chat-completions",
    defaultBaseURL: "https://openrouter.ai/api/v1",
  },
}

export function providerAdapterByID(id) {
  if (!id) return undefined
  return PROVIDER_ADAPTERS[id] ?? undefined
}

export function providerAdapterForRequest(provider, model) {
  return providerAdapterByID(providerAdapterIDForRequest(provider, model))
    ?? providerAdapterFromPackage(providerPackageForRequest(provider, model), provider?.id)
}

export function providerAdapterIDForRequest(provider, model) {
  return stringValue(model?.provider?.adapterId)
    ?? stringValue(model?.provider?.adapter_id)
    ?? stringValue(model?.api?.adapterId)
    ?? stringValue(model?.api?.adapter_id)
    ?? stringValue(provider?.adapterId)
    ?? stringValue(provider?.adapter_id)
    ?? stringValue(provider?.options?.adapterID)
    ?? stringValue(provider?.options?.adapter_id)
    ?? stringValue(model?.options?.adapterID)
    ?? stringValue(model?.options?.adapter_id)
}

export function providerPackageForRequest(provider, model) {
  return stringValue(model?.provider?.npm)
    ?? stringValue(model?.api?.npm)
    ?? stringValue(provider?.npm)
    ?? stringValue(provider?.options?.npm)
}

export function providerAdapterFromPackage(npm, providerID) {
  if (providerID === "openrouter") return PROVIDER_ADAPTERS.openrouter_chat
  if (providerID === "openai" && npm === "@ai-sdk/openai") return PROVIDER_ADAPTERS.openai_responses
  switch (npm) {
    case "@ai-sdk/openai-compatible":
      return PROVIDER_ADAPTERS.openai_chat_completions
    case "@ai-sdk/openai":
      return PROVIDER_ADAPTERS.openai_responses
    case "@ai-sdk/anthropic":
      return PROVIDER_ADAPTERS.anthropic_messages
    case "@ai-sdk/google":
      return PROVIDER_ADAPTERS.google_gemini
    case "@openrouter/ai-sdk-provider":
      return PROVIDER_ADAPTERS.openrouter_chat
    default:
      return undefined
  }
}

function stringValue(value) {
  return typeof value === "string" && value.trim() ? value.trim() : undefined
}
