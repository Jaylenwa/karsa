import { createContext, useContext } from 'react'

/**
 * Signals whether the surrounding message is still streaming. Used by markdown
 * blocks to defer expensive or noisy work until the streamed text settles.
 */
export const StreamingContext = createContext(false)

export function useIsStreaming(): boolean {
  return useContext(StreamingContext)
}
