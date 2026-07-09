import { createRequire } from "node:module"
import { BUNDLED_PROVIDERS } from "./catalog.mjs"
import {
  PROVIDER_ADAPTERS,
  providerAdapterForRequest,
  providerPackageForRequest,
} from "./provider-adapters.mjs"

const require = createRequire(import.meta.url)

const factoryNames = {
  "@ai-sdk/amazon-bedrock": "createAmazonBedrock",
  "@ai-sdk/anthropic": "createAnthropic",
  "@ai-sdk/azure": "createAzure",
  "@ai-sdk/google": "createGoogleGenerativeAI",
  "@ai-sdk/google-vertex": "createVertex",
  "@ai-sdk/google-vertex/anthropic": "createVertexAnthropic",
  "@ai-sdk/openai": "createOpenAI",
  "@ai-sdk/openai-compatible": "createOpenAICompatible",
  "@openrouter/ai-sdk-provider": "createOpenRouter",
  "@ai-sdk/xai": "createXai",
  "@ai-sdk/mistral": "createMistral",
  "@ai-sdk/groq": "createGroq",
  "@ai-sdk/deepinfra": "createDeepInfra",
  "@ai-sdk/cerebras": "createCerebras",
  "@ai-sdk/cohere": "createCohere",
  "@ai-sdk/gateway": "createGateway",
  "@ai-sdk/togetherai": "createTogetherAI",
  "@ai-sdk/perplexity": "createPerplexity",
  "@ai-sdk/vercel": "createVercel",
  "@ai-sdk/alibaba": "createAlibaba",
  "gitlab-ai-provider": "createGitLab",
  "venice-ai-sdk-provider": "createVenice",
}

export function authStatus(provider, env = process.env) {
  if (provider?.oauth) return "oauth_unsupported"
  if (provider?.auth?.key) return "configured"
  if (provider?.auth?.env && env[provider.auth.env]) return "env"
  for (const key of provider?.env ?? []) {
    if (env[key]) return "env"
  }
  return "missing"
}

export async function resolveLanguageModel({ catalog, config, modelRef, trace }) {
  const { provider, model: resolvedModel } = resolveProviderModel({ catalog, config, modelRef })
  if (!provider) throw new Error(`unknown provider: ${modelRef.provider_id}`)
  if (!resolvedModel) throw new Error(`unknown model: ${modelRef.provider_id}/${modelRef.model_id}`)

  if (authStatus(provider) === "oauth_unsupported") {
    throw new Error(`${provider.name} requires OAuth; OAuth is not implemented in Karsa yet`)
  }

  const apiKey = resolveAPIKey(provider, resolvedModel)
  const adapter = providerAdapterForRequest(provider, resolvedModel)
  const npm = normalizeProviderPackage(providerPackageForRequest(provider, resolvedModel), adapter)
  const model = normalizeRuntimeModelForSDK(resolvedModel, adapter)
  const sdk = await createSDK(npm, adapter, provider, model, apiKey, trace)
  return {
    provider,
    model,
    adapter,
    languageModel: selectModel(sdk, provider, model, modelRef, adapter),
  }
}

export function normalizeProviderPackage(npm, adapter) {
  return npm || adapter?.npm || PROVIDER_ADAPTERS.openai_chat_completions.npm
}

function normalizeRuntimeModelForSDK(model, adapter) {
  if (!adapter) return model
  const apiURL = model.provider?.api ?? model.api?.url
  const baseURL = normalizeBaseURLForSDK(adapter, apiURL)
  if (!baseURL || baseURL === apiURL) return model

  return {
    ...model,
    provider: model.provider?.api ? { ...model.provider, api: baseURL } : model.provider,
    api: model.api?.url ? { ...model.api, url: baseURL } : model.api,
  }
}

