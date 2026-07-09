import { Environment } from '@/wailsjs/runtime/runtime'

export type RuntimePlatform = 'darwin' | 'windows' | 'linux' | 'unknown'

export function getBrowserPlatform(): RuntimePlatform {
  if (typeof navigator === 'undefined') return 'unknown'

  const platform = `${navigator.platform || ''} ${navigator.userAgent || ''}`.toLowerCase()
  if (platform.includes('mac')) return 'darwin'
  if (platform.includes('win')) return 'windows'
  if (platform.includes('linux')) return 'linux'
  return 'unknown'
}

export async function getRuntimePlatform(): Promise<RuntimePlatform> {
  try {
    const env = await Environment()
    const platform = String(env?.platform || '').toLowerCase()
    if (platform.includes('darwin') || platform.includes('mac')) return 'darwin'
    if (platform.includes('windows') || platform.includes('win32')) return 'windows'
    if (platform.includes('linux')) return 'linux'
  } catch {
    return getBrowserPlatform()
  }

  return getBrowserPlatform()
}
