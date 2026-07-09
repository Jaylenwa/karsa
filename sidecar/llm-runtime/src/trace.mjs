import crypto from "node:crypto"
import fs from "node:fs/promises"
import path from "node:path"

const redacted = "<redacted>"

export async function createLLMTrace({ request, env = process.env, stream = true } = {}) {
  if (!traceEnabled(env)) return undefined
  const startedAt = new Date()
  const traceId = crypto.randomUUID().slice(0, 8)
  const modelRef = request?.model ?? {}
  const root = env.KARSA_LLM_TRACE_DIR || path.join(process.cwd(), "logger", "llm-traces")
  const prefix = [
    timestampSegment(startedAt),
    safeSegment(modelRef.provider_id || "unknown"),
    safeSegment(modelRef.model_id || "unknown"),
    traceId,
  ].join("-")
  const dir = path.join(root, prefix)

  try {
    await fs.mkdir(dir, { recursive: true })
  } catch (err) {
    console.warn(`LLM trace disabled: failed to create trace dir: ${errorMessage(err)}`)
    return undefined
  }

  const trace = new LLMTrace({
    dir,
    traceId,
    startedAt,
    request,
    stream,
  })
  trace.writeJSON("meta.json", trace.meta)
  trace.writeJSON("karsa-request.json", redactValue(request ?? {}))
  return trace
}

export async function createTrace({ request, env = process.env, stream = true } = {}) {
  return createLLMTrace({ request, env, stream })
}

export function traceEnabled(env = process.env) {
  const value = String(env.KARSA_LLM_TRACE ?? "").trim().toLowerCase()
  return value === "1" || value === "true" || value === "yes" || value === "on"
}

export function redactTraceValue(value) {
  return redactValue(value)
}

export function redactTraceHeaders(headers) {
  return redactHeaders(headers)
}

class LLMTrace {
  constructor({ dir, traceId, startedAt, request, stream }) {
    this.dir = dir
    this.traceId = traceId
    this.startedAt = startedAt
    this.queue = Promise.resolve()
    this.pending = new Set()
    this.providerFetchCount = 0
    this.meta = pruneUndefined({
      trace_id: traceId,
      trace_dir: dir,
      started_at: startedAt.toISOString(),
      request_id: requestID(request),
      stream,
      status: "started",
      model_ref: request?.model,
    })
  }

  updateMeta(fields = {}) {
    this.meta = pruneUndefined({
      ...this.meta,
      ...fields,
    })
    return this.writeJSON("meta.json", this.meta)
  }

  finish(fields = {}) {
    const status = fields.status ?? (fields.error || this.meta.status === "error" ? "error" : "ok")
    return this.updateMeta({
      ...fields,
      status,
      finished_at: new Date().toISOString(),
      duration_ms: Date.now() - this.startedAt.getTime(),
    })
  }

  recordEvent(event) {
    if (event?.type === "error") {
      this.updateMeta({
        status: "error",
        error: event.error,
      })
    }
    return this.appendJSONL("events.jsonl", event)
  }

  recordAIRequest(request) {
    return this.writeJSON("ai-sdk-request.json", redactValue(request ?? {}))
  }

  wrapFetch(upstreamFetch = globalThis.fetch) {
    if (typeof upstreamFetch !== "function") return upstreamFetch
    return async (input, init) => {
      const index = ++this.providerFetchCount
      const started = Date.now()
      const requestFile = indexedFile(index, "provider-request.json")
      const rawFile = indexedFile(index, "provider-response.raw")
      const metaFile = indexedFile(index, "provider-response-meta.json")

      try {
        await this.writeJSON(requestFile, await describeProviderRequest(input, init))
      } catch (err) {
        await this.writeJSON(requestFile, { error: errorMessage(err) })
      }

      let response
      try {
        response = await upstreamFetch(input, init)
      } catch (err) {
        await this.writeText(rawFile, "")
        await this.writeJSON(metaFile, {
          duration_ms: Date.now() - started,
          error: errorMessage(err),
        })
        throw err
      }

      const headersAt = Date.now()
      const responseMeta = {
        status: response.status,
        status_text: response.statusText,
        ok: response.ok,
        headers: redactHeaders(response.headers),
        headers_ms: headersAt - started,
        ...(!response.ok ? { error: `HTTP ${response.status}${response.statusText ? ` ${response.statusText}` : ""}` } : {}),
      }

      let clone
      try {
        clone = response.clone()
      } catch (err) {
        this.writeJSON(metaFile, {
          ...responseMeta,
          duration_ms: Date.now() - started,
          error: `clone response: ${errorMessage(err)}`,
        })
        return response
      }

      const capture = clone.text()
        .then(async (raw) => {
          await this.writeText(rawFile, raw)
          await this.writeJSON(metaFile, {
            ...responseMeta,
            duration_ms: Date.now() - started,
          })
        })
        .catch(async (err) => {
          await this.writeJSON(metaFile, {
            ...responseMeta,
            duration_ms: Date.now() - started,
            error: errorMessage(err),
          })
        })
      this.track(capture)
      return response
    }
  }

