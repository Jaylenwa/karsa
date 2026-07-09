import { cn } from '@/utils/cn'

interface HorizontalRuleProps {
  className?: string
}

export function HorizontalRule({ className }: HorizontalRuleProps) {
  return <hr className={cn("my-5! border-border", className)} />
}
