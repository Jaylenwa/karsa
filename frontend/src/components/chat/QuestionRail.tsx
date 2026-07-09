import { useCallback, useRef, useState } from 'react'
import { AnimatePresence, motion, useMotionValue, useMotionValueEvent, useTransform } from 'motion/react'
import { Image as ImageIcon } from 'lucide-react'

// QuestionRail
//
// A narrow vertical column of horizontal bars parked on the left edge of the
// chat surface. Each bar represents one question / user message in the
// current conversation. As the pointer moves up/down the rail the bar under
// the cursor swells to a peak (3× the baseline width) and its neighbours
// fall off linearly over a ±3 bar radius, producing a small "mountain" that
// tracks the pointer.
//
// This file is the visual prototype — the data source and the
// scroll-to-message behaviour are wired in by the caller via `questions`,
// `onSelect`. In the absence of chat history the App passes a fixed
// placeholder array so the animation can be reviewed in isolation.

export interface QuestionRailItem {
  id: string
  /** Short text shown in the tooltip on hover; also the bar's accessible name. */
  prompt: string
  /**
   * Optional marker telling the rail how to render the prompt. Currently
   * only "image" is supported — the prompt is a stand-in label for a
   * user message that uploaded an image with no text, so we show an icon
   * next to it for clarity.
   */
  kind?: 'image'
}

interface QuestionRailProps {
  questions: QuestionRailItem[]
  /**
   * Number of bars above and below the hovered one that participate in the
   * mountain shape. Distance d contributes (1 - d/RADIUS) linearly; any bar
   * with distance > RADIUS falls back to the baseline width.
   */
  radius?: number
  /** Width (in CSS px) of every bar in the resting state. */
  baselineWidth?: number
  /** Maximum width under the pointer — must be ≥ baselineWidth × 1.5 or so for the shape to read. */
  peakWidth?: number
  /** Vertical gap between adjacent bars in CSS px. */
  gap?: number
  /** Height (in CSS px) of every bar. Kept small so the rows read as "lines" not "blocks". */
  barHeight?: number
  /**
   * Fired when a bar is clicked. Currently a no-op hook so the prototype
   * can land without touching the chat scroll controller; ChatList will
   * later wire this to scroll-to-message.
   */
  onSelect?: (id: string) => void
}

const DEFAULT_RADIUS = 3
const DEFAULT_BASELINE = 8
const DEFAULT_PEAK = 22
const DEFAULT_GAP = 7
const DEFAULT_BAR_HEIGHT = 3