  writeJSON(file, value) {
    return this.enqueue(() => fs.writeFile(
      path.join(this.dir, file),
      `${JSON.stringify(value, null, 2)}\n`,
    ))
  }

  writeText(file, value) {
    return this.enqueue(() => fs.writeFile(path.join(this.dir, file), value))
  }

  appendJSONL(file, value) {
    return this.enqueue(() => fs.appendFile(path.join(this.dir, file), `${JSON.stringify(value)}\n`))
  }

  enqueue(operation) {
    const run = this.queue.then(operation).catch((err) => {
      console.warn(`LLM trace write failed: ${errorMessage(err)}`)
    })
    this.queue = run.catch(() => {})
    return run
  }

  track(promise) {
    const tracked = Promise.resolve(promise)
      .catch((err) => {
        console.warn(`LLM trace capture failed: ${errorMessage(err)}`)
      })
      .finally(() => {
        this.pending.delete(tracked)
      })
    this.pending.add(tracked)
    return tracked
  }

  async flush() {
    while (this.pending.size > 0) {
      await Promise.all([...this.pending])
    }
    await this.queue
  }
}

async function describeProviderRequest(input, init) {
  const body = await requestBody(input, init)
  const url = requestURL(input)
  const method = requestMethod(input, init)
  const headers = redactHeaders(mergeHeaders(
    requestInputHeaders(input),
    init?.headers,
  ))
  return pruneUndefined({
    url,
    method,
    headers,
    body,
  })
}

function requestURL(input) {
  if (typeof input === "string") return input
  if (typeof URL !== "undefined" && input instanceof URL) return String(input)
  if (typeof Request !== "undefined" && input instanceof Request) return input.url
  if (input && typeof input === "object" && "url" in input) return String(input.url)
  return String(input)
}

function requestMethod(input, init) {
  return String(init?.method ?? input?.method ?? "GET").toUpperCase()
}

function requestInputHeaders(input) {
  if (typeof Request !== "undefined" && input instanceof Request) return input.headers
  if (input && typeof input === "object" && "headers" in input) return input.headers
  return undefined
}

async function requestBody(input, init) {
  if (init && "body" in init && init.body !== undefined && init.body !== null) {
    return bodyForLog(init.body)
  }
  if (typeof Request !== "undefined" && input instanceof Request && input.body !== null) {
    return bodyForLog(await input.clone().text())
  }
  if (input && typeof input === "object" && "body" in input && input.body !== undefined && input.body !== null) {
    return bodyForLog(input.body)
  }
  return undefined
}

async function bodyForLog(body) {
  if (typeof body === "string") return redactStringBody(body)
  if (body instanceof URLSearchParams) return redactURLSearchParams(body)
  if (typeof Blob !== "undefined" && body instanceof Blob) return redactStringBody(await body.text())
  if (typeof Buffer !== "undefined" && Buffer.isBuffer(body)) return redactStringBody(body.toString("utf8"))
  if (body instanceof ArrayBuffer) return redactStringBody(Buffer.from(body).toString("utf8"))
  if (ArrayBuffer.isView(body)) return redactStringBody(Buffer.from(body.buffer, body.byteOffset, body.byteLength).toString("utf8"))
  if (typeof FormData !== "undefined" && body instanceof FormData) return redactFormData(body)
  if (typeof ReadableStream !== "undefined" && body instanceof ReadableStream) {
    return "<stream body not captured>"
  }
  if (isPlainObject(body) || Array.isArray(body)) return redactValue(body)
  return String(body)
}

