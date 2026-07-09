import { useState, useRef, useEffect, useLayoutEffect } from 'react'
import { createPortal } from 'react-dom'
import { cn } from '@/utils/cn'

export function Tooltip({
  children,
  content,
  position = 'top',
  containerClassName,
  delayMs = 750,
}: {
  children: React.ReactNode
  content: string
  position?: 'top' | 'bottom' | 'left' | 'right'
  containerClassName?: string
  delayMs?: number
}) {
  const [isVisible, setIsVisible] = useState(false)
  const containerRef = useRef<HTMLDivElement>(null)
  const tooltipRef = useRef<HTMLDivElement>(null)
  const showTimerRef = useRef<number | null>(null)
  const [tooltipPosition, setTooltipPosition] = useState({ top: 0, left: 0, ready: false })

  useLayoutEffect(() => {
    if (!isVisible || !containerRef.current || !tooltipRef.current) return

    const anchorRect = containerRef.current.getBoundingClientRect()
    const tooltipRect = tooltipRef.current.getBoundingClientRect()
    const viewportPadding = 16
    const anchorCenterX = anchorRect.left + anchorRect.width / 2
    const anchorCenterY = anchorRect.top + anchorRect.height / 2
    let top = 0
    let left = 0

    switch (position) {
      case 'top':
        top = anchorRect.top - tooltipRect.height - 8
        left = anchorCenterX - tooltipRect.width / 2
        break
      case 'bottom':
        top = anchorRect.bottom + 8
        left = anchorCenterX - tooltipRect.width / 2
        break
      case 'left':
        top = anchorCenterY - tooltipRect.height / 2
        left = anchorRect.left - tooltipRect.width - 8
        break
      case 'right':
        top = anchorCenterY - tooltipRect.height / 2
        left = anchorRect.right + 8
        break
    }

    left = Math.min(Math.max(viewportPadding, left), window.innerWidth - tooltipRect.width - viewportPadding)
    top = Math.min(Math.max(viewportPadding, top), window.innerHeight - tooltipRect.height - viewportPadding)
    setTooltipPosition({ top, left, ready: true })
  }, [isVisible, position, content])

  const clearShowTimer = () => {
    if (showTimerRef.current === null) return
    window.clearTimeout(showTimerRef.current)
    showTimerRef.current = null
  }

  const showTooltip = () => {
    setTooltipPosition((current) => ({ ...current, ready: false }))
    setIsVisible(true)
  }

  const scheduleTooltip = () => {
    clearShowTimer()
    showTimerRef.current = window.setTimeout(() => {
      showTimerRef.current = null
      showTooltip()
    }, delayMs)
  }

  const hideTooltip = () => {
    clearShowTimer()
    setIsVisible(false)
  }

  useEffect(() => clearShowTimer, [])

  const tooltipContent = isVisible ? (
    <div
      ref={tooltipRef}
      className="pointer-events-none fixed z-[9999] w-max max-w-[min(420px,calc(100vw-32px))] whitespace-normal rounded-lg border border-border/60 bg-background px-3 py-2 text-[11px] font-normal leading-4 text-sidebar-foreground/70 shadow-lg"
      style={{
        top: tooltipPosition.top,
        left: tooltipPosition.left,
        overflowWrap: 'anywhere',
        visibility: tooltipPosition.ready ? 'visible' : 'hidden',
      }}
    >
      {content}
    </div>
  ) : null

  return (
    <>
      <div
        ref={containerRef}
        className={cn('inline-flex', containerClassName)}
        onMouseEnter={scheduleTooltip}
        onMouseLeave={hideTooltip}
        onFocus={showTooltip}
        onBlur={hideTooltip}
      >
        {children}
      </div>
      {typeof document !== 'undefined' && createPortal(tooltipContent, document.body)}
    </>
  )
}
