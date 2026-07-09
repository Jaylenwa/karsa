export type PermissionProfileTone = 'default' | 'autoReview' | 'fullAccess'

export function normalizePermissionProfile(profile?: string | null): PermissionProfileTone {
  if (profile === 'autoReview' || profile === 'fullAccess') return profile
  return 'default'
}

export function getPermissionTone(_profile?: string | null) {
  return {
    border: 'border-slate-500/25',
    borderStrong: 'border-slate-500/35',
    borderSubtle: 'border-slate-500/10',
    bg: 'bg-slate-500/[0.06]',
    bgSoft: 'bg-slate-500/10',
    bgSolid: 'bg-slate-600',
    bgAction: 'bg-slate-600 hover:bg-slate-500',
    bgActionSoft: 'bg-slate-500/10 hover:bg-slate-500/20',
    gradient: 'bg-gradient-to-b from-slate-500/[0.06] to-transparent',
    icon: 'text-slate-600/80',
    text: 'text-slate-700/80',
    actionText: 'text-slate-600/80',
    shadow: 'shadow-slate-600/20 hover:shadow-slate-500/25',
    pulseBorder: ['rgba(100, 116, 139, 0.25)', 'rgba(100, 116, 139, 0.5)', 'rgba(100, 116, 139, 0.25)'],
    pulseShadow: ['0 0 15px rgba(100, 116, 139, 0.08)', '0 0 25px rgba(100, 116, 139, 0.18)', '0 0 15px rgba(100, 116, 139, 0.08)'],
  }
}
