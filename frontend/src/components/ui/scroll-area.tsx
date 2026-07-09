import * as React from "react"
import { cn } from "@/utils/cn"
import { OverlayScrollbar } from "./OverlayScrollbar"

const ScrollArea = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement>
>(({ className, children, ...props }, ref) => {
  const rootRef = React.useRef<HTMLDivElement>(null)
  const viewportRef = React.useRef<HTMLDivElement>(null)

  const setCombinedRef = React.useCallback((node: HTMLDivElement | null) => {
    rootRef.current = node
    if (typeof ref === "function") {
      ref(node)
    } else if (ref) {
      ref.current = node
    }
  }, [ref])

  return (
    <div
      ref={setCombinedRef}
      className={cn("relative overflow-hidden", className)}
      {...props}
    >
      <div
        ref={viewportRef}
        data-radix-scroll-area-viewport=""
        className="scroll-area-viewport h-full w-full rounded-[inherit]"
      >
        {children}
      </div>
      <OverlayScrollbar targetRef={viewportRef} />
    </div>
  )
})
ScrollArea.displayName = "ScrollArea"

export { ScrollArea }
