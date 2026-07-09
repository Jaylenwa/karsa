import assert from "node:assert/strict"
import test from "node:test"

import { normalizeModel, normalizeProviderPackage, providerOptions, resolveLanguageModel, resolveProviderModel } from "../src/provider.mjs"
import { buildPrompt, modelCapabilities, normalizeEvent, providerOptionsForRequest, streamChat } from "../src/stream.mjs"

async function readFetchJSON(input, init) {
  let body = init?.body
  if (body === undefined && typeof Request !== "undefined" && input instanceof Request) {
    body = await input.clone().text()
  }
  if (typeof body !== "string") {
    body = await new Response(body).text()
  }
  return JSON.parse(body)
}

test("buildPrompt converts Karsa tool results into AI SDK tool messages", () => {
  const { messages } = buildPrompt({
    messages: [
      { role: "user", content: "我想玩贪吃蛇，帮我实现一下" },
      {
        role: "assistant",
        blocks: [
          { type: "text", text: "我来帮你实现一个贪吃蛇游戏。" },
          {
            type: "tool_use",
            tool_id: "call_1",
            tool_name: "Bash",
            tool_input: { command: "ls -la" },
          },
        ],
      },
      {
        role: "user",
        blocks: [
          {
            type: "tool_result",
            tool_use_id: "call_1",
            tool_name: "Bash",
            text: "total 0",
            is_error: false,
          },
        ],
      },
    ],
  }, {
    tools: true,
    vision: false,
    reasoning: true,
    temperature: true,
  })

  assert.deepEqual(messages, [
    { role: "user", content: "我想玩贪吃蛇，帮我实现一下" },
    {
      role: "assistant",
      content: [
        { type: "text", text: "我来帮你实现一个贪吃蛇游戏。" },
        {
          type: "tool-call",
          toolCallId: "call_1",
          toolName: "Bash",
          input: { command: "ls -la" },
        },
      ],
    },
    {
      role: "tool",
      content: [
        {
          type: "tool-result",
          toolCallId: "call_1",
          toolName: "Bash",
          output: { type: "text", value: "total 0" },
        },
      ],
    },
  ])
})

test("buildPrompt coalesces duplicate streamed tool calls by id", () => {
  const { messages } = buildPrompt({
    messages: [
      {
        role: "assistant",
        blocks: [
          {
            type: "tool_use",
            tool_id: "call_1",
            tool_name: "Bash",
            tool_input: {},
          },
          {
            type: "tool_use",
            tool_id: "call_1",
            tool_name: "Bash",
            tool_input: { command: "ls -la" },
          },
        ],
      },
    ],
  }, {
    tools: true,
    vision: false,
    reasoning: true,
    temperature: true,
  })

  assert.deepEqual(messages, [
    {
      role: "assistant",
      content: [
        {
          type: "tool-call",
          toolCallId: "call_1",
          toolName: "Bash",
          input: { command: "ls -la" },
        },
      ],
    },
  ])
})

test("buildPrompt omits tools, images, and thinking when capabilities are disabled", () => {
  const { messages } = buildPrompt({
    messages: [
      {
        role: "assistant",
        blocks: [
          {
            type: "tool_use",
            tool_id: "call_1",
            tool_name: "Bash",
            tool_input: { command: "ls" },
          },
          { type: "thinking", thinking: "private" },
          { type: "text", text: "visible" },
        ],
      },
      {
        role: "user",
        blocks: [
          {
            type: "tool_result",
            tool_use_id: "call_1",
            tool_name: "Bash",
            text: "done",
            is_error: false,
          },
          {
            type: "image",
            data: Buffer.from("png").toString("base64"),
            mime_type: "image/png",
          },
        ],
      },
    ],
  }, {
    tools: false,
    vision: false,
    reasoning: false,
    temperature: true,
  })

  assert.deepEqual(messages, [
    {
      role: "assistant",
      content: [{ type: "text", text: "visible" }],
    },
    {
      role: "user",
      content: "done",
    },
  ])
})

test("buildPrompt includes image parts when vision is enabled", () => {
  const imageData = Buffer.from("png").toString("base64")
  const { messages } = buildPrompt({
    messages: [
      {
        role: "user",
        blocks: [
          {
            type: "image",
            data: imageData,
            mime_type: "image/png",
          },
        ],
      },
    ],
  }, {
    tools: false,
    vision: true,
    reasoning: false,
    temperature: true,
  })

  assert.equal(messages[0].role, "user")
  assert.equal(messages[0].content[0].type, "file")
  assert.equal(messages[0].content[0].mediaType, "image/png")
  assert.deepEqual(messages[0].content[0].data, Buffer.from("png"))
})

