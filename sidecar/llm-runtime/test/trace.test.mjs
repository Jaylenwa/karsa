import assert from "node:assert/strict"
import fs from "node:fs/promises"
import os from "node:os"
import path from "node:path"
import test from "node:test"

import { createLLMTrace, redactTraceHeaders, redactTraceValue, traceEnabled } from "../src/trace.mjs"

test("trace disabled does not create a trace directory", async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), "karsa-trace-disabled-"))

  const trace = await createLLMTrace({
    request: { model: { provider_id: "openai", model_id: "gpt-5" } },
    env: { KARSA_LLM_TRACE: "", KARSA_LLM_TRACE_DIR: root },
  })

  assert.equal(trace, undefined)
  assert.deepEqual(await fs.readdir(root), [])
})

test("trace enabled creates per-request files and preserves prompt content", async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), "karsa-trace-enabled-"))
  const imageData = "a".repeat(16_384)
  const request = {
    model: { provider_id: "custom", model_id: "model/v1" },
    metadata: { request_id: "req-1" },
    messages: [
      {
        role: "user",
        blocks: [
          { type: "text", text: "keep this exact prompt" },
          { type: "image", mime_type: "image/png", data: imageData },
        ],
      },
    ],
    apiKey: "sk-secret",
  }

  const trace = await createLLMTrace({
    request,
    env: { KARSA_LLM_TRACE: "1", KARSA_LLM_TRACE_DIR: root },
  })
  await trace.updateMeta({
    provider: "custom",
    model: "model/v1",
    npm: "@ai-sdk/openai-compatible",
    endpoint: "https://example.test/v1",
    capabilities: { reasoning: true, toolcall: true, input: { image: true } },
  })
  trace.recordEvent({ type: "text_delta", text: "hello" })
  await trace.finish()
  await trace.flush()

  const dirs = await fs.readdir(root)
  assert.equal(dirs.length, 1)
  assert.match(dirs[0], /custom-model-v1-[a-z0-9]+$/)

  const dir = path.join(root, dirs[0])
  const meta = JSON.parse(await fs.readFile(path.join(dir, "meta.json"), "utf8"))
  assert.equal(meta.provider, "custom")
  assert.equal(meta.model, "model/v1")
  assert.equal(meta.request_id, "req-1")
  assert.equal(meta.status, "ok")

  const karsaRequest = JSON.parse(await fs.readFile(path.join(dir, "karsa-request.json"), "utf8"))
  assert.equal(karsaRequest.apiKey, "<redacted>")
  assert.equal(karsaRequest.messages[0].blocks[0].text, "keep this exact prompt")
  assert.equal(karsaRequest.messages[0].blocks[1].data, imageData)

  const events = await fs.readFile(path.join(dir, "events.jsonl"), "utf8")
  assert.equal(events.trim(), JSON.stringify({ type: "text_delta", text: "hello" }))
})