function redactStringBody(text) {
  const trimmed = text.trim()
  if (!trimmed) return text
  if (!(trimmed.startsWith("{") || trimmed.startsWith("["))) return text
  try {
    return redactValue(JSON.parse(text))
  } catch {
    return text
  }
}

function redactURLSearchParams(params) {
  const out = {}
  for (const [key, value] of params.entries()) {
    out[key] = isSensitiveKey(key) ? redacted : value
  }
  return out
}

function redactFormData(formData) {
  const out = {}
  for (const [key, value] of formData.entries()) {
    if (isSensitiveKey(key)) {
      out[key] = redacted
    } else if (typeof File !== "undefined" && value instanceof File) {
      out[key] = {
        name: value.name,
        type: value.type,
        size: value.size,
      }
    } else {
      out[key] = String(value)
    }
  }
  return out
}

function redactValue(value) {
  if (Array.isArray(value)) return value.map((item) => redactValue(item))
  if (!isPlainObject(value)) return value
  return Object.fromEntries(
    Object.entries(value).map(([key, child]) => [
      key,
      isSensitiveKey(key) ? redacted : redactValue(child),
    ]),
  )
}

function redactHeaders(headers) {
  return Object.fromEntries(
    Object.entries(headersObject(headers)).map(([key, value]) => [
      key,
      isSensitiveHeader(key) ? redacted : value,
    ]),
  )
}

function mergeHeaders(...headers) {
  return headers.reduce((merged, item) => ({
    ...merged,
    ...headersObject(item),
  }), {})
}

function headersObject(headers) {
  if (!headers) return {}
  try {
    const out = {}
    new Headers(headers).forEach((value, key) => {
      out[key] = value
    })
    return out
  } catch {
    if (isPlainObject(headers)) return headers
    return {}
  }
}

function isSensitiveHeader(key) {
  const normalized = normalizeKey(key)
  return normalized === "authorization" ||
    normalized === "xapikey" ||
    normalized === "apikey" ||
    normalized === "openaiapikey" ||
    normalized === "anthropicapikey" ||
    normalized.includes("secret") ||
    normalized.includes("password") ||
    isSensitiveTokenKey(normalized)
}

function isSensitiveKey(key) {
  const normalized = normalizeKey(key)
  return normalized.includes("apikey") ||
    normalized.includes("authorization") ||
    isSensitiveTokenKey(normalized) ||
    normalized.includes("secret") ||
    normalized.includes("password")
}

function isSensitiveTokenKey(normalized) {
  return normalized === "token" || normalized.endsWith("token")
}

function normalizeKey(key) {
  return String(key).toLowerCase().replace(/[_\-.]/g, "")
}

function requestID(request) {
  return request?.metadata?.request_id ??
    request?.metadata?.requestId ??
    request?.request_id ??
    request?.id
}

function timestampSegment(date) {
  return date.toISOString().replace(/[:.]/g, "-")
}

function safeSegment(value) {
  const safe = String(value)
    .trim()
    .replace(/[^a-zA-Z0-9._-]+/g, "-")
    .replace(/^-+|-+$/g, "")
  return safe || "unknown"
}

function indexedFile(index, file) {
  if (index === 1) return file
  const ext = path.extname(file)
  const base = ext ? file.slice(0, -ext.length) : file
  return `${base}-${index}${ext}`
}

function pruneUndefined(value) {
  return Object.fromEntries(
    Object.entries(value).filter(([, item]) => item !== undefined),
  )
}

function isPlainObject(value) {
  return value !== null && typeof value === "object" && Object.getPrototypeOf(value) === Object.prototype
}

function errorMessage(err) {
  if (err instanceof Error) return err.message
  if (err && typeof err === "object" && typeof err.message === "string") return err.message
  return String(err)
}
