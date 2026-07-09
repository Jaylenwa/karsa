import { Root, BlockContent, PhrasingContent } from 'mdast'
import { Plugin } from 'unified'

/**
 * Remark plugin to parse AI-specific custom blocks:
 * - :::thinking ... :::     -> thinking block
 * - :::tool name ... :::    -> tool block with name
 * - :::note ... :::         -> note block
 * - :::diff ... :::         -> diff block
 */

function isAIBlockStart(value: string): { type: string; name?: string } | null {
  const thinkingMatch = value.match(/^:::thinking\s*$/)
  if (thinkingMatch) return { type: 'thinking' }

  const toolMatch = value.match(/^:::tool\s+(\S+)/)
  if (toolMatch) return { type: 'tool', name: toolMatch[1] }

  const noteMatch = value.match(/^:::note\s*$/)
  if (noteMatch) return { type: 'note' }

  const diffMatch = value.match(/^:::diff\s*$/)
  if (diffMatch) return { type: 'diff' }

  return null
}

function isAIBlockEnd(value: string): boolean {
  return value.trim() === ':::'
}

export const remarkAiblocks: Plugin<[], Root> = () => {
  return (tree: Root) => {
    const newChildren: (BlockContent | PhrasingContent)[] = []

    let i = 0
    while (i < tree.children.length) {
      const node = tree.children[i]

      if (node.type === 'html') {
        const value = (node as any).value as string

        if (isAIBlockStart(value)) {
          const blockInfo = isAIBlockStart(value)!
          const blockContent: string[] = []
          let j = i + 1

          // Collect content until closing :::
          while (j < tree.children.length) {
            const nextNode = tree.children[j]
            if (nextNode.type === 'html') {
              const nextValue = (nextNode as any).value as string
              if (isAIBlockEnd(nextValue)) {
                j++
                break
              }
            }
            if (nextNode.type === 'paragraph' || nextNode.type === 'text') {
              blockContent.push((nextNode as any).value || '')
            } else if (nextNode.type === 'code') {
              blockContent.push((nextNode as any).value || '')
            }
            j++
          }

          newChildren.push({
            type: 'aiblock',
            blockType: blockInfo.type,
            blockName: blockInfo.name,
            content: blockContent.join('\n'),
          } as unknown as BlockContent)

          i = j
          continue
        }
      }

      newChildren.push(node as BlockContent | PhrasingContent)
      i++
    }

    tree.children = newChildren as any
  }
}

// Custom node type for AI blocks
export interface AiblockNode {
  type: 'aiblock'
  blockType: string
  blockName?: string
  content: string
}
