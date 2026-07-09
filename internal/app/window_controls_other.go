//go:build !darwin

package app

import wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

func (a *App) ToggleTitlebarMaximise() {
	if a.ctx != nil {
		wailsRuntime.WindowToggleMaximise(a.ctx)
	}
}

func (a *App) AlignTrafficLights() {}
