import fs from "node:fs/promises"
import path from "node:path"

const MODELS_URL = process.env.KARSA_MODELS_URL || "https://models.dev/api.json"

export const BUNDLED_PROVIDERS = {
  "@ai-sdk/amazon-bedrock": "@ai-sdk/amazon-bedrock",
  "@ai-sdk/anthropic": "@ai-sdk/anthropic",
  "@ai-sdk/azure": "@ai-sdk/azure",
  "@ai-sdk/google": "@ai-sdk/google",
  "@ai-sdk/google-vertex": "@ai-sdk/google-vertex",
  "@ai-sdk/google-vertex/anthropic": "@ai-sdk/google-vertex/anthropic",
  "@ai-sdk/openai": "@ai-sdk/openai",
  "@ai-sdk/openai-compatible": "@ai-sdk/openai-compatible",
  "@openrouter/ai-sdk-provider": "@openrouter/ai-sdk-provider",
  "@ai-sdk/xai": "@ai-sdk/xai",
  "@ai-sdk/mistral": "@ai-sdk/mistral",
  "@ai-sdk/groq": "@ai-sdk/groq",
  "@ai-sdk/deepinfra": "@ai-sdk/deepinfra",
  "@ai-sdk/cerebras": "@ai-sdk/cerebras",
  "@ai-sdk/cohere": "@ai-sdk/cohere",
  "@ai-sdk/gateway": "@ai-sdk/gateway",
  "@ai-sdk/togetherai": "@ai-sdk/togetherai",
  "@ai-sdk/perplexity": "@ai-sdk/perplexity",
  "@ai-sdk/vercel": "@ai-sdk/vercel",
  "@ai-sdk/alibaba": "@ai-sdk/alibaba",
  "gitlab-ai-provider": "gitlab-ai-provider",
  "venice-ai-sdk-provider": "venice-ai-sdk-provider",
}

export async function loadCatalog({ cachePath, force = false } = {}) {
  if (!force) {
    const cached = await readJSON(cachePath)
    if (cached) return cached
  }
  try {
    const res = await fetch(MODELS_URL, {
      headers: {
        "User-Agent": "karsa/llm-runtime",
      },
      signal: AbortSignal.timeout(10_000),
    })
    if (!res.ok) throw new Error(`models.dev returned ${res.status}`)
    const data = await res.json()
    await writeJSON(cachePath, data)
    return data
  } catch (err) {
    const cached = await readJSON(cachePath)
    if (cached) return cached
    throw err
  }
}

async function readJSON(file) {
  if (!file) return undefined
  try {
    return JSON.parse(await fs.readFile(file, "utf8"))
  } catch {
    return undefined
  }
}

async function writeJSON(file, data) {
  if (!file) return
  await fs.mkdir(path.dirname(file), { recursive: true })
  await fs.writeFile(file, JSON.stringify(data, null, 2))
}