test("buildPrompt drops image parts when vision is disabled", () => {
  const imageData = Buffer.from("png").toString("base64")
  const { messages } = buildPrompt({
    messages: [
      {
        role: "user",
        blocks: [
          { type: "text", text: "look at this" },
          {
            type: "image",
            data: imageData,
            mime_type: "image/png",
          },
        ],
      },
    ],
  }, {
    tools: false,
    vision: false,
    reasoning: false,
    temperature: true,
  })

  assert.deepEqual(messages, [
    { role: "user", content: "look at this" },
  ])
})

test("providerOptionsForRequest omits reasoning defaults when reasoning is disabled", () => {
  assert.equal(providerOptionsForRequest(
    { id: "custom", options: { npm: "@ai-sdk/openai-compatible" } },
    {
      provider: { npm: "@ai-sdk/openai-compatible" },
      capabilities: { reasoning: false, input: { text: true }, toolcall: true },
    },
  ), undefined)
})

test("providerOptionsForRequest enables OpenAI-compatible reasoning", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "custom", options: { npm: "@ai-sdk/openai-compatible" } },
    {
      provider: { npm: "@ai-sdk/openai-compatible" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    openaiCompatible: { reasoningEffort: "medium", textVerbosity: "medium" },
  })
})

test("providerOptionsForRequest enables OpenAI reasoning summaries", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "openai", options: { npm: "@ai-sdk/openai" } },
    {
      provider: { npm: "@ai-sdk/openai" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    openai: { reasoningEffort: "medium", reasoningSummary: "auto", textVerbosity: "medium" },
  })
})

test("providerOptionsForRequest maps OpenAI Responses adapter options", () => {
  assert.deepEqual(providerOptionsForRequest(
    {
      id: "openai",
      options: {
        npm: "@ai-sdk/openai",
        adapter_options: {
          reasoning_effort: "high",
          reasoning_summary: "detailed",
          text_verbosity: "high",
        },
      },
    },
    {
      provider: { npm: "@ai-sdk/openai" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    openai: {
      reasoningEffort: "high",
      reasoningSummary: "detailed",
      textVerbosity: "high",
    },
  })
})

test("providerOptions strips OpenAI responses suffix from base URLs", () => {
  const options = providerOptions(
    { id: "openai", options: {} },
    {
      api: {
        url: "https://api.openai.com/v1/responses",
        npm: "@ai-sdk/openai",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://api.openai.com/v1")
})

test("providerOptionsForRequest maps OpenAI-compatible adapter options", () => {
  assert.deepEqual(providerOptionsForRequest(
    {
      id: "custom",
      options: { npm: "@ai-sdk/openai-compatible" },
    },
    {
      provider: { npm: "@ai-sdk/openai-compatible" },
      options: {
        adapter_options: {
          reasoning_effort: "high",
          reasoning_summary: "detailed",
          text_verbosity: "high",
        },
      },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    openaiCompatible: {
      reasoningEffort: "high",
      textVerbosity: "high",
    },
  })
})

test("providerOptionsForRequest enables Anthropic summarized thinking", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "anthropic", options: { npm: "@ai-sdk/anthropic" } },
    {
      provider: { npm: "@ai-sdk/anthropic" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    anthropic: { thinking: { type: "adaptive", display: "summarized" }, effort: "high" },
  })
})

test("providerOptionsForRequest maps Anthropic adapter options", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "anthropic", options: { npm: "@ai-sdk/anthropic" } },
    {
      provider: { npm: "@ai-sdk/anthropic" },
      options: {
        adapter_options: {
          thinking_type: "adaptive",
          thinking_display: "omitted",
          effort: "xhigh",
        },
      },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    anthropic: { thinking: { type: "adaptive", display: "omitted" }, effort: "xhigh" },
  })
})

test("providerOptionsForRequest maps Anthropic enabled thinking adapter options", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "anthropic", options: { npm: "@ai-sdk/anthropic" } },
    {
      provider: { npm: "@ai-sdk/anthropic" },
      options: {
        adapter_options: {
          thinking_type: "enabled",
          thinking_budget_tokens: 2048,
          thinking_display: "summarized",
        },
      },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    anthropic: { thinking: { type: "enabled", budgetTokens: 2048 } },
  })
})

