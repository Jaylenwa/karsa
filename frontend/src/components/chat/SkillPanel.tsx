import { useState } from 'react'
import { ChevronRight, PackageCheck, PlusCircle, Search, Share2, Sparkles, Zap } from 'lucide-react'
import type { SkillDefinition } from '@/services/types'
import { cn } from '@/utils/cn'
import { useTranslation } from 'react-i18next'
import { SkillDetailModal } from './SkillDetailModal'
import { setSkillEnabled, uninstallSkill, uploadSkill } from '@/services/api'
import { toggleTitlebarMaximise } from '@/utils/windowControls'

interface SkillPanelProps {
  skills: SkillDefinition[]
  onRefresh?: () => void
}

export function SkillPanel({ skills, onRefresh }: SkillPanelProps) {
  const { t } = useTranslation('skills')
  const [searchQuery, setSearchQuery] = useState('')
  const [selectedSkill, setSelectedSkill] = useState<SkillDefinition | null>(null)

  const filteredSkills = skills.filter((skill) =>
    skill.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
    skill.description.toLowerCase().includes(searchQuery.toLowerCase())
  )

  const builtinSkills = filteredSkills.filter((s) => s.loaded_from === 'bundled')
  const installedSkills = filteredSkills.filter((s) => s.loaded_from === 'skills')
  const sharedSkills = filteredSkills.filter((s) => s.loaded_from === 'agents')

  const isInstalledSkill = (skill: SkillDefinition) => skill.loaded_from === 'skills'
  const isSharedSkill = (skill: SkillDefinition) => skill.loaded_from === 'agents'

  const renderSkillCard = (skill: SkillDefinition) => (
    <div
      key={skill.name}
      onClick={() => setSelectedSkill(skill)}
      className={cn(
        'group relative min-h-[112px] cursor-pointer overflow-hidden rounded-xl border border-border/45 bg-background px-4 py-4 transition-all duration-200 hover:border-border/80 hover:bg-sidebar-accent/25 hover:shadow-sm',
        !skill.enabled && 'opacity-55'
      )}
    >
      <div className='flex h-full items-start gap-3.5'>
        <div className={cn(
          'flex h-11 w-11 shrink-0 items-center justify-center rounded-lg border transition-colors duration-200',
          isInstalledSkill(skill)
            ? 'border-blue-500/15 bg-blue-500/[0.06] text-blue-600/75 group-hover:bg-blue-500/10'
            : isSharedSkill(skill)
              ? 'border-emerald-500/15 bg-emerald-500/[0.06] text-emerald-600/75 group-hover:bg-emerald-500/10'
            : 'border-border/35 bg-muted/35 text-sidebar-foreground/50 group-hover:bg-muted/60 group-hover:text-sidebar-foreground/70'
        )}>
          {isInstalledSkill(skill)
            ? <PackageCheck className='h-5 w-5' />
            : isSharedSkill(skill)
              ? <Share2 className='h-5 w-5' />
            : <Sparkles className='h-5 w-5' />
          }
        </div>
        <div className='min-w-0 flex-1'>
          <div className='mb-1.5 flex min-w-0 items-center gap-2'>
            <h3 className='truncate text-[15px] font-semibold leading-5 text-sidebar-foreground'>
              {skill.name}
            </h3>
            {isInstalledSkill(skill) && (
              <span className='flex shrink-0 items-center gap-1 rounded-md bg-blue-500/10 px-1.5 py-0.5 text-[11px] font-medium text-blue-600/75'>
                <Zap className='h-3 w-3' />
                {t('installed')}
              </span>
            )}
            {isSharedSkill(skill) && (
              <span className='flex shrink-0 items-center gap-1 rounded-md bg-emerald-500/10 px-1.5 py-0.5 text-[11px] font-medium text-emerald-600/75'>
                <Share2 className='h-3 w-3' />
                {t('shared')}
              </span>
            )}
          </div>
          <p className='line-clamp-2 text-[13px] leading-5 text-sidebar-foreground/55'>
            {skill.description}
          </p>
        </div>
        <ChevronRight className='mt-1 h-4 w-4 shrink-0 text-sidebar-foreground/25 transition-colors group-hover:text-sidebar-foreground/45' />
      </div>
    </div>
  )

  const handleUninstall = async (skillName: string) => {
    try {
      await uninstallSkill(skillName)
      onRefresh?.()
    } catch (error) {
      console.error('Failed to uninstall skill:', error)
    }
  }

  const handleCreateSkill = async () => {
    try {
      const input = document.createElement('input')
      input.type = 'file'
      input.accept = '.zip,.tar,.gz,.tar.gz'
      input.multiple = false
      input.onchange = async (e) => {
        const file = (e.target as HTMLInputElement).files?.[0]
        if (file) {
          await uploadCompressedSkill(file)
        }
      }
      input.click()
    } catch (error) {
      console.error('Failed to upload skill:', error)
    }
  }

  const uploadCompressedSkill = async (file: File) => {
    const skillName = file.name.replace(/\.(zip|tar\.gz|tgz)$/, '')
    const buffer = await file.arrayBuffer()
    const base64 = btoa(String.fromCharCode(...new Uint8Array(buffer)))

    const response = await uploadSkill('compressed', skillName, '', base64)
    if (response.success) {
      onRefresh?.()
    } else {
      console.error('Failed to upload skill:', response.error)
    }
  }

  return (
    <div className='flex h-full min-h-0 flex-1 flex-col bg-background'>
      <div className='px-6 pb-3 pt-2 lg:px-10 lg:pb-3 lg:pt-2'>
        <div
          className='drag-region mb-3 flex h-[44px] items-center justify-between'
          onDoubleClick={() => void toggleTitlebarMaximise()}
        >
          <div />
          <div className='no-drag flex items-center gap-3'>
            <button
              onClick={handleCreateSkill}
              className='flex h-8 items-center gap-2 rounded-lg bg-sidebar-accent/70 px-3 text-sm font-medium text-sidebar-foreground/70 transition-all duration-200 hover:bg-sidebar-accent hover:text-sidebar-foreground'
            >
              <PlusCircle className='h-4 w-4' />
              {t('createSkill')}
            </button>
          </div>
        </div>

        <div className='text-center mb-8 mt-15'>
          <h1 className='text-3xl lg:text-4xl font-bold text-sidebar-foreground mb-3'>
            {t('discoverTitle')}
          </h1>
          <p className='text-sidebar-foreground/50 text-sm lg:text-base'>
            {t('discoverSubtitle')}
          </p>
        </div>

        <div className='relative max-w-xl mx-auto mb-6'>
          <div className='flex items-center bg-sidebar rounded-2xl border border-border/30 overflow-hidden shadow-sm'>
            <div className='p-3 pl-4'>
              <Search className='w-5 h-5 text-muted-foreground/70' />
            </div>
            <input
              type='text'
              placeholder={t('searchPlaceholder')}
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className='flex-1 px-2 py-3 bg-transparent text-sidebar-foreground placeholder:text-sidebar-foreground/40 focus:outline-none text-sm'
            />
            <div className='px-3 py-1.5 mx-2 bg-muted/30 rounded-lg'>
              <span className='text-xs text-sidebar-foreground/50'>{t('skillCount', { count: filteredSkills.length })}</span>
            </div>
          </div>
        </div>
      </div>

      <div className='min-h-0 flex-1 overflow-y-auto px-6 pb-8 pt-5 lg:px-10'>
        <div className='mx-auto max-w-7xl space-y-7'>
          {installedSkills.length > 0 && (
            <div>
              <div className='mb-3 flex items-center justify-between'>
                <h2 className='text-[12px] font-semibold uppercase tracking-wide text-sidebar-foreground/45'>
                  {t('sectionInstalled')}
                </h2>
                <span className='text-[11px] text-sidebar-foreground/35'>{installedSkills.length}</span>
              </div>
              <div className='grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3'>
                {installedSkills.map((skill) => renderSkillCard(skill))}
              </div>
            </div>
          )}

          {sharedSkills.length > 0 && (
            <div>
              <div className='mb-3 flex items-center justify-between'>
                <h2 className='text-[12px] font-semibold uppercase tracking-wide text-sidebar-foreground/45'>
                  {t('sectionShared')}
                </h2>
                <span className='text-[11px] text-sidebar-foreground/35'>{sharedSkills.length}</span>
              </div>
              <div className='grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3'>
                {sharedSkills.map((skill) => renderSkillCard(skill))}
              </div>
            </div>
          )}

          {builtinSkills.length > 0 && (
            <div>
              <div className='mb-3 flex items-center justify-between'>
                <h2 className='text-[12px] font-semibold uppercase tracking-wide text-sidebar-foreground/45'>
                  {t('sectionBuiltIn')}
                </h2>
                <span className='text-[11px] text-sidebar-foreground/35'>{builtinSkills.length}</span>
              </div>
              <div className='grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3'>
                {builtinSkills.map((skill) => renderSkillCard(skill))}
              </div>
            </div>
          )}

          {filteredSkills.length === 0 && (
            <div className='flex flex-col items-center justify-center rounded-xl border border-dashed border-border/60 bg-sidebar-accent/15 py-16'>
              <div className='mb-4 flex h-12 w-12 items-center justify-center rounded-xl bg-sidebar-accent/70'>
                <Sparkles className='h-5 w-5 text-sidebar-foreground/40' />
              </div>
              <h3 className='mb-1 text-base font-semibold text-sidebar-foreground'>{t('emptyTitle')}</h3>
              <p className='text-sm text-sidebar-foreground/45'>{t('emptySubtitle')}</p>
            </div>
          )}
        </div>
      </div>

      {selectedSkill && (
        <SkillDetailModal
          skill={selectedSkill}
          onClose={() => setSelectedSkill(null)}
          isInstalled={isInstalledSkill(selectedSkill)}
          isShared={isSharedSkill(selectedSkill)}
          onUninstall={handleUninstall}
          onToggleEnabled={async (name, enabled) => {
            await setSkillEnabled(name, enabled)
            onRefresh?.()
          }}
        />
      )}
    </div>
  )
}
