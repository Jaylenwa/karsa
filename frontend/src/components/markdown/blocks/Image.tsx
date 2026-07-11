import { useEffect, useState } from 'react'
import { cn } from '@/utils/cn'
import { readLocalFileAttachment } from '@/services/api'

interface ImageProps {
  src?: string
  alt?: string
  className?: string
}

// Resolve a markdown image src to a filesystem path if it points at a local
// file, otherwise return null. The WebView blocks `file://` and bare absolute
// paths, so these need to be read through the Go binding and rendered as data
// URLs instead.
function toLocalPath(src?: string): string | null {
  if (!src) return null
  if (src.startsWith('file://')) {
    try {
      return decodeURIComponent(src.replace(/^file:\/\//, ''))
    } catch {
      return src.replace(/^file:\/\//, '')
    }
  }
  if (src.startsWith('/') || src.startsWith('~')) return src
  return null
}

export function Image({ src, alt, className }: ImageProps) {
  const localPath = toLocalPath(src)
  const [resolvedSrc, setResolvedSrc] = useState<string | undefined>(localPath ? undefined : src)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!localPath) {
      setResolvedSrc(src)
      setError(null)
      return
    }

    let cancelled = false
    setResolvedSrc(undefined)
    setError(null)

    readLocalFileAttachment(localPath)
      .then((res) => {
        if (cancelled) return
        if (res.success && res.dataBase64) {
          setResolvedSrc(`data:${res.mimeType || 'application/octet-stream'};base64,${res.dataBase64}`)
        } else {
          setError(res.error || 'failed to load image')
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err))
      })

    return () => {
      cancelled = true
    }
  }, [localPath, src])

  if (error) {
    return (
      <span className="my-3 inline-block rounded-lg border border-border/45 bg-muted/[0.18] px-3 py-2 text-sm text-muted-foreground">
        {alt || 'image'} (failed to load: {error})
      </span>
    )
  }

  if (!resolvedSrc) {
    return (
      <span className="my-3 inline-block rounded-lg border border-border/45 bg-muted/[0.18] px-3 py-2 text-sm text-muted-foreground">
        {alt || 'loading image…'}
      </span>
    )
  }

  return (
    <img
      src={resolvedSrc}
      alt={alt}
      className={cn("max-w-full h-auto rounded-lg my-3", className)}
    />
  )
}