export function QuestionRail({
  questions,
  radius = DEFAULT_RADIUS,
  baselineWidth = DEFAULT_BASELINE,
  peakWidth = DEFAULT_PEAK,
  gap = DEFAULT_GAP,
  barHeight = DEFAULT_BAR_HEIGHT,
  onSelect,
}: QuestionRailProps) {
  // Live pointer row index, driven by `pointerIndex` (a motion value that
  // is updated synchronously inside the pointermove handler). The tooltip
  // and the mountain both consume it via motion so the visible state and
  // the preview text stay in lockstep — no React render in between, so
  // there is no one-frame lag where the tooltip can point at a row the
  // cursor has already left.
  const [hoveredIndex, setHoveredIndex] = useState<number | null>(null)
  const railRef = useRef<HTMLDivElement>(null)

  // Mirrors the row index of the bar the cursor is currently over. -1 means
  // the cursor is outside the rail (e.g. after pointerleave). Each RailBar
  // subscribes via useMotionValueEvent to animate its width/opacity. The
  // tooltip layer does the same to position itself and to read out the
  // hovered prompt.
  const pointerIndex = useMotionValue(-1)

  // Layout math: each row's hitbox is `barHeight + gap` tall (matches what
  // the outer button uses below), so the cursor's clientY → row index
  // mapping stays consistent.
  const rowHeight = barHeight + gap

  // Continuously-driven tooltip position: the spring tracks `pointerIndex`
  // so the tooltip's Y follows the cursor through the mountain shape with
  // a smooth tween, instead of snapping whenever React re-renders.
  const tooltipIndex = useMotionValue(-1)

  const handlePointerMove = useCallback(
    (event: React.PointerEvent<HTMLDivElement>) => {
      const node = railRef.current
      if (!node) return
      const offsetY = event.clientY - node.getBoundingClientRect().top
      // floor: the cursor's row index matches the box it is currently
      // inside (each box is rowHeight tall). Round would round half values
      // up, mapping the box's center to the *next* row — which made the
      // tooltip appear to lag one bar behind the cursor.
      const index = Math.floor(offsetY / rowHeight)
      const clamped = Math.max(0, Math.min(questions.length - 1, index))
      pointerIndex.set(clamped)
      tooltipIndex.set(clamped)
      setHoveredIndex((prev) => (prev === clamped ? prev : clamped))
    },
    [pointerIndex, questions.length, rowHeight, tooltipIndex],
  )

  const handlePointerLeave = useCallback(() => {
    pointerIndex.set(-1)
    tooltipIndex.set(-1)
    setHoveredIndex(null)
  }, [pointerIndex, tooltipIndex])

  return (
    <div
      ref={railRef}
      onPointerMove={handlePointerMove}
      onPointerLeave={handlePointerLeave}
      role="list"
      aria-label="Question rail"
      // The rail hugs the chat surface's left edge with a small inset so the
      // bars don't collide with the rounded corner. Vertical centering is
      // done via translateY so the rail stays put regardless of the chat
      // list height — the mountain can build on top of any message.
      className="no-drag pointer-events-auto absolute left-2 top-1/2 z-30 flex select-none flex-col items-start -translate-y-1/2"
      style={{ ['--wails-draggable' as string]: 'no-drag' }}
    >
      {questions.map((question, index) => (
        <RailBar
          key={question.id}
          question={question}
          index={index}
          baselineWidth={baselineWidth}
          peakWidth={peakWidth}
          gap={gap}
          barHeight={barHeight}
          pointerIndex={pointerIndex}
          radius={radius}
          onSelect={onSelect}
        />
      ))}
      {/* Hover preview: position is driven by `tooltipIndex` (a motion
          value, smoothly tweened) so the tooltip tracks the cursor with no
          perceptible lag. The prompt text swaps in lockstep with the
          React-state `hoveredIndex`, which is updated inside the same
          pointermove handler so it can never be more than a frame behind
          the position. */}
      <AnimatePresence>
        {hoveredIndex !== null && questions[hoveredIndex] && (
          <Tooltip
            rowHeight={rowHeight}
            tooltipIndex={tooltipIndex}
            prompt={questions[hoveredIndex].prompt}
            kind={questions[hoveredIndex].kind}
          />
        )}
      </AnimatePresence>
    </div>
  )
}

interface TooltipProps {
  rowHeight: number
  tooltipIndex: ReturnType<typeof useMotionValue<number>>
  prompt: string
  kind?: 'image'
}

/**
 * The floating preview bubble. Its `top` is a motion value that springs
 * toward `tooltipIndex * rowHeight + rowHeight/2` so the bubble slides
 * between rows with the same easing as the mountain shape. The prompt
 * text comes from a React render so swapping rows swaps the wording
 * synchronously.
 */
function Tooltip({ rowHeight, tooltipIndex, prompt, kind }: TooltipProps) {
  // Drive the Y position through a motion value handed directly to the
  // motion.div's `style.y` — this keeps the bubble tweened in lockstep
  // with `tooltipIndex` (no React render in between) and uses motion's
  // own quick tween instead of the default spring, which would visibly
  // lag behind the cursor when sweeping the rail.
  //
  // The tween duration is small (0.18s) so the bubble sits at the
  // hovered row's center within a few frames, matching the mountain
  // shape's snappy feel.
  const yMV = useTransform(tooltipIndex, (idx) => idx * rowHeight + rowHeight / 2 - 50)

  return (
    <motion.div
      initial={{ opacity: 0, x: -4 }}
      animate={{ opacity: 1, x: 0 }}
      exit={{ opacity: 0, x: -4 }}
      transition={{ duration: 0.12, ease: [0.4, 0, 0.2, 1] }}
      role="tooltip"
      style={
        {
          top: 0,
          y: yMV,
        } as unknown as React.CSSProperties
      }
      className="pointer-events-none absolute left-full ml-3 min-w-[220px] max-h-[220px] max-w-[480px] overflow-hidden whitespace-pre-wrap rounded-2xl border border-border/60 bg-background px-4 py-3 text-xs leading-relaxed text-foreground shadow-lg [display:-webkit-box] [-webkit-box-orient:vertical] [-webkit-line-clamp:7] [text-overflow:ellipsis]"
    >
      {/* Single child so `-webkit-box` collapses onto one logical line for
          line-clamping. Wrapping the icon and the prompt text together in
          a single <span> keeps the image glyph inline with "图片素材"
          on the same line instead of forcing each child into its own
          block (which is what produced the one-character-per-line layout
          before). */}
      <span className="inline">
        {kind === 'image' && (
          <ImageIcon
            aria-hidden
            className="-mt-0.5 mr-1.5 inline-block h-3.5 w-3.5 align-middle text-muted-foreground"
          />
        )}
        {prompt}
      </span>
    </motion.div>
  )
}