export function resolveProviderModel({ catalog, config, modelRef }) {
  const catalogProvider = catalog?.[modelRef.provider_id]
  const customProvider = config?.custom?.[modelRef.provider_id]
  const configProvider = mergeProvider(
    config?.providers?.[modelRef.provider_id],
    customProvider,
  )
  const provider = customProvider
    ? markCustomProvider(mergeProvider(catalogProvider, configProvider))
    : mergeProvider(catalogProvider, configProvider)
  if (!provider) return { provider: undefined, model: undefined }
  const configModel = configProvider?.models?.[modelRef.model_id]
  const catalogModel = catalogProvider?.models?.[modelRef.model_id]
  const model = normalizeModel(mergeModel(catalogModel, configModel), modelRef)
  if (model && (customProvider?.models?.[modelRef.model_id] || provider.source === "custom")) {
    model.custom = true
  }
  return { provider, model }
}

function mergeProvider(provider, providerConfig) {
  if (!provider && !providerConfig) return undefined
  if (!provider) provider = {}
  if (!providerConfig) providerConfig = {}
  return {
    ...provider,
    ...providerConfig,
    id: provider.id ?? providerConfig.id,
    name: providerConfig.name ?? provider.name,
    env: providerConfig.env ?? provider.env ?? [],
    models: {
      ...(provider.models ?? {}),
      ...(providerConfig.models ?? {}),
    },
    options: {
      ...(provider.options ?? {}),
      ...(providerConfig.options ?? {}),
    },
    auth: providerConfig.auth ?? provider.auth ?? {},
  }
}

function markCustomProvider(provider) {
  if (!provider) return provider
  return {
    ...provider,
    source: "custom",
    models: Object.fromEntries(
      Object.entries(provider.models ?? {}).map(([id, model]) => [
        id,
        model ? { ...model, custom: true } : model,
      ]),
    ),
  }
}

export function normalizeModel(model, modelRef = {}) {
  if (!model) return undefined
  const provider = {
    ...(model.provider ?? {}),
  }
  if (model.api?.adapter_id && !provider.adapterId) provider.adapterId = model.api.adapter_id
  if (model.api?.adapterID && !provider.adapterId) provider.adapterId = model.api.adapterID
  if (model.api?.npm && !provider.npm) provider.npm = model.api.npm
  if (model.api?.url && !provider.api) provider.api = model.api.url
  if (model.api?.id && !provider.modelId) provider.modelId = model.api.id
  const capabilities = normalizeCapabilities(model)
  return {
    ...model,
    id: provider.modelId ?? model.api?.id ?? model.id ?? modelRef.model_id,
    provider,
    capabilities,
    modalities: model.modalities ?? modalitiesFromCapabilities(capabilities),
    limit: model.limit ?? {},
  }
}

function normalizeCapabilities(model) {
  const existing = model.capabilities ?? {}
  const input = mergeModalities(
    modalitiesObjectFromList(model.modalities?.input),
    existing.input,
    { text: true },
  )
  const output = mergeModalities(
    modalitiesObjectFromList(model.modalities?.output),
    existing.output,
    { text: true },
  )
  const interleaved = existing.interleaved ?? model.interleaved
  return {
    temperature: firstBoolean(existing.temperature, model.temperature) ?? true,
    reasoning: firstBoolean(existing.reasoning, model.reasoning) ?? false,
    attachment: firstBoolean(existing.attachment, model.attachment) ?? false,
    toolcall: firstBoolean(existing.toolcall, existing.tool_call, model.tool_call) ?? true,
    input,
    output,
    ...(interleaved === undefined ? {} : { interleaved }),
  }
}

function mergeModalities(raw, existing, fallback) {
  const merged = {
    ...(raw ?? {}),
    ...(existing ?? {}),
  }
  return Object.keys(merged).length ? merged : fallback
}

function modalitiesObjectFromList(values) {
  if (!Array.isArray(values)) return undefined
  return Object.fromEntries(values.map((value) => [value, true]))
}

function modalitiesFromCapabilities(capabilities) {
  if (!capabilities?.input && !capabilities?.output) return undefined
  const input = []
  const output = []
  for (const [name, enabled] of Object.entries(capabilities.input ?? {})) {
    if (enabled) input.push(name)
  }
  for (const [name, enabled] of Object.entries(capabilities.output ?? {})) {
    if (enabled) output.push(name)
  }
  return { input, output }
}

