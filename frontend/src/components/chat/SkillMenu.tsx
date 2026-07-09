import { useEffect, useRef } from 'react'
import { Sparkles, type LucideIcon } from 'lucide-react'
import { cn } from '@/utils/cn'
import type { SkillDefinition } from '@/services/types'
import { useTranslation } from 'react-i18next'

export interface CommandMenuAction {
  type: 'action'
  id: string
  title: string
  description: string
  icon: LucideIcon
  rightLabel?: string
  keywords?: string[]
  onSelect: () => void | Promise<void>
}

export interface CommandMenuSkill {
  type: 'skill'
  skill: SkillDefinition
}

export type CommandMenuItem = CommandMenuAction | CommandMenuSkill

interface SkillMenuProps {
  items: CommandMenuItem[]
  selectedIndex: number
  onSelect: (item: CommandMenuItem) => void
}

export function SkillMenu({ items, selectedIndex, onSelect }: SkillMenuProps) {
  const { t } = useTranslation('chat')
  const scrollRef = useRef<HTMLDivElement>(null)
  const itemRefs = useRef<Record<number, HTMLButtonElement | null>>({})

  useEffect(() => {
    const selectedItem = itemRefs.current[selectedIndex]
    const scrollContainer = scrollRef.current
    if (!selectedItem || !scrollContainer) return

    selectedItem.scrollIntoView({ block: 'nearest' })
  }, [selectedIndex])

  if (items.length === 0) return null

  const actions = items.filter((item): item is CommandMenuAction => item.type === 'action')
  const skills = items.filter((item): item is CommandMenuSkill => item.type === 'skill').map((item) => item.skill)
  const builtInSkills = skills.filter(s => s.loaded_from === 'bundled')
  const sharedSkills = skills.filter(s => s.loaded_from === 'agents')
  const installedSkills = skills.filter(s => s.loaded_from !== 'bundled' && s.loaded_from !== 'agents')

  const allItems: { type: 'header' | 'action' | 'skill'; data: CommandMenuAction | SkillDefinition | string; index: number }[] = []
  let globalIndex = 0

  if (actions.length > 0) {
    allItems.push({ type: 'header', data: t('skillMenu.functions', { defaultValue: 'Functions' }), index: -1 })
    actions.forEach(action => {
      allItems.push({ type: 'action', data: action, index: globalIndex++ })
    })
  }

  if (builtInSkills.length > 0) {
    allItems.push({ type: 'header', data: t('skillMenu.builtIn'), index: -1 })
    builtInSkills.forEach(skill => {
      allItems.push({ type: 'skill', data: skill, index: globalIndex++ })
    })
  }

  if (installedSkills.length > 0) {
    allItems.push({ type: 'header', data: t('skillMenu.installed'), index: -1 })
    installedSkills.forEach(skill => {
      allItems.push({ type: 'skill', data: skill, index: globalIndex++ })
    })
  }

  if (sharedSkills.length > 0) {
    allItems.push({ type: 'header', data: t('skillMenu.shared'), index: -1 })
    sharedSkills.forEach(skill => {
      allItems.push({ type: 'skill', data: skill, index: globalIndex++ })
    })
  }

  return (
    <div className='overflow-hidden rounded-[11px] border border-[#ececec] bg-white px-[8px] py-[8px] shadow-[0_3px_11px_rgba(0,0,0,0.12)]'>
      <div ref={scrollRef} className='max-h-[272px] overflow-y-auto chat-input-scroll'>
        {allItems.map((item) => {
          if (item.type === 'header') {
            const headerText = item.data as string
            return (
              <div key={headerText} className='px-[6px] py-[5px] text-[10.5px] font-normal leading-[14px] text-[#b2b2b2]'>
                {headerText}
              </div>
            )
          }

          if (item.type === 'action') {
            const action = item.data as CommandMenuAction
            const Icon = action.icon
            return (
              <button
                key={action.id}
                ref={(el) => { itemRefs.current[item.index] = el }}
                onClick={() => onSelect(action)}
                className={cn(
                  'flex min-h-[38px] w-full items-center gap-[8px] rounded-md px-[6px] py-[4px] text-left text-[#202020] transition-colors',
                  selectedIndex === item.index ? 'bg-[#f7f7f7]' : 'hover:bg-[#f7f7f7]',
                )}
              >
                <div className='flex h-[20px] w-[20px] flex-shrink-0 items-center justify-center'>
                  <Icon className='h-[16px] w-[16px] text-[#6c6c6c]' strokeWidth={1.9} />
                </div>
                <div className='flex-1 min-w-0'>
                  <div className='truncate text-[13px] font-normal leading-[18px] text-[#202020]'>
                    {action.title}
                  </div>
                  <div className='mt-[1px] truncate text-[10.5px] font-normal leading-[14px] text-[#9a9a9a]'>
                    {action.description}
                  </div>
                </div>
                {action.rightLabel && (
                  <div className='shrink-0 rounded-md bg-[#f5f5f5] px-[6px] py-[2px] text-[10.5px] font-normal leading-[14px] text-[#8b8b8b]'>
                    {action.rightLabel}
                  </div>
                )}
              </button>
            )
          }

          const skill = item.data as SkillDefinition

          return (
            <button
              key={skill.name}
              ref={(el) => { itemRefs.current[item.index] = el }}
              onClick={() => onSelect({ type: 'skill', skill })}
              className={cn(
                'flex min-h-[38px] w-full items-center gap-[8px] rounded-md px-[6px] py-[4px] text-left text-[#202020] transition-colors',
                selectedIndex === item.index ? 'bg-[#f7f7f7]' : 'hover:bg-[#f7f7f7]',
              )}
            >
              <div className='flex h-[20px] w-[20px] flex-shrink-0 items-center justify-center'>
                <Sparkles className='h-[16px] w-[16px] text-[#6c6c6c]' strokeWidth={1.9} />
              </div>
              <div className='flex-1 min-w-0'>
                <div className='truncate text-[13px] font-normal leading-[18px] text-[#202020]'>
                  {skill.name}
                </div>
                {skill.description && (
                  <div className='mt-[1px] truncate text-[10.5px] font-normal leading-[14px] text-[#9a9a9a]'>
                    {skill.description}
                  </div>
                )}
              </div>
              {skill.argument_hint && (
                <div className='shrink-0 rounded-md bg-[#f5f5f5] px-[6px] py-[2px] text-[10.5px] font-normal leading-[14px] text-[#8b8b8b]'>
                  {skill.argument_hint}
                </div>
              )}
            </button>
          )
        })}
      </div>
    </div>
  )
}
