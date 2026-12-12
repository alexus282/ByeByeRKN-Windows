package install

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUninstallPreservesUnrelatedFiles(t *testing.T) {
	for _, mode := range []string{"install", "machine", "user"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			owned := map[string][]string{
				"install": {"ByeByeRKN.exe", "wintun.dll"},
				"user":    {"settings.json", "language", "updates.json", "catalog.json.sig"},
				"machine": {"settings.json", "settings.json.tmp", "service.log", "client.sid"},
			}[mode]
			keep := []string{"unrelated.txt", filepath.Join("other", "notes.txt")}
			if err := os.Mkdir(filepath.Join(dir, "other"), 0700); err != nil {
				t.Fatal(err)
			}
			for _, name := range append(owned, keep...) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			if mode == "install" {
				err = removeInstallDir(dir)
			} else {
				err = removeDataFiles(dir, mode == "machine")
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range keep {
				if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != "fixture" {
					t.Fatalf("unrelated file %s changed: %v", name, err)
				}
			}
			for _, name := range owned {
				if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Fatalf("left %s: %v", name, err)
				}
			}
		})
	}
}

func TestSamePathIgnoresCaseAndRelativeParts(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "ByeByeRKN.exe")
	b := filepath.Join(dir, ".", "BYEBYERKN.EXE")
	if !samePath(a, b) {
		t.Fatalf("%q and %q are the same file on Windows", a, b)
	}
	if samePath(a, filepath.Join(dir, "other.exe")) {
		t.Fatal("different files reported as equal")
	}
}

// The shortcut is created by PowerShell, where a single quote would end the string.
func TestPowerShellPathEscaping(t *testing.T) {
	if got := quotePowerShell(`C:\O'Brien\ByeByeRKN.exe`); got != `C:\O''Brien\ByeByeRKN.exe` {
		t.Fatalf("got %q", got)
	}
}

func TestInstallRejectsDriveRootBeforeTouchingTheSystem(t *testing.T) {
	source := t.TempDir()
	for _, name := range []string{"ByeByeRKN.exe", "wintun.dll"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Install(Options{Dir: `C:\`, SourceDir: source}); err == nil {
		t.Fatal("installing into the drive root must be rejected")
	}
}

func TestInstallPathsStayUnderProgramFilesAndProgramData(t *testing.T) {
	for name, path := range map[string]string{"exe": ExeIn(DefaultDir()), "data": SettingsFile(), "shortcut": StartMenuShortcut()} {
		if !filepath.IsAbs(path) {
			t.Fatalf("%s is not absolute: %q", name, path)
		}
		if strings.ContainsAny(path, "\r\n") {
			t.Fatalf("%s has a line break: %q", name, path)
		}
	}
}

func TestRestoreOptions(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"ProgramData", "ProgramFiles", "PUBLIC"} {
		t.Setenv(name, filepath.Join(root, name))
	}
	dir := filepath.Join(root, "custom")
	for _, path := range []string{DesktopShortcut(), AutostartShortcut()} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := restoreOptions("", ""); got.Dir != DefaultDir() || got.Choices != (Choices{StartMenu: true, Launch: true}) {
		t.Fatalf("first install: %+v", got)
	}
	legacy := Choices{Desktop: true, Autostart: true, Launch: true}
	for _, saved := range []string{"", "{", "{\"Desktop\":false,\"Launch\":42}"} {
		if got := restoreOptions(dir, saved); got.Dir != dir || got.Choices != legacy {
			t.Fatalf("legacy: %+v", got)
		}
	}
	for _, want := range []Choices{{}, {StartMenu: true}, {Desktop: true, Launch: true}, {Autostart: true}} {
		data, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if got := restoreOptions(dir, string(data)); got.Dir != dir || got.Choices != want {
			t.Fatalf("saved %+v, restored %+v", want, got)
		}
	}
}