test("trace fetch wrapper captures provider request and raw streaming response", async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), "karsa-trace-fetch-"))
  const trace = await createLLMTrace({
    request: { model: { provider_id: "openai", model_id: "gpt-5" } },
    env: { KARSA_LLM_TRACE: "1", KARSA_LLM_TRACE_DIR: root },
  })
  const upstreamFetch = async (input, init) => {
    assert.equal(String(input), "https://example.test/v1/chat/completions")
    assert.equal(init.method, "POST")
    return new Response("data: {\"delta\":\"hi\"}\n\n", {
      status: 200,
      headers: {
        "content-type": "text/event-stream",
        "x-request-id": "provider-1",
      },
    })
  }

  const fetch = trace.wrapFetch(upstreamFetch)
  const response = await fetch("https://example.test/v1/chat/completions", {
    method: "POST",
    headers: {
      Authorization: "Bearer sk-secret",
      "x-api-key": "secret",
      "x-safe": "visible",
    },
    body: JSON.stringify({
      model: "gpt-5",
      max_tokens: 4096,
      messages: [{ role: "user", content: "do not truncate" }],
      api_key: "secret",
      nested: { access_token: "secret", safe: "visible" },
    }),
  })

  assert.equal(await response.text(), "data: {\"delta\":\"hi\"}\n\n")
  await trace.finish()
  await trace.flush()

  const [entry] = await fs.readdir(root)
  const dir = path.join(root, entry)
  const providerRequest = JSON.parse(await fs.readFile(path.join(dir, "provider-request.json"), "utf8"))
  assert.equal(providerRequest.url, "https://example.test/v1/chat/completions")
  assert.equal(providerRequest.headers.authorization, "<redacted>")
  assert.equal(providerRequest.headers["x-api-key"], "<redacted>")
  assert.equal(providerRequest.headers["x-safe"], "visible")
  assert.equal(providerRequest.body.api_key, "<redacted>")
  assert.equal(providerRequest.body.max_tokens, 4096)
  assert.equal(providerRequest.body.nested.access_token, "<redacted>")
  assert.equal(providerRequest.body.nested.safe, "visible")
  assert.equal(providerRequest.body.messages[0].content, "do not truncate")

  const raw = await fs.readFile(path.join(dir, "provider-response.raw"), "utf8")
  assert.equal(raw, "data: {\"delta\":\"hi\"}\n\n")

  const meta = JSON.parse(await fs.readFile(path.join(dir, "provider-response-meta.json"), "utf8"))
  assert.equal(meta.status, 200)
  assert.equal(meta.headers["x-request-id"], "provider-1")
})

test("trace fetch wrapper records provider fetch errors", async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), "karsa-trace-fetch-error-"))
  const trace = await createLLMTrace({
    request: { model: { provider_id: "openai", model_id: "gpt-5" } },
    env: { KARSA_LLM_TRACE: "true", KARSA_LLM_TRACE_DIR: root },
  })
  const fetch = trace.wrapFetch(async () => {
    throw new Error("network down")
  })

  await assert.rejects(() => fetch("https://example.test/v1/chat/completions", {
    method: "POST",
    headers: { Authorization: "Bearer sk-secret" },
    body: JSON.stringify({
      model: "gpt-5",
      messages: [{ role: "user", content: "log before network failure" }],
      api_key: "secret",
    }),
  }), /network down/)
  trace.recordEvent({ type: "error", error: "network down" })
  await trace.finish()
  await trace.flush()

  const [entry] = await fs.readdir(root)
  const dir = path.join(root, entry)
  const providerRequest = JSON.parse(await fs.readFile(path.join(dir, "provider-request.json"), "utf8"))
  assert.equal(providerRequest.url, "https://example.test/v1/chat/completions")
  assert.equal(providerRequest.headers.authorization, "<redacted>")
  assert.equal(providerRequest.body.api_key, "<redacted>")
  assert.equal(providerRequest.body.messages[0].content, "log before network failure")

  const meta = JSON.parse(await fs.readFile(path.join(dir, "provider-response-meta.json"), "utf8"))
  assert.equal(meta.error, "network down")

  const events = await fs.readFile(path.join(dir, "events.jsonl"), "utf8")
  assert.match(events, /network down/)
})

test("trace redaction only hides sensitive keys", () => {
  assert.equal(traceEnabled({ KARSA_LLM_TRACE: "on" }), true)
  assert.equal(traceEnabled({ KARSA_LLM_TRACE: "0" }), false)
  assert.deepEqual(redactTraceHeaders({
    authorization: "secret",
    "openai-api-key": "secret",
    "max-tokens": "4096",
    "x-safe": "visible",
  }), {
    authorization: "<redacted>",
    "openai-api-key": "<redacted>",
    "max-tokens": "4096",
    "x-safe": "visible",
  })
  assert.deepEqual(redactTraceValue({
    apiKey: "secret",
    max_tokens: 4096,
    prompt: "visible",
    nested: { client_secret: "secret", image: "base64" },
  }), {
    apiKey: "<redacted>",
    max_tokens: 4096,
    prompt: "visible",
    nested: { client_secret: "<redacted>", image: "base64" },
  })
})
