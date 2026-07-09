//go:build !darwin && !windows

package app

import (
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
)

// revealInFileManager opens the containing folder in the default file manager.
// It first tries the freedesktop FileManager1 D-Bus interface (which selects the
// item, like Finder/Explorer), falling back to opening the parent directory.
func revealInFileManager(filePath string) error {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	uri := fileURI(abs)
	if dbus, lookErr := exec.LookPath("dbus-send"); lookErr == nil {
		err := exec.Command(dbus,
			"--session",
			"--dest=org.freedesktop.FileManager1",
			"--type=method_call",
			"/org/freedesktop/FileManager1",
			"org.freedesktop.FileManager1.ShowItems",
			"array:string:"+uri,
			"string:",
		).Run()
		if err == nil {
			return nil
		}
	}
	if xdg, lookErr := exec.LookPath("xdg-open"); lookErr == nil {
		return exec.Command(xdg, filepath.Dir(abs)).Run()
	}
	return fmt.Errorf("no file manager found (install xdg-utils)")
}

func fileURI(filePath string) string {
	return (&url.URL{Scheme: "file", Path: filePath}).String()
}

// moveToTrash moves the file to the trash using gio (glib) or trash-cli.
func moveToTrash(filePath string) error {
	if gio, err := exec.LookPath("gio"); err == nil {
		if runErr := exec.Command(gio, "trash", filePath).Run(); runErr == nil {
			return nil
		}
	}
	if trash, err := exec.LookPath("trash"); err == nil {
		return exec.Command(trash, filePath).Run()
	}
	return fmt.Errorf("no trash utility found (install gvfs/gio or trash-cli)")
}
