import { ReactNode } from 'react'
import { cn } from '@/utils/cn'
import { MarkdownRenderer } from './MarkdownRenderer'

interface TextBlockProps {
  content: string
  className?: string
  renderContent?: (content: string) => ReactNode
}

export function TextBlock({ content, className, renderContent }: TextBlockProps) {
  if (!content) return null

  return (
    <div className={cn("min-w-0 max-w-full overflow-x-hidden text-sm leading-[22px] text-foreground", className)}>
      {renderContent ? renderContent(content) : <MarkdownRenderer content={content} />}
    </div>
  )
}
