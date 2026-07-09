import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import rehypeKatex from 'rehype-katex'
import rehypeHighlight from 'rehype-highlight'
import type { Components } from 'react-markdown'
import type { HTMLAttributes } from 'react'

import { cn } from '@/utils/cn'
import {
  CodeBlock,
  InlineCode,
  Paragraph,
  Heading,
  Blockquote,
  UnorderedList,
  OrderedList,
  ListItem,
  Table,
  TableHead,
  TableRow,
  TableHeader,
  TableCell,
  TableBody,
  Link,
  Image,
  HorizontalRule,
  NoteBlock,
  DiffBlock,
} from './blocks'
import { MermaidChart } from '../ui/mermaid-chart'
import { remarkAiblocks } from '@/utils/remarkAiblocks'

interface MarkdownRendererProps extends HTMLAttributes<HTMLDivElement> {
  content: string
  components?: Components
}

function extractPlainText(node: unknown): string {
  if (typeof node === 'string' || typeof node === 'number') {
    return String(node)
  }
  if (Array.isArray(node)) {
    return node.map((item) => extractPlainText(item)).join('')
  }
  if (node && typeof node === 'object') {
    const maybeChildren = (node as { props?: { children?: unknown } }).props?.children
    if (maybeChildren !== undefined) {
      return extractPlainText(maybeChildren)
    }
  }
  return ''
}

function protectAsciiBlocks(raw: string): string {
  const lines = raw.split('\n')
  const result: string[] = []
  let buffer: string[] = []
  let inFencedCodeBlock = false

  const flushBuffer = () => {
    if (buffer.length === 0) return
    result.push('```text', ...buffer, '```')
    buffer = []
  }

  const isFenceDelimiter = (line: string) => /^\s*(```|~~~)/.test(line)
  const isTableSeparatorLine = (line: string) =>
    /^\s*\|?(?:\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$/.test(line)
  const isTableLikeRow = (line: string) =>
    /^\s*\|.*\|\s*$/.test(line) && (line.match(/\|/g) || []).length >= 2
  const isMarkdownTableLine = (index: number) => {
    const line = lines[index]
    if (isTableSeparatorLine(line)) return true
    if (!isTableLikeRow(line)) return false

    const prev = index > 0 ? lines[index - 1] : ''
    const next = index < lines.length - 1 ? lines[index + 1] : ''
    if (isTableSeparatorLine(prev) || isTableSeparatorLine(next)) return true

    let consecutiveCount = 1
    let j = index - 1
    while (j >= 0 && isTableLikeRow(lines[j])) {
      consecutiveCount++
      j--
    }
    j = index + 1
    while (j < lines.length && isTableLikeRow(lines[j])) {
      consecutiveCount++
      j++
    }
    return consecutiveCount >= 2
  }

  const isAsciiDiagramLine = (line: string) => {
    const pipeCount = (line.match(/\|/g) || []).length
    const hasBoxChar = /[├└│┌┐┘┬┴┼─▼▲]/.test(line)
    return pipeCount >= 2 && hasBoxChar
  }

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i]

    if (isFenceDelimiter(line)) {
      flushBuffer()
      result.push(line)
      inFencedCodeBlock = !inFencedCodeBlock
      continue
    }

    if (inFencedCodeBlock || isMarkdownTableLine(i)) {
      flushBuffer()
      result.push(line)
      continue
    }

    if (isAsciiDiagramLine(line)) {
      buffer.push(line)
      continue
    }
    flushBuffer()
    result.push(line)
  }

  flushBuffer()
  return result.join('\n')
}

const defaultComponents: Components = {
  h1: ({ children }) => <Heading level={1}>{children}</Heading>,
  h2: ({ children }) => <Heading level={2}>{children}</Heading>,
  h3: ({ children }) => <Heading level={3}>{children}</Heading>,
  h4: ({ children }) => <Heading level={4}>{children}</Heading>,
  h5: ({ children }) => <Heading level={5}>{children}</Heading>,
  h6: ({ children }) => <Heading level={6}>{children}</Heading>,

  p: ({ children }) => <Paragraph>{children}</Paragraph>,

  code: ({ className, children, node, ...props }) => {
    const match = /language-(\w+)/.exec(className || '')
    const language = match ? match[1] : ''
    const codeString = extractPlainText(children).replace(/\n$/, '')

    let isInline = true
    try {
      isInline = node?.position?.start.line === node?.position?.end.line
    } catch {
      isInline = false
    }

    if (!isInline && language === 'mermaid') {
      return <MermaidChart code={codeString} />
    }

    if (!isInline) {
      return (
        <CodeBlock language={language || 'text'} codeString={codeString}>
          {children}
        </CodeBlock>
      )
    }

    return <InlineCode {...props}>{children}</InlineCode>
  },

  pre: ({ children }) => <>{children}</>,

  blockquote: ({ children }) => <Blockquote>{children}</Blockquote>,

  ul: ({ children }) => <UnorderedList>{children}</UnorderedList>,
  ol: ({ children }) => <OrderedList>{children}</OrderedList>,
  li: ({ children }) => <ListItem>{children}</ListItem>,

  table: ({ children }) => <Table>{children}</Table>,
  thead: ({ children }) => <TableHead>{children}</TableHead>,
  tbody: ({ children }) => <TableBody>{children}</TableBody>,
  tr: ({ children }) => <TableRow>{children}</TableRow>,
  th: ({ children }) => <TableHeader>{children}</TableHeader>,
  td: ({ children }) => <TableCell>{children}</TableCell>,

  a: ({ href, children }) => <Link href={href}>{children}</Link>,

  img: ({ src, alt }) => <Image src={src} alt={alt} />,

  hr: () => <HorizontalRule />,
}

// Custom AI block handler
function AiblockComponent({ blockType, content }: { blockType?: string; content?: string }) {
  switch (blockType) {
    case 'note':
      return <NoteBlock>{content}</NoteBlock>
    case 'diff':
      return <DiffBlock rawDiff={content} />
    default:
      return null
  }
}

const EMPTY_COMPONENTS: Components = {}

export function MarkdownRenderer({ content, className, components = EMPTY_COMPONENTS, ...props }: MarkdownRendererProps) {
  const normalizedContent = protectAsciiBlocks(content)
  const mergedComponents = {
    ...defaultComponents,
    ...components,
    aiblock: AiblockComponent,
  } as Components

  return (
    <div className={cn('min-w-0 max-w-full overflow-x-hidden', className)} {...props}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath, remarkAiblocks]}
        rehypePlugins={[rehypeKatex, rehypeHighlight]}
        components={mergedComponents}
      >
        {normalizedContent}
      </ReactMarkdown>
    </div>
  )
}
