import type { ToolCallStreamBlock, ToolFileReference } from '@/services/types'
import { pathBasename } from './pathDisplay'

function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.trim().length > 0
}

function positiveInteger(value: unknown): number | undefined {
  const numeric = typeof value === 'number'
    ? value
    : typeof value === 'string'
      ? Number(value)
      : NaN
  if (!Number.isFinite(numeric)) return undefined
  const integer = Math.floor(numeric)
  return integer > 0 ? integer : undefined
}

function parseResult(result?: string): Record<string, unknown> {
  if (!result) return {}
  try {
    const parsed = JSON.parse(result)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? parsed as Record<string, unknown>
      : {}
  } catch {
    return {}
  }
}

function getPathFromArgs(args: Record<string, unknown>): string | undefined {
  const candidate = args.file_path || args.filePath || args.path
  return isNonEmptyString(candidate) ? candidate : undefined
}

function getReadLineRange(args: Record<string, unknown>, result: Record<string, unknown>) {
  const resultStart = positiveInteger(result.start_line)
  const resultEnd = positiveInteger(result.end_line)
  if (resultStart && resultEnd && resultEnd >= resultStart) {
    return { startLine: resultStart, endLine: resultEnd }
  }

  const offset = positiveInteger(args.offset)
  const limit = positiveInteger(args.limit)
  if (offset && limit) {
    return { startLine: offset, endLine: offset + limit - 1 }
  }

  return undefined
}

function resolveSearchPath(file: string, args: Record<string, unknown>, result: Record<string, unknown>): string {
  if (file.startsWith('/') || file.startsWith('~')) return file

  const base = result.path || args.path
  if (!isNonEmptyString(base) || base === '.') return file
  return `${base.replace(/\/+$/, '')}/${file.replace(/^\/+/, '')}`
}

function uniqueReferences(refs: ToolFileReference[]): ToolFileReference[] {
  const seen = new Set<string>()
  return refs.filter((ref) => {
    const key = `${ref.action}:${ref.path}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
}

export function getToolFileReferences(tool: ToolCallStreamBlock): ToolFileReference[] {
  const args = tool.args || {}
  const result = parseResult(tool.result)
  const directPath = getPathFromArgs(args) || (isNonEmptyString(result.file_path) ? result.file_path : undefined)

  if (tool.name === 'Read' && directPath) {
    const lineRange = getReadLineRange(args, result)
    return [{
      path: directPath,
      name: pathBasename(directPath),
      action: 'read',
      sourceToolId: tool.id,
      startLine: lineRange?.startLine,
      endLine: lineRange?.endLine,
    }]
  }

  if (tool.name === 'Edit' && directPath) {
    const editType = isNonEmptyString(args.edit_type) ? args.edit_type : undefined
    return [{
      path: directPath,
      name: pathBasename(directPath),
      action: editType === 'create' ? 'created' : 'edited',
      sourceToolId: tool.id,
    }]
  }

  if (tool.name === 'Write' && directPath) {
    return [{
      path: directPath,
      name: pathBasename(directPath),
      action: result.created === true ? 'created' : 'written',
      sourceToolId: tool.id,
    }]
  }

  if (tool.name === 'Glob') {
    return []
  }

  if (tool.name === 'Grep') {
    const filenames = Array.isArray(result.filenames) ? result.filenames : []
    const refs = filenames
      .filter(isNonEmptyString)
      .map((file) => {
        const path = resolveSearchPath(file, args, result)
        return {
          path,
          name: pathBasename(path),
          action: 'matched' as const,
          sourceToolId: tool.id,
        }
      })
    return uniqueReferences(refs)
  }

  return []
}

export function getToolGroupFileReferences(tools: ToolCallStreamBlock[]): ToolFileReference[] {
  return uniqueReferences(tools.flatMap(getToolFileReferences))
}
