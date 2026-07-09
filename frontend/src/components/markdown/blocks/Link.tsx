import { MouseEvent, ReactNode, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { ArrowUpRight, Check, Copy, Globe } from 'lucide-react'
import { createPortal } from 'react-dom'
import { cn } from '@/utils/cn'
import { BrowserOpenURL } from '@/wailsjs/runtime/runtime'

interface LinkProps {
  href?: string
  children: ReactNode
  className?: string
}

function faviconUrl(href: string): string | null {
  try {
    const url = new URL(href)
    if (!url.hostname) return null
    return `https://www.google.com/s2/favicons?domain=${url.hostname}&sz=64`
  } catch {
    return null
  }
}

export function Link({ href, children, className }: LinkProps) {
  const [open, setOpen] = useState(false)
  const [copied, setCopied] = useState(false)
  const [iconError, setIconError] = useState(false)
  const anchorRef = useRef<HTMLSpanElement>(null)
  const previewRef = useRef<HTMLSpanElement>(null)
  const closeTimer = useRef<number | null>(null)
  const openTimer = useRef<number | null>(null)
  const [previewPosition, setPreviewPosition] = useState({ top: 0, left: 0, ready: false })

  const anchorClass = cn(
    'text-primary underline underline-offset-2 decoration-primary/40 transition-colors',
    'hover:text-blue-600 hover:decoration-blue-600 dark:hover:text-blue-400 dark:hover:decoration-blue-400',
    className
  )

  if (!href) {
    return <a className={anchorClass}>{children}</a>
  }

  const favicon = faviconUrl(href)

  useLayoutEffect(() => {
    if (!open || !anchorRef.current || !previewRef.current) return

    const anchorRect = anchorRef.current.getBoundingClientRect()
    const previewRect = previewRef.current.getBoundingClientRect()
    const viewportPadding = 16
    const gap = 6
    const aboveTop = anchorRect.top - previewRect.height - gap
    const belowTop = anchorRect.bottom + gap
    const top = aboveTop >= viewportPadding
      ? aboveTop
      : Math.min(belowTop, window.innerHeight - previewRect.height - viewportPadding)
    const left = Math.min(
      Math.max(viewportPadding, anchorRect.left),
      window.innerWidth - previewRect.width - viewportPadding
    )

    setPreviewPosition({ top, left, ready: true })
  }, [open, href, children])

  useEffect(() => () => {
    if (closeTimer.current) window.clearTimeout(closeTimer.current)
    if (openTimer.current) window.clearTimeout(openTimer.current)
  }, [])

  const show = () => {
    if (closeTimer.current) {
      window.clearTimeout(closeTimer.current)
      closeTimer.current = null
    }
    if (open || openTimer.current) return
    openTimer.current = window.setTimeout(() => {
      openTimer.current = null
      setPreviewPosition((current) => ({ ...current, ready: false }))
      setOpen(true)
    }, 500)
  }

  const hideSoon = () => {
    if (openTimer.current) {
      window.clearTimeout(openTimer.current)
      openTimer.current = null
    }
    closeTimer.current = window.setTimeout(() => setOpen(false), 120)
  }

  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    event.preventDefault()
    BrowserOpenURL(href)
  }

  const handleCopy = async (event: MouseEvent<HTMLButtonElement>) => {
    event.preventDefault()
    event.stopPropagation()
    try {
      await navigator.clipboard.writeText(href)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      // ignore clipboard failures
    }
  }

  return (
    <span ref={anchorRef} className="relative inline-block" onMouseEnter={show} onMouseLeave={hideSoon}>
      <a
        href={href}
        onClick={handleClick}
        className={anchorClass}
        target="_blank"
        rel="noopener noreferrer"
      >
        {children}
        <ArrowUpRight className="ml-0.5 inline h-3 w-3 align-text-top opacity-70" />
      </a>

      {open && typeof document !== 'undefined' && createPortal(
        <span
          ref={previewRef}
          onMouseEnter={show}
          onMouseLeave={hideSoon}
          className="fixed z-[9999] flex w-max max-w-[320px] items-center gap-2 rounded-xl border border-border/60 bg-background px-2.5 py-1.5 shadow-[0_10px_30px_rgba(15,23,42,0.14)]"
          style={{
            top: previewPosition.top,
            left: previewPosition.left,
            visibility: previewPosition.ready ? 'visible' : 'hidden',
          }}
        >
          {favicon && !iconError ? (
            <img
              src={favicon}
              alt=""
              className="h-4 w-4 shrink-0 rounded"
              onError={() => setIconError(true)}
            />
          ) : (
            <Globe className="h-4 w-4 shrink-0 text-muted-foreground" />
          )}
          <span className="min-w-0 truncate text-xs text-foreground">{href}</span>
          <button
            type="button"
            onClick={handleCopy}
            className="shrink-0 rounded-md p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            aria-label="复制链接"
            title="复制链接"
          >
            {copied ? (
              <Check className="h-3.5 w-3.5 text-emerald-500" />
            ) : (
              <Copy className="h-3.5 w-3.5" />
            )}
          </button>
        </span>,
        document.body
      )}
    </span>
  )
}
