import { ToggleTitlebarMaximise as toggleNativeTitlebarMaximise } from '@/wailsjs/go/app/App'
import { WindowToggleMaximise } from '@/wailsjs/runtime/runtime'

export async function toggleTitlebarMaximise() {
  try {
    await toggleNativeTitlebarMaximise()
  } catch (error) {
    console.warn('Unable to use native titlebar maximise toggle, falling back to runtime toggle', error)
    WindowToggleMaximise()
  }
}