function mergeModel(catalogModel, configModel) {
  if (!catalogModel && !configModel) return undefined
  if (!catalogModel) return configModel
  if (!configModel) return catalogModel
  return {
    ...catalogModel,
    ...configModel,
    id: configModel.id ?? catalogModel.id,
    provider: {
      ...(catalogModel.provider ?? {}),
      ...(configModel.provider ?? {}),
    },
    capabilities: mergeCapabilities(catalogModel.capabilities, configModel.capabilities),
    modalities: {
      ...(catalogModel.modalities ?? {}),
      ...(configModel.modalities ?? {}),
    },
    limit: {
      ...(catalogModel.limit ?? {}),
      ...(configModel.limit ?? {}),
    },
    cost: {
      ...(catalogModel.cost ?? {}),
      ...(configModel.cost ?? {}),
    },
    options: {
      ...(catalogModel.options ?? {}),
      ...(configModel.options ?? {}),
    },
    headers: {
      ...(catalogModel.headers ?? {}),
      ...(configModel.headers ?? {}),
    },
  }
}

function mergeCapabilities(catalogCapabilities, configCapabilities) {
  if (!catalogCapabilities && !configCapabilities) return undefined
  return {
    ...(catalogCapabilities ?? {}),
    ...(configCapabilities ?? {}),
    input: {
      ...(catalogCapabilities?.input ?? {}),
      ...(configCapabilities?.input ?? {}),
    },
    output: {
      ...(catalogCapabilities?.output ?? {}),
      ...(configCapabilities?.output ?? {}),
    },
  }
}

function firstBoolean(...values) {
  for (const value of values) {
    if (typeof value === "boolean") return value
  }
  return undefined
}

function resolveAPIKey(provider, model) {
  if (model?.auth?.key) return model.auth.key
  if (model?.auth?.env && process.env[model.auth.env]) return process.env[model.auth.env]
  if (model?.custom) return undefined
  if (provider.auth?.key) return provider.auth.key
  if (provider.auth?.env && process.env[provider.auth.env]) return process.env[provider.auth.env]
  for (const key of provider.env ?? []) {
    if (process.env[key]) return process.env[key]
  }
  if (typeof provider.options?.apiKey === "string") return provider.options.apiKey
  return undefined
}

async function createSDK(npm, adapter, provider, model, apiKey, trace) {
  const opts = providerOptions(provider, model, apiKey, trace)
  const apiURL = model.provider?.api ?? model.api?.url ?? provider.api ?? provider.options?.baseURL ?? provider.options?.baseUrl
  const fullEndpointURL = customFullEndpointURL(provider, model, apiURL)
  if (adapter && fullEndpointURL) {
    const sdk = await createFullEndpointSDK(adapter, provider, opts, fullEndpointURL)
    if (sdk) return sdk
  }

  const moduleName = BUNDLED_PROVIDERS[npm] ?? npm
  const mod = await importPackage(moduleName)
  const factoryName = factoryNames[npm] ?? guessFactoryName(mod)
  const factory = mod[factoryName]
  if (typeof factory !== "function") {
    throw new Error(`provider package ${npm} does not export ${factoryName}`)
  }
  return factory(opts)
}

async function createFullEndpointSDK(adapter, provider, options, fullEndpointURL) {
  if (adapter.id === "anthropic_messages") {
    const { AnthropicMessagesLanguageModel } = await importPackage("@ai-sdk/anthropic/internal")
    const createModel = (modelID) => new AnthropicMessagesLanguageModel(modelID, {
      provider: `${provider.id ?? "custom"}.messages`,
      baseURL: fullEndpointURL,
      headers: () => customAnthropicHeaders(options),
      fetch: options.fetch,
      buildRequestUrl: () => fullEndpointURL,
      generateId: options.generateId,
      supportedUrls: () => ({
        "image/*": [/^https?:\/\/.*$/],
        "application/pdf": [/^https?:\/\/.*$/],
      }),
    })
    return sdkFromLanguageModelFactory(createModel)
  }

  if (adapter.id === "openai_chat_completions") {
    const { OpenAICompatibleChatLanguageModel } = await importPackage("@ai-sdk/openai-compatible")
    const createModel = (modelID) => new OpenAICompatibleChatLanguageModel(modelID, {
      provider: `${provider.id ?? options.name ?? "custom"}.chat`,
      url: () => fullEndpointURL,
      headers: () => customOpenAICompatibleHeaders(options),
      fetch: options.fetch,
      includeUsage: options.includeUsage,
      supportsStructuredOutputs: options.supportsStructuredOutputs,
      supportedUrls: options.supportedUrls,
      transformRequestBody: options.transformRequestBody,
      metadataExtractor: options.metadataExtractor,
      convertUsage: options.convertUsage,
    })
    return sdkFromLanguageModelFactory(createModel)
  }

  return undefined
}

