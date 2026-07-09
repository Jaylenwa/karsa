import http from "node:http"
import fs from "node:fs/promises"
import { loadCatalog } from "./catalog.mjs"
import { authStatus, resolveLanguageModel } from "./provider.mjs"
import { createLLMTrace } from "./trace.mjs"

const host = process.env.KARSA_SIDECAR_HOST || "127.0.0.1"
const port = Number(process.env.KARSA_SIDECAR_PORT || 0)
const token = process.env.KARSA_SIDECAR_TOKEN || ""
const cachePath = process.env.KARSA_MODELS_CACHE
const configPath = process.env.KARSA_MODELS_CONFIG

let catalog

const server = http.createServer(async (req, res) => {
  try {
    if (!authorized(req)) return sendJSON(res, 401, { error: "unauthorized" })
    const url = new URL(req.url, `http://${req.headers.host}`)
    if (req.method === "GET" && url.pathname === "/health") {
      return sendJSON(res, 200, { ok: true })
    }
    if (req.method === "POST" && url.pathname === "/catalog/refresh") {
      const body = await readBody(req)
      catalog = await loadCatalog({ cachePath, force: Boolean(body.force) })
      return sendJSON(res, 200, { providers: catalog })
    }
    if (req.method === "GET" && url.pathname === "/providers") {
      catalog ??= await loadCatalog({ cachePath })
      const config = await loadConfig()
      const providers = Object.fromEntries(
        Object.entries(catalog).map(([id, provider]) => {
          const merged = { ...provider, ...(config.providers?.[id] ?? {}) }
          return [id, { ...provider, auth_status: authStatus(merged) }]
        }),
      )
      return sendJSON(res, 200, { providers })
    }
    if (req.method === "POST" && url.pathname === "/chat/stream") {
      const body = await readBody(req)
      const trace = await createLLMTrace({ request: body, stream: true })
      try {
        catalog ??= await loadCatalog({ cachePath })
        const config = await loadConfig()
        const { provider, adapter, languageModel, model } = await resolveLanguageModel({ catalog, config, modelRef: body.model, trace })
        trace?.updateMeta({
          provider: provider?.id,
          provider_name: provider?.name,
          model: model?.id,
          adapter: adapter?.id,
          protocol: adapter?.protocol,
          npm: adapter?.npm ?? model?.provider?.npm ?? model?.api?.npm ?? provider?.npm ?? provider?.options?.npm,
          endpoint: model?.provider?.api ?? model?.api?.url ?? provider?.api ?? provider?.options?.baseURL ?? provider?.options?.baseUrl,
          capabilities: model?.capabilities,
        })
        const { streamChat } = await import("./stream.mjs")
        res.writeHead(200, {
          "Content-Type": "application/x-ndjson",
          "Cache-Control": "no-cache, no-transform",
          Connection: "keep-alive",
        })
        await streamChat({ res, provider, languageModel, model, request: body, trace })
        await trace?.finish()
      } catch (err) {
        const event = { type: "error", error: errorMessage(err) }
        trace?.recordEvent(event)
        if (!res.headersSent) {
          res.writeHead(200, {
            "Content-Type": "application/x-ndjson",
            "Cache-Control": "no-cache, no-transform",
            Connection: "keep-alive",
          })
        }
        writeNDJSON(res, event)
        await trace?.finish({ error: event.error })
      } finally {
        await trace?.flush()
        res.end()
      }
      return
    }
    if (req.method === "POST" && url.pathname === "/test/model") {
      const body = await readBody(req)
      catalog ??= await loadCatalog({ cachePath })
      const config = await loadConfig()
      const { provider, languageModel, model } = await resolveLanguageModel({ catalog, config, modelRef: body.model })
      const { streamChat } = await import("./stream.mjs")
      res.writeHead(200, { "Content-Type": "application/x-ndjson" })
      await streamChat({
        res,
        provider,
        languageModel,
        model,
        request: {
          model: body.model,
          messages: [{ role: "user", content: "Reply with exactly: OK" }],
          max_tokens: 32,
        },
      })
      res.end()
      return
    }
    return sendJSON(res, 404, { error: "not found" })
  } catch (err) {
    return sendJSON(res, 500, { error: errorMessage(err) })
  }
})

server.listen(port, host, () => {
  const addr = server.address()
  console.log(`karsa llm sidecar listening on ${addr.address}:${addr.port}`)
})

function authorized(req) {
  if (!token) return true
  return req.headers.authorization === `Bearer ${token}`
}

async function readBody(req) {
  const chunks = []
  for await (const chunk of req) chunks.push(chunk)
  if (!chunks.length) return {}
  const text = Buffer.concat(chunks).toString("utf8")
  return text ? JSON.parse(text) : {}
}

async function loadConfig() {
  if (!configPath) return {}
  try {
    return JSON.parse(await fs.readFile(configPath, "utf8"))
  } catch {
    return {}
  }
}

function sendJSON(res, status, value) {
  res.writeHead(status, { "Content-Type": "application/json" })
  res.end(JSON.stringify(value))
}

function writeNDJSON(res, value) {
  res.write(`${JSON.stringify(value)}\n`)
}

function errorMessage(err) {
  if (err instanceof Error) return err.message
  if (err && typeof err === "object") {
    if (typeof err.message === "string") return err.message
    try {
      return JSON.stringify(err)
    } catch {
      return "sidecar error"
    }
  }
  return String(err)
}
