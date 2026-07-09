import { Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'

interface OverviewToggleButtonProps {
  open: boolean
  onToggle: (open: boolean) => void
}

export function OverviewToggleButton({ open, onToggle }: OverviewToggleButtonProps) {
  const { t } = useTranslation('chat')

  return (
    <button
      type="button"
      onClick={() => onToggle(!open)}
      className={cn(
        'relative inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-[background-color,color,box-shadow] duration-150 hover:bg-muted hover:text-foreground',
        open && 'bg-muted text-foreground'
      )}
      aria-label={t('overview.open')}
      aria-expanded={open}
    >
      <Info className="h-4 w-4" />
    </button>
  )
}