function sdkFromLanguageModelFactory(createModel) {
  return {
    languageModel: createModel,
    chat: createModel,
    messages: createModel,
    model: createModel,
  }
}

function customAnthropicHeaders(options) {
  return stripUndefinedHeaders({
    "anthropic-version": "2023-06-01",
    ...(options.authToken
      ? { Authorization: `Bearer ${options.authToken}` }
      : { "x-api-key": options.apiKey }),
    ...(options.headers ?? {}),
  })
}

function customOpenAICompatibleHeaders(options) {
  return stripUndefinedHeaders({
    ...(options.apiKey ? { Authorization: `Bearer ${options.apiKey}` } : {}),
    ...(options.headers ?? {}),
  })
}

function stripUndefinedHeaders(headers) {
  return Object.fromEntries(
    Object.entries(headers).filter(([, value]) => value !== undefined && value !== null),
  )
}

async function importPackage(name) {
  try {
    return await import(name)
  } catch (err) {
    const resolved = require.resolve(name)
    return await import(resolved)
  }
}

function guessFactoryName(mod) {
  for (const key of Object.keys(mod)) {
    if (key.startsWith("create") && typeof mod[key] === "function") return key
  }
  return "default"
}

export function providerOptions(provider, model, apiKey, trace) {
  const options = {
    ...(provider.options ?? {}),
    ...(model.options ?? {}),
  }
  delete options.adapter_options
  delete options.adapterOptions
  delete options.adapter_id
  delete options.adapterID
  if (Object.keys(model.headers ?? {}).length) {
    options.headers = {
      ...(options.headers ?? {}),
      ...model.headers,
    }
  }
  if (apiKey) options.apiKey = apiKey
  const apiURL = model.provider?.api ?? model.api?.url ?? provider.api ?? provider.options?.baseURL ?? provider.options?.baseUrl
  const adapter = providerAdapterForRequest(provider, model)
  const fullEndpointURL = customFullEndpointURL(provider, model, apiURL)
  const baseURL = normalizeBaseURLForSDK(adapter, apiURL)
  let fetchIsTraced = false
  if (fullEndpointURL) {
    const upstreamFetch = trace?.wrapFetch ? trace.wrapFetch(options.fetch ?? globalThis.fetch) : options.fetch ?? globalThis.fetch
    fetchIsTraced = Boolean(trace?.wrapFetch)
    options.fetch = (input, init) => upstreamFetch(rewriteFetchInput(input, fullEndpointURL), init)
    if (adapter.id === "anthropic_messages") {
      options.buildRequestUrl = () => fullEndpointURL
      options.baseURL ??= fullEndpointURL
    } else {
      if (shouldUseBaseURL(adapter)) {
        options.baseURL ??= fullEndpointURL
      }
    }
  } else if (baseURL && shouldUseBaseURL(adapter)) {
    options.baseURL = baseURL
  }
  if (provider.id === "openrouter") {
    options.headers = {
      "HTTP-Referer": "https://karsa.local/",
      "X-Title": "Karsa",
      ...(options.headers ?? {}),
    }
  }
  if (provider.id === "anthropic") {
    options.headers = {
      "anthropic-beta": "interleaved-thinking-2025-05-14,fine-grained-tool-streaming-2025-05-14",
      ...(options.headers ?? {}),
    }
  }
  if (provider.id === "amazon-bedrock") {
    options.region ??= process.env.AWS_REGION ?? "us-east-1"
  }
  if (provider.id === "azure" && !options.resourceName && process.env.AZURE_RESOURCE_NAME) {
    options.resourceName = process.env.AZURE_RESOURCE_NAME
  }
  if (provider.id === "google-vertex") {
    options.project ??= process.env.GOOGLE_VERTEX_PROJECT ?? process.env.GOOGLE_CLOUD_PROJECT
    options.location ??= process.env.GOOGLE_VERTEX_LOCATION ?? process.env.GOOGLE_CLOUD_LOCATION ?? "us-central1"
  }
  if (trace?.wrapFetch && !fetchIsTraced) {
    options.fetch = trace.wrapFetch(options.fetch ?? globalThis.fetch)
  }
  return options
}

