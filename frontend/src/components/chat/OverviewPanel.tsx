import { useTranslation } from 'react-i18next'

export function OverviewPanel() {
  const { t } = useTranslation('chat')

  return (
    // items-center is required so the child row is centered horizontally
    // inside this column flex container. Without it the row sticks to the
    // left edge of the panel and the empty-state text looks misaligned.
    <div className="flex max-h-[calc(100vh-7rem)] flex-col items-center overflow-hidden rounded-xl border border-border bg-background shadow-[0_18px_40px_-30px_rgba(15,23,42,0.45)]">
      <div className="flex h-24 w-[260px] items-center justify-center px-4 text-sm text-muted-foreground">
        {t('overview.empty')}
      </div>
    </div>
  )
}