test("providerOptionsForRequest lets Anthropic disabled thinking override defaults", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "anthropic", options: { npm: "@ai-sdk/anthropic" } },
    {
      provider: { npm: "@ai-sdk/anthropic" },
      options: {
        adapter_options: {
          thinking_type: "disabled",
          thinking_display: "summarized",
          thinking_budget_tokens: 2048,
        },
      },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    anthropic: { thinking: { type: "disabled" } },
  })
})

test("providerOptionsForRequest enables Google thinking", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "google", options: { npm: "@ai-sdk/google" } },
    {
      provider: { npm: "@ai-sdk/google" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    google: { thinkingConfig: { thinkingLevel: "medium", includeThoughts: true } },
  })
})

test("providerOptionsForRequest enables OpenRouter reasoning", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "openrouter", options: { npm: "@openrouter/ai-sdk-provider" } },
    {
      provider: { npm: "@openrouter/ai-sdk-provider" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    openrouter: { reasoning: { effort: "medium" } },
  })
})

test("providerOptionsForRequest leaves non-adapter providers untouched", () => {
  assert.equal(providerOptionsForRequest(
    { id: "groq", options: { npm: "@ai-sdk/groq" } },
    {
      provider: { npm: "@ai-sdk/groq" },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), undefined)
})

test("providerOptionsForRequest lets adapter options override defaults", () => {
  assert.deepEqual(providerOptionsForRequest(
    {
      id: "custom",
      options: {
        npm: "@ai-sdk/openai-compatible",
        adapter_options: {
          reasoning_effort: "high",
        },
      },
    },
    {
      provider: { npm: "@ai-sdk/openai-compatible" },
      options: {
        adapter_options: {
          text_verbosity: "low",
        },
      },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
    },
  ), {
    openaiCompatible: {
      reasoningEffort: "high",
      textVerbosity: "low",
    },
  })
})

test("providerOptionsForRequest forwards non-reasoning adapter text options when reasoning is disabled", () => {
  assert.deepEqual(providerOptionsForRequest(
    { id: "openai", options: { npm: "@ai-sdk/openai" } },
    {
      provider: { npm: "@ai-sdk/openai" },
      options: {
        adapter_options: {
          reasoning_effort: "high",
          reasoning_summary: "detailed",
          text_verbosity: "high",
        },
      },
      capabilities: { reasoning: false, input: { text: true }, toolcall: true },
    },
  ), {
    openai: {
      textVerbosity: "high",
    },
  })
})

test("streamChat records AI SDK request before provider execution", async () => {
  let aiRequest

  await assert.rejects(() => streamChat({
    res: { write: () => {} },
    provider: { id: "custom", options: { npm: "@ai-sdk/openai-compatible" } },
    languageModel: undefined,
    model: {
      provider: { npm: "@ai-sdk/openai-compatible" },
      options: { adapter_options: { reasoning_effort: "high", text_verbosity: "low" } },
      capabilities: { reasoning: true, input: { text: true }, toolcall: true },
      limit: { output: 32 },
    },
    request: {
      messages: [{ role: "user", content: "record me before failure" }],
      tools: [{
        name: "lookup",
        description: "Lookup",
        input_schema: { type: "object", properties: { q: { type: "string" } } },
      }],
      max_tokens: 10,
      temperature: 0.2,
    },
    trace: {
      recordAIRequest(value) {
        aiRequest = value
      },
      recordEvent() {},
    },
  }))

  assert.equal(aiRequest.messages[0].content, "record me before failure")
  assert.equal(aiRequest.providerOptions.openaiCompatible.reasoningEffort, "high")
  assert.equal(aiRequest.providerOptions.openaiCompatible.textVerbosity, "low")
  assert.equal(aiRequest.maxOutputTokens, 10)
  assert.equal(aiRequest.temperature, 0.2)
  assert.equal(aiRequest.tools.lookup.description, "Lookup")
  assert.deepEqual(aiRequest.tools.lookup.inputSchema.jsonSchema.properties.q, { type: "string" })
})

test("streamChat omits temperature when Anthropic thinking is active", async () => {
  let aiRequest

  await assert.rejects(() => streamChat({
    res: { write: () => {} },
    provider: { id: "anthropic", options: { npm: "@ai-sdk/anthropic" } },
    languageModel: undefined,
    model: {
      provider: { npm: "@ai-sdk/anthropic" },
      capabilities: { reasoning: true, temperature: true, input: { text: true }, toolcall: true },
    },
    request: {
      messages: [{ role: "user", content: "think hard" }],
      temperature: 0.7,
    },
    trace: {
      recordAIRequest(value) {
        aiRequest = value
      },
      recordEvent() {},
    },
  }))

  // Default reasoning options enable adaptive thinking, so temperature is dropped.
  assert.equal(aiRequest.providerOptions.anthropic.thinking.type, "adaptive")
  assert.equal(aiRequest.temperature, undefined)
})

test("streamChat keeps temperature when Anthropic thinking is disabled", async () => {
  let aiRequest

  await assert.rejects(() => streamChat({
    res: { write: () => {} },
    provider: { id: "anthropic", options: { npm: "@ai-sdk/anthropic" } },
    languageModel: undefined,
    model: {
      provider: { npm: "@ai-sdk/anthropic" },
      options: { adapter_options: { thinking_type: "disabled" } },
      capabilities: { reasoning: true, temperature: true, input: { text: true }, toolcall: true },
    },
    request: {
      messages: [{ role: "user", content: "no thinking" }],
      temperature: 0.7,
    },
    trace: {
      recordAIRequest(value) {
        aiRequest = value
      },
      recordEvent() {},
    },
  }))

  assert.equal(aiRequest.providerOptions.anthropic.thinking.type, "disabled")
  assert.equal(aiRequest.temperature, 0.7)
})

test("modelCapabilities reads Go catalog capabilities", () => {
  assert.deepEqual(modelCapabilities({
    capabilities: {
      toolcall: false,
      reasoning: true,
      temperature: false,
      input: { image: true },
    },
  }), {
    tools: false,
    vision: true,
    reasoning: true,
    temperature: false,
  })
})

test("normalizeModel converts raw models.dev fields into canonical capabilities", () => {
  const model = normalizeModel({
    tool_call: true,
    reasoning: true,
    temperature: false,
    modalities: { input: ["text", "image"] },
  })

  assert.deepEqual(model.capabilities, {
    reasoning: true,
    temperature: false,
    attachment: false,
    toolcall: true,
    input: { text: true, image: true },
    output: { text: true },
  })
  assert.deepEqual(modelCapabilities(model), {
    tools: true,
    vision: true,
    reasoning: true,
    temperature: false,
  })
})

test("resolveProviderModel deep-merges partial config models with catalog models", () => {
  const { model } = resolveProviderModel({
    catalog: {
      openai: {
        models: {
          "gpt-test": {
            id: "gpt-test",
            api: { id: "gpt-test", npm: "@ai-sdk/openai" },
            limit: { context: 128000, output: 4096 },
            capabilities: {
              toolcall: true,
              reasoning: false,
              temperature: true,
              input: { text: true, image: true },
              output: { text: true },
            },
          },
        },
      },
    },
    config: {
      providers: {
        openai: {
          models: {
            "gpt-test": {
              capabilities: {
                input: { pdf: true },
              },
              options: { reasoningEffort: "low" },
            },
          },
        },
      },
    },
    modelRef: { provider_id: "openai", model_id: "gpt-test" },
  })

  assert.equal(model.api.npm, "@ai-sdk/openai")
  assert.deepEqual(model.limit, { context: 128000, output: 4096 })
  assert.deepEqual(model.capabilities.input, { text: true, image: true, pdf: true })
  assert.deepEqual(model.options, { reasoningEffort: "low" })
})

test("resolveProviderModel reads custom providers from Go config", () => {
  const { provider, model } = resolveProviderModel({
    catalog: {},
    config: {
      custom: {
        xunfei: {
          id: "xunfei",
          name: "Xunfei",
          auth: {},
          options: {
            baseURL: "https://example.test/v1",
            npm: "@ai-sdk/openai-compatible",
          },
          models: {
            "astron-code-latest": {
              id: "astron-code-latest",
              auth: { type: "api", key: "secret" },
              api: {
                id: "astron-code-latest",
                url: "https://example.test/v1",
                npm: "@ai-sdk/openai-compatible",
              },
              capabilities: {
                toolcall: true,
                reasoning: false,
                temperature: true,
                input: { text: true },
                output: { text: true },
              },
            },
          },
        },
      },
    },
    modelRef: { provider_id: "xunfei", model_id: "astron-code-latest" },
  })

  assert.equal(provider.id, "xunfei")
  assert.equal(provider.source, "custom")
  assert.deepEqual(provider.auth, {})
  assert.equal(model.id, "astron-code-latest")
  assert.equal(model.custom, true)
  assert.equal(model.auth.key, "secret")
  assert.equal(model.api.npm, "@ai-sdk/openai-compatible")
})

test("resolveProviderModel preserves custom markers from saved Go providers", () => {
  const { provider, model } = resolveProviderModel({
    catalog: {
      custom: {
        id: "custom",
        source: "models.dev",
        models: {},
      },
    },
    config: {
      providers: {
        custom: {
          id: "custom",
          source: "custom",
          models: null,
          options: {
            baseURL: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic",
            npm: "@ai-sdk/anthropic",
          },
        },
      },
      custom: {
        custom: {
          id: "custom",
          source: "custom",
          models: {
            "astron-code-latest": {
              id: "astron-code-latest",
              provider_id: "custom",
              api: {
                id: "astron-code-latest",
                url: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic",
                npm: "@ai-sdk/anthropic",
              },
            },
          },
        },
      },
    },
    modelRef: { provider_id: "custom", model_id: "astron-code-latest" },
  })

  assert.equal(provider.source, "custom")
  assert.equal(model.custom, true)
})

test("normalizeProviderPackage preserves selected package for anthropic-looking URLs", () => {
  assert.equal(
    normalizeProviderPackage("@ai-sdk/openai-compatible", "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic"),
    "@ai-sdk/openai-compatible",
  )
})

test("providerOptions normalizes custom anthropic root URL before SDK suffixing", () => {
  const options = providerOptions(
    { id: "custom", source: "custom", options: {} },
    {
      custom: true,
      api: {
        url: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic",
        npm: "@ai-sdk/anthropic",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1")
  assert.equal(options.buildRequestUrl, undefined)
  assert.equal(options.fetch, undefined)
})

test("providerOptions preserves custom anthropic URL that already contains a version", () => {
  const options = providerOptions(
    { id: "custom", source: "custom", options: {} },
    {
      custom: true,
      api: {
        url: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1",
        npm: "@ai-sdk/anthropic",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1")
})

test("providerOptions strips known SDK suffix from custom anthropic full URL", () => {
  const options = providerOptions(
    { id: "custom", source: "custom", options: {} },
    {
      custom: true,
      api: {
        url: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1/messages",
        npm: "@ai-sdk/anthropic",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1")
})

test("providerOptions strips known SDK suffix from custom openai-compatible full URL", () => {
  const options = providerOptions(
    { id: "custom", source: "custom", options: {} },
    {
      custom: true,
      api: {
        url: "https://example.test/v1/chat/completions",
        npm: "@ai-sdk/openai-compatible",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://example.test/v1")
  assert.equal(options.fetch, undefined)
})

test("providerOptions uses custom openai-compatible URL as a base URL by default", () => {
  const options = providerOptions(
    { id: "custom", source: "custom", options: {} },
    {
      custom: true,
      api: {
        url: "https://example.test/v1",
        npm: "@ai-sdk/openai-compatible",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://example.test/v1")
  assert.equal(options.fetch, undefined)
})

test("providerOptions supports explicit full endpoint mode for custom openai-compatible URLs", async () => {
  let seenURL
  const options = providerOptions(
    { id: "custom", source: "custom", options: { fetch: async (url) => {
      seenURL = url
      return new Response("{}")
    } } },
    {
      custom: true,
      api: {
        url: "https://example.test/complete",
        npm: "@ai-sdk/openai-compatible",
      },
      options: { endpointMode: "full_url" },
    },
    "secret",
  )

  await options.fetch("https://example.test/complete/chat/completions", {})
  assert.equal(seenURL, "https://example.test/complete")
})

test("providerOptions trace wrapper observes rewritten full endpoint URLs", async () => {
  let seenURL
  let tracedURL
  const trace = {
    wrapFetch: (upstream) => async (input, init) => {
      tracedURL = String(input)
      return upstream(input, init)
    },
  }
  const options = providerOptions(
    { id: "custom", source: "custom", options: { fetch: async (url) => {
      seenURL = String(url)
      return new Response("{}")
    } } },
    {
      custom: true,
      api: {
        url: "https://example.test/complete",
        npm: "@ai-sdk/openai-compatible",
      },
      options: { endpointMode: "full_url" },
    },
    "secret",
    trace,
  )

  await options.fetch("https://example.test/complete/chat/completions", {})
  assert.equal(seenURL, "https://example.test/complete")
  assert.equal(tracedURL, "https://example.test/complete")
})

test("providerOptions installs trace fetch wrapper for base URL providers", async () => {
  let tracedURL
  const trace = {
    wrapFetch: (upstream) => async (input, init) => {
      tracedURL = String(input)
      return upstream(input, init)
    },
  }
  const options = providerOptions(
    { id: "custom", source: "custom", options: { fetch: async () => new Response("{}") } },
    {
      custom: true,
      api: {
        url: "https://example.test/v1",
        npm: "@ai-sdk/openai-compatible",
      },
      options: {},
    },
    "secret",
    trace,
  )

  await options.fetch("https://example.test/v1/chat/completions", {})
  assert.equal(tracedURL, "https://example.test/v1/chat/completions")
})

test("providerOptions treats custom openai-compatible version URL as a base URL", () => {
  const options = providerOptions(
    { id: "custom", source: "custom", options: {} },
    {
      custom: true,
      api: {
        url: "https://maas-coding-api.cn-huabei-1.xf-yun.com/v2",
        npm: "@ai-sdk/openai-compatible",
      },
      options: {},
    },
    "secret",
  )

  assert.equal(options.baseURL, "https://maas-coding-api.cn-huabei-1.xf-yun.com/v2")
  assert.equal(options.fetch, undefined)
})

test("resolveLanguageModel normalizes Anthropic root URL before SDK appends messages suffix", async () => {
  let seenURL
  const config = {
    custom: {
      custom: {
        id: "custom",
        name: "Custom",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url) => {
            seenURL = String(url)
            return new Response(JSON.stringify({ type: "error", error: { type: "not_found", message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
          baseURL: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic",
          npm: "@ai-sdk/anthropic",
        },
        models: {
          "astron-code-latest": {
            id: "astron-code-latest",
            auth: { type: "api", key: "secret" },
            api: {
              id: "astron-code-latest",
              url: "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic",
              npm: "@ai-sdk/anthropic",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "custom", model_id: "astron-code-latest" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
    }),
    (err) => {
      assert.equal(err.url, "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1/messages")
      return true
    },
  )
  assert.equal(seenURL, "https://maas-coding-api.cn-huabei-1.xf-yun.com/anthropic/v1/messages")
})

test("resolveLanguageModel sends Anthropic adaptive thinking and output effort", async () => {
  let seenURL
  let seenBody
  const config = {
    custom: {
      custom: {
        id: "custom",
        name: "Custom",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url, init) => {
            seenURL = String(url)
            seenBody = await readFetchJSON(url, init)
            return new Response(JSON.stringify({ type: "error", error: { type: "not_found", message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
          baseURL: "https://api.anthropic.com/v1",
          npm: "@ai-sdk/anthropic",
        },
        models: {
          "claude-opus-4-7": {
            id: "claude-opus-4-7",
            auth: { type: "api", key: "secret" },
            api: {
              id: "claude-opus-4-7",
              url: "https://api.anthropic.com/v1",
              npm: "@ai-sdk/anthropic",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "custom", model_id: "claude-opus-4-7" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 64,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
      providerOptions: {
        anthropic: {
          thinking: { type: "adaptive", display: "summarized" },
          effort: "high",
        },
      },
    }),
    (err) => {
      assert.equal(err.url, "https://api.anthropic.com/v1/messages")
      return true
    },
  )
  assert.equal(seenURL, "https://api.anthropic.com/v1/messages")
  assert.equal(seenBody.model, "claude-opus-4-7")
  assert.deepEqual(seenBody.thinking, { type: "adaptive", display: "summarized" })
  assert.deepEqual(seenBody.output_config, { effort: "high" })
  assert.equal(seenBody.max_tokens, 64)
})

test("resolveLanguageModel uses custom model auth for Anthropic requests", async () => {
  let seenKey
  const config = {
    custom: {
      ikun: {
        id: "ikun",
        name: "ikun",
        source: "custom",
        auth: {},
        options: {
          fetch: async (_url, init) => {
            seenKey = new Headers(init?.headers).get("x-api-key")
            return new Response(JSON.stringify({ type: "error", error: { type: "not_found", message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
        },
        models: {
          "claude-opus-4-6": {
            id: "claude-opus-4-6",
            provider_id: "ikun",
            custom: true,
            auth: { type: "api", key: "model-secret" },
            api: {
              id: "claude-opus-4-6",
              url: "https://www.ikun.life",
              npm: "@ai-sdk/anthropic",
              adapter_id: "anthropic_messages",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "ikun", model_id: "claude-opus-4-6" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 64,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
    }),
    (err) => {
      assert.equal(err.url, "https://www.ikun.life/v1/messages")
      return true
    },
  )
  assert.equal(seenKey, "model-secret")
})

test("resolveLanguageModel uses custom model auth for OpenAI Responses requests", async () => {
  let seenAuthorization
  let seenURL
  const config = {
    custom: {
      ikun: {
        id: "ikun",
        name: "ikun",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url, init) => {
            seenURL = String(url)
            seenAuthorization = new Headers(init?.headers).get("authorization")
            return new Response(JSON.stringify({ error: { message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
        },
        models: {
          "gpt-5.5": {
            id: "gpt-5.5",
            provider_id: "ikun",
            name: "gpt-5.5",
            custom: true,
            auth: { type: "api", key: "model-openai-secret" },
            api: {
              id: "gpt-5.5",
              url: "https://www.ikun.life",
              npm: "@ai-sdk/openai",
              adapter_id: "openai_responses",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "ikun", model_id: "gpt-5.5" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 64,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
    }),
    (err) => {
      assert.equal(err.url, "https://www.ikun.life/responses")
      return true
    },
  )
  assert.equal(seenURL, "https://www.ikun.life/responses")
  assert.equal(seenAuthorization, "Bearer model-openai-secret")
})

test("resolveLanguageModel lets OpenAI-compatible SDK append chat suffix by default", async () => {
  let seenURL
  let seenBody
  const config = {
    custom: {
      custom: {
        id: "custom",
        name: "Custom",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url, init) => {
            seenURL = String(url)
            seenBody = await readFetchJSON(url, init)
            return new Response(JSON.stringify({ error: { message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
          baseURL: "https://example.test/complete",
          npm: "@ai-sdk/openai-compatible",
        },
        models: {
          completion: {
            id: "completion",
            auth: { type: "api", key: "secret" },
            api: {
              id: "completion",
              url: "https://example.test/complete",
              npm: "@ai-sdk/openai-compatible",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "custom", model_id: "completion" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 10,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
      providerOptions: {
        openaiCompatible: {
          reasoningEffort: "medium",
          textVerbosity: "low",
        },
      },
    }),
    (err) => {
      assert.equal(err.url, "https://example.test/complete/chat/completions")
      return true
    },
  )
  assert.equal(seenURL, "https://example.test/complete/chat/completions")
  assert.equal(seenBody.model, "completion")
  assert.equal(seenBody.stream, true)
  assert.equal(seenBody.messages[0].role, "user")
  assert.equal(seenBody.messages[0].content, "hi")
  assert.equal(seenBody.max_tokens, 10)
  assert.equal(seenBody.reasoning_effort, "medium")
  assert.equal(seenBody.verbosity, "low")
  assert.equal("input" in seenBody, false)
  assert.equal("max_output_tokens" in seenBody, false)
  assert.equal("reasoning" in seenBody, false)
  assert.equal("text" in seenBody, false)
})

test("resolveLanguageModel sends OpenAI SDK providers to responses", async () => {
  let seenURL
  let seenBody
  const config = {
    custom: {
      custom: {
        id: "custom",
        name: "Custom",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url, init) => {
            seenURL = String(url)
            seenBody = await readFetchJSON(url, init)
            return new Response(JSON.stringify({ error: { message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
          baseURL: "https://example.test/v1",
          npm: "@ai-sdk/openai",
        },
        models: {
          "gpt-5.1": {
            id: "gpt-5.1",
            auth: { type: "api", key: "secret" },
            api: {
              id: "gpt-5.1",
              url: "https://example.test/v1",
              npm: "@ai-sdk/openai",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "custom", model_id: "gpt-5.1" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 10,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
      providerOptions: {
        openai: {
          reasoningEffort: "medium",
          reasoningSummary: "auto",
          textVerbosity: "low",
        },
      },
    }),
    (err) => {
      assert.equal(err.url, "https://example.test/v1/responses")
      return true
    },
  )
  assert.equal(seenURL, "https://example.test/v1/responses")
  assert.equal(seenBody.model, "gpt-5.1")
  assert.equal(seenBody.stream, true)
  assert.equal(seenBody.input[0].role, "user")
  assert.equal(seenBody.input[0].content[0].type, "input_text")
  assert.equal(seenBody.input[0].content[0].text, "hi")
  assert.equal(seenBody.max_output_tokens, 10)
  assert.deepEqual(seenBody.reasoning, { effort: "medium", summary: "auto" })
  assert.deepEqual(seenBody.text, { verbosity: "low" })
  assert.equal("messages" in seenBody, false)
  assert.equal("max_tokens" in seenBody, false)
  assert.equal("reasoning_effort" in seenBody, false)
  assert.equal("verbosity" in seenBody, false)
})

test("resolveLanguageModel sends Google requests to custom base URL with thinking config", async () => {
  let seenURL
  let seenBody
  const config = {
    custom: {
      custom: {
        id: "custom",
        name: "Custom",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url, init) => {
            seenURL = String(url)
            seenBody = await readFetchJSON(url, init)
            return new Response(JSON.stringify({ error: { message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
          baseURL: "https://google.example.test/v1beta",
          npm: "@ai-sdk/google",
        },
        models: {
          "gemini-3-pro": {
            id: "gemini-3-pro",
            auth: { type: "api", key: "secret" },
            api: {
              id: "gemini-3-pro",
              url: "https://google.example.test/v1beta",
              npm: "@ai-sdk/google",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "custom", model_id: "gemini-3-pro" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 10,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
      providerOptions: {
        google: {
          thinkingConfig: {
            thinkingLevel: "medium",
            includeThoughts: true,
          },
        },
      },
    }),
    (err) => {
      assert.equal(err.url, "https://google.example.test/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse")
      return true
    },
  )
  assert.equal(seenURL, "https://google.example.test/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse")
  assert.equal(seenBody.contents[0].role, "user")
  assert.equal(seenBody.contents[0].parts[0].text, "hi")
  assert.deepEqual(seenBody.generationConfig.thinkingConfig, {
    thinkingLevel: "medium",
    includeThoughts: true,
  })
})

test("resolveLanguageModel sends OpenRouter reasoning to chat completions", async () => {
  let seenURL
  let seenBody
  const config = {
    custom: {
      custom: {
        id: "custom",
        name: "Custom",
        source: "custom",
        auth: {},
        options: {
          fetch: async (url, init) => {
            seenURL = String(url)
            seenBody = await readFetchJSON(url, init)
            return new Response(JSON.stringify({ error: { message: "not found" } }), {
              status: 403,
              statusText: "Forbidden",
              headers: { "content-type": "application/json" },
            })
          },
          baseURL: "https://openrouter.example.test/api/v1",
          npm: "@openrouter/ai-sdk-provider",
        },
        models: {
          "anthropic/claude-sonnet-4.5": {
            id: "anthropic/claude-sonnet-4.5",
            auth: { type: "api", key: "secret" },
            api: {
              id: "anthropic/claude-sonnet-4.5",
              url: "https://openrouter.example.test/api/v1",
              npm: "@openrouter/ai-sdk-provider",
            },
            capabilities: { input: { text: true }, output: { text: true } },
          },
        },
      },
    },
  }

  const { languageModel } = await resolveLanguageModel({
    catalog: {},
    config,
    modelRef: { provider_id: "custom", model_id: "anthropic/claude-sonnet-4.5" },
  })

  await assert.rejects(
    () => languageModel.doStream({
      maxOutputTokens: 10,
      prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
      providerOptions: {
        openrouter: {
          reasoning: { effort: "medium" },
        },
      },
    }),
    (err) => {
      assert.equal(err.url, "https://openrouter.example.test/api/v1/chat/completions")
      return true
    },
  )
  assert.equal(seenURL, "https://openrouter.example.test/api/v1/chat/completions")
  assert.equal(seenBody.model, "anthropic/claude-sonnet-4.5")
  assert.equal(seenBody.messages[0].role, "user")
  assert.equal(seenBody.messages[0].content, "hi")
  assert.deepEqual(seenBody.reasoning, { effort: "medium" })
})

test("normalizeEvent preserves HTTP error details from Error instances", () => {
  const err = new Error("Forbidden")
  err.statusCode = 403
  err.responseBody = "{\"error\":\"invalid api key\"}"
  err.url = "https://example.test/v1/chat/completions"

  const [event] = normalizeEvent({ type: "error", error: err }, {})

  assert.equal(event.type, "error")
  assert.match(event.error, /HTTP 403/)
  assert.match(event.error, /Forbidden/)
  assert.match(event.error, /invalid api key/)
  assert.match(event.error, /chat\/completions/)
})