function rewriteFetchInput(input, url) {
  if (typeof Request !== "undefined" && input instanceof Request) {
    return new Request(url, input)
  }
  if (input && typeof input === "object" && "url" in input) {
    return new Request(url, input)
  }
  return url
}

function customFullEndpointURL(provider, model, apiURL) {
  if (!apiURL) return undefined
  const endpointMode = model.options?.endpointMode ?? provider.options?.endpointMode
  if (endpointMode === "base_url") return undefined
  if (endpointMode === "full_url") return apiURL
  return undefined
}

function normalizeBaseURLForSDK(adapter, apiURL) {
  if (!apiURL || !shouldUseBaseURL(adapter)) return apiURL
  const normalized = stripTrailingSlash(String(apiURL).trim())
  if (adapter.id !== "anthropic_messages") return stripKnownEndpointPath(adapter, normalized)

  const withoutMessages = stripKnownEndpointPath(adapter, normalized)
  if (anthropicURLHasVersion(withoutMessages)) return withoutMessages
  return `${withoutMessages}/v1`
}

function stripKnownEndpointPath(adapter, apiURL) {
  const suffixes = knownEndpointSuffixes(adapter)
  const lower = apiURL.toLowerCase()
  for (const suffix of suffixes) {
    if (lower.endsWith(suffix)) {
      return stripTrailingSlash(apiURL.slice(0, -suffix.length))
    }
  }
  return apiURL
}

function knownEndpointSuffixes(adapter) {
  if (adapter.id === "anthropic_messages") return ["/messages"]
  if (adapter.id === "openai_responses") return ["/chat/completions", "/responses"]
  if (adapter.id === "google_gemini") return ["/models/{model}:streamgeneratecontent?alt=sse", "/models/{model}:generatecontent"]
  return ["/chat/completions"]
}

function anthropicURLHasVersion(apiURL) {
  try {
    const { pathname } = new URL(apiURL)
    const lastSegment = pathname.split("/").filter(Boolean).at(-1) ?? ""
    return /^v\d+(?:\.\d+)?$/i.test(lastSegment)
  } catch {
    return /(?:^|\/)v\d+(?:\.\d+)?$/i.test(apiURL)
  }
}

function stripTrailingSlash(value) {
  return value.replace(/\/+$/, "")
}

function shouldUseBaseURL(adapter) {
  return adapter?.id === "openai_chat_completions" ||
    adapter?.id === "openai_responses" ||
    adapter?.id === "anthropic_messages" ||
    adapter?.id === "google_gemini" ||
    adapter?.id === "openrouter_chat"
}

function selectModel(sdk, provider, model, modelRef, adapter = providerAdapterForRequest(provider, model)) {
  const modelID = model.provider?.modelId ?? model.api?.id ?? model.id ?? modelRef.model_id
  if (provider.id === "openai" && sdk.responses) return sdk.responses(modelID)
  if (adapter?.id === "openai_responses" && sdk.responses) return sdk.responses(modelID)
  if (provider.id === "xai" && sdk.responses) return sdk.responses(modelID)
  if (provider.id === "azure") {
    if (sdk.responses) return sdk.responses(modelID)
    if (sdk.chat) return sdk.chat(modelID)
  }
  if (sdk.languageModel) return sdk.languageModel(modelID)
  if (sdk.chat) return sdk.chat(modelID)
  if (sdk.messages) return sdk.messages(modelID)
  if (sdk.model) return sdk.model(modelID)
  if (typeof sdk === "function") return sdk(modelID)
  throw new Error(`provider SDK cannot create model ${provider.id}/${modelID}`)
}
