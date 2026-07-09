const separatorPattern = /[\\/]+/
const trailingSeparatorPattern = /[\\/]+$/

export function pathBasename(path?: string | null): string {
  if (!path) return ''
  const normalized = path.replace(trailingSeparatorPattern, '')
  return normalized.split(separatorPattern).filter(Boolean).pop() || normalized
}

export function pathBreadcrumbs(path?: string | null, count = 2): string[] {
  if (!path) return []
  const parts = path.split(separatorPattern).filter(Boolean)
  return parts.length <= count ? parts : parts.slice(-count)
}

export function pathExtname(path?: string | null): string {
  const name = pathBasename(path).toLowerCase()
  return name.includes('.') ? name.split('.').pop() || '' : ''
}

export function displayPathLabel(name?: string | null, path?: string | null): string {
  const trimmedName = (name || '').trim()
  if (trimmedName && !/[\\/]/.test(trimmedName)) return trimmedName
  return pathBasename(path) || pathBasename(trimmedName) || trimmedName
}