interface RailBarProps {
  question: QuestionRailItem
  index: number
  baselineWidth: number
  peakWidth: number
  gap: number
  barHeight: number
  pointerIndex: ReturnType<typeof useMotionValue<number>>
  radius: number
  onSelect?: (id: string) => void
}

/**
 * One row of the rail. Owns its own animated width and opacity, derived
 * from the rail's shared `pointerIndex` value. Using motion values (not
 * state) means neighbouring bars tween smoothly when the pointer crosses
 * a row boundary instead of snapping on every mousemove tick.
 */
function RailBar({
  question,
  index,
  baselineWidth,
  peakWidth,
  gap,
  barHeight,
  pointerIndex,
  radius,
  onSelect,
}: RailBarProps) {
  // Per-row motion values so width and opacity (the focus cue) animate
  // independently — width carries the mountain height; opacity brightens
  // the bar at the peak so the eye finds the cursor.
  const widthMV = useMotionValue(baselineWidth)
  const opacityMV = useMotionValue(0.22)

  useMotionValueEvent(pointerIndex, 'change', (latest) => {
    if (latest < 0) {
      widthMV.set(baselineWidth)
      opacityMV.set(0.22)
      return
    }
    const distance = Math.abs(index - latest)
    if (distance > radius) {
      widthMV.set(baselineWidth)
      opacityMV.set(0.22)
      return
    }
    const factor = 1 - distance / radius
    widthMV.set(baselineWidth + (peakWidth - baselineWidth) * factor)
    // The peak bar reads as "the one I'm on" — push it close to fully
    // opaque so it visibly stands out from its neighbours and feels
    // pressable. Neighbours stay subtle (0.22) and gently fade up.
    opacityMV.set(distance === 0 ? 1 : 0.22 + 0.55 * factor)
  })

  const handleClick = useCallback(() => {
    onSelect?.(question.id)
  }, [onSelect, question.id])

  return (
    // Two-layer hitbox: the outer button is a tall, transparent cell whose
    // sole job is to enlarge the click/hover target so the user doesn't have
    // to land the cursor on a 3-px sliver. The inner motion.span is the
    // actual visible bar (thin + animated width). Both share the row's
    // index-derived motion values so the mountain shape stays in sync.
    <button
      type="button"
      role="listitem"
      onClick={handleClick}
      data-row-index={index}
      aria-label={question.prompt}
      className="flex w-full items-center justify-start focus:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-md"
      // Hitbox height = bar visual height + the gap that follows it, so the
      // entire row reads as one clickable cell rather than just the 3-px
      // pill. The visual bar inside is centered vertically.
      style={{ height: barHeight + gap }}
    >
      <motion.span
        // motion's `style` accepts MotionValues directly; cast through
        // `unknown` to keep the surface clean.
        style={
          {
            height: barHeight,
            width: widthMV,
            opacity: opacityMV,
          } as unknown as React.CSSProperties
        }
        transition={{ type: 'spring', stiffness: 350, damping: 30, mass: 0.6 }}
        className="block rounded-full bg-foreground/45"
      />
    </button>
  )
}

// -----------------------------------------------------------------------------
// No placeholder data: the rail is driven entirely by the live chat
// store. Empty conversations render no bars and no tooltip.
// -----------------------------------------------------------------------------
