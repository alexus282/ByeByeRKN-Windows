// Package install puts the app and its service on the machine and takes them off again. The
// window needs no administrator rights afterwards: only the service touches the adapter.
package install

import (
	"encoding/json"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// DefaultDir is %ProgramFiles%\ByeByeRKN.
func DefaultDir() string {
	return filepath.Join(os.Getenv("ProgramFiles"), "ByeByeRKN")
}

// ExeIn is the program inside an installation directory.
func ExeIn(dir string) string {
	return filepath.Join(dir, "ByeByeRKN.exe")
}

// PreviousOptions provides the same upgrade defaults to Setup and --install.
func PreviousOptions() Options {
	return restoreOptions(readInstallation())
}

func readInstallation() (string, string) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer key.Close()
	dir, _, _ := key.GetStringValue("InstallLocation")
	saved, _, _ := key.GetStringValue("SetupOptions")
	return dir, saved
}

// Location reads the install path without inferring any wizard choices.
func Location() string {
	dir, _ := readInstallation()
	if dir == "" {
		return DefaultDir()
	}
	return dir
}

func restoreOptions(dir, saved string) Options {
	if !filepath.IsAbs(dir) || filepath.Dir(dir) == dir {
		return Options{Dir: DefaultDir(), Choices: Choices{StartMenu: true, Launch: true}}
	}
	// 0.1.0 recorded the directory but only its shortcuts tell us which
	// boxes were checked. Launch left no trace, so retain its default.
	exists := func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.Mode().IsRegular()
	}
	legacy := Choices{StartMenu: exists(StartMenuShortcut()), Desktop: exists(DesktopShortcut()), Autostart: exists(AutostartShortcut()), Launch: true}
	choices := legacy
	if json.Unmarshal([]byte(saved), &choices) != nil {
		choices = legacy
	}
	return Options{Dir: dir, Choices: choices}
}

// DataDir holds the service's settings and logs: one WARP account per machine.
func DataDir() string {
	return filepath.Join(os.Getenv("ProgramData"), "ByeByeRKN")
}

// SettingsFile is the service's settings document.
func SettingsFile() string {
	return filepath.Join(DataDir(), "settings.json")
}

// StartMenuShortcut is the entry every user sees in the start menu.
func StartMenuShortcut() string {
	return filepath.Join(os.Getenv("ProgramData"), "Microsoft", "Windows", "Start Menu", "Programs", "ByeByeRKN.lnk")
}

// DesktopShortcut is on the public desktop, so it exists for every account.
func DesktopShortcut() string {
	dir := os.Getenv("PUBLIC")
	if dir == "" {
		dir = `C:\Users\Public`
	}
	return filepath.Join(dir, "Desktop", "ByeByeRKN.lnk")
}

// AutostartShortcut starts the window when the user signs in.
func AutostartShortcut() string {
	return filepath.Join(os.Getenv("ProgramData"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "ByeByeRKN.lnk")
}

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\ByeByeRKN`
