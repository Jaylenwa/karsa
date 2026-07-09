import { useRef, useState, useEffect, useCallback } from 'react'

export function OverlayScrollbar({ targetRef }: { targetRef: React.RefObject<HTMLDivElement | null> }) {
  const [visible, setVisible] = useState(false)
  const [thumbHeight, setThumbHeight] = useState(0)
  const [thumbTop, setThumbTop] = useState(0)
  const [isDragging, setIsDragging] = useState(false)
  const [isHovering, setIsHovering] = useState(false)
  const [isScrolling, setIsScrolling] = useState(false)
  const dragStartY = useRef(0)
  const dragStartScrollTop = useRef(0)
  const scrollIdleTimer = useRef<number | undefined>(undefined)

  const update = useCallback(() => {
    const el = targetRef.current
    if (!el) return
    const { scrollTop, scrollHeight, clientHeight } = el
    const canScroll = scrollHeight > clientHeight
    setVisible(canScroll)
    if (!canScroll) return
    const ratio = clientHeight / scrollHeight
    const height = Math.max(ratio * clientHeight, 20)
    const top = (scrollTop / (scrollHeight - clientHeight)) * (clientHeight - height)
    setThumbHeight(height)
    setThumbTop(top)
  }, [targetRef])

  useEffect(() => {
    const el = targetRef.current
    if (!el) return
    update()
    const onScroll = () => {
      update()
      setIsScrolling(true)
      if (scrollIdleTimer.current) window.clearTimeout(scrollIdleTimer.current)
      scrollIdleTimer.current = window.setTimeout(() => setIsScrolling(false), 900)
    }
    el.addEventListener('scroll', onScroll)
    const ro = new ResizeObserver(update)
    ro.observe(el)
    return () => {
      el.removeEventListener('scroll', onScroll)
      ro.disconnect()
      if (scrollIdleTimer.current) window.clearTimeout(scrollIdleTimer.current)
    }
  }, [targetRef, update])

  const handleMouseDown = useCallback((e: React.MouseEvent) => {
    e.preventDefault()
    setIsDragging(true)
    dragStartY.current = e.clientY
    dragStartScrollTop.current = targetRef.current?.scrollTop ?? 0
  }, [targetRef])

  useEffect(() => {
    if (!isDragging) return
    const onMouseMove = (e: MouseEvent) => {
      const el = targetRef.current
      if (!el) return
      const delta = e.clientY - dragStartY.current
      const { scrollHeight, clientHeight } = el
      const trackHeight = clientHeight - thumbHeight
      const scrollRange = scrollHeight - clientHeight
      el.scrollTop = dragStartScrollTop.current + (delta / trackHeight) * scrollRange
    }
    const onMouseUp = () => setIsDragging(false)
    window.addEventListener('mousemove', onMouseMove)
    window.addEventListener('mouseup', onMouseUp)
    return () => {
      window.removeEventListener('mousemove', onMouseMove)
      window.removeEventListener('mouseup', onMouseUp)
    }
  }, [isDragging, thumbHeight, targetRef])

  if (!visible) return null

  const opacity = isDragging ? 0.45 : isHovering ? 0.32 : isScrolling ? 0.28 : 0

  return (
    <div
      className="absolute right-[2px] top-0 bottom-0 w-[4px] z-10"
      onMouseEnter={() => setIsHovering(true)}
      onMouseLeave={() => { if (!isDragging) setIsHovering(false) }}
    >
      <div
        onMouseDown={handleMouseDown}
        className="rounded-full cursor-default"
        style={{
          height: thumbHeight,
          top: thumbTop,
          opacity,
          background: 'var(--muted-foreground)',
          position: 'absolute',
          width: '3px',
          transition: 'opacity 0.15s',
        }}
      />
    </div>
  )
}
