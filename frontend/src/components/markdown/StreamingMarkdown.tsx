import { memo, useMemo } from 'react'
import { MarkdownRenderer } from './MarkdownRenderer'
import { StreamingContext } from './StreamingContext'

// Memoized markdown for the "settled" portion: it only re-parses when the
// committed text actually changes (i.e. when a new block boundary is crossed),
// not on every streaming frame.
const MemoMarkdown = memo(MarkdownRenderer)

/**
 * Splits the in-progress streaming text into a settled "committed" part and the
 * trailing "active" block that is still being written.
 *
 * The boundary is the last blank line that is NOT inside a fenced code block, so
 * we never split a code block (or the current paragraph) mid-way. Everything up
 * to that boundary is stable and can be parsed once; only the trailing block is
 * re-parsed each frame, keeping per-frame cost bounded by the current block size.
 */
function splitStreamingMarkdown(text: string): [committed: string, active: string] {
  const lines = text.split('\n')
  let inFence = false
  let boundary = 0
  for (let i = 0; i < lines.length; i++) {
    if (/^\s*(```|~~~)/.test(lines[i])) inFence = !inFence
    if (!inFence && lines[i].trim() === '') {
      boundary = i + 1
    }
  }
  if (boundary === 0) return ['', text]
  return [lines.slice(0, boundary).join('\n'), lines.slice(boundary).join('\n')]
}

/**
 * Renders the actively-streaming text block with live markdown formatting while
 * staying smooth:
 *  - committed (finished) blocks render once via memoized markdown and may
 *    highlight code (StreamingContext = false),
 *  - the active (in-progress) block re-parses each frame for live formatting,
 *    with code highlighting deferred (StreamingContext = true) so we never run
 *    Shiki on half-written code.
 *
 * The active block is keyed by the committed length so each newly-started block
 * gets a one-shot fade-in for a soft reveal.
 */
export function StreamingMarkdown({ content }: { content: string }) {
  const [committed, active] = useMemo(() => splitStreamingMarkdown(content), [content])

  return (
    <>
      {committed && (
        <StreamingContext.Provider value={false}>
          <MemoMarkdown content={committed} />
        </StreamingContext.Provider>
      )}
      {active && (
        <StreamingContext.Provider value={true}>
          <MarkdownRenderer content={active} />
        </StreamingContext.Provider>
      )}
    </>
  )
}
