package main

import (
	"os"
	"testing"

	"github.com/alexus282/ByeByeRKN-Windows/install"
)

func TestUpgradeOverrides(t *testing.T) {
	original := os.Args
	defer func() { os.Args = original }()
	previous := install.Options{Dir: "D:\\Apps\\ByeByeRKN", Choices: install.Choices{Desktop: true, Autostart: true}}
	opts := previous
	os.Args = []string{"ByeByeRKN.exe", "--install", "--quiet"}
	applyInstallArgs(&opts)
	if opts != previous {
		t.Fatalf("quiet install changed options: %+v", opts)
	}
	os.Args = append(os.Args, "--no-desktop", "--no-autostart", "--start-menu", "--dir", "D:\\New Path")
	applyInstallArgs(&opts)
	if opts.Dir != "D:\\New Path" || opts.Choices != (install.Choices{StartMenu: true}) {
		t.Fatalf("overrides: %+v", opts)
	}
	os.Args = []string{"ByeByeRKN.exe", "--install", "--desktop", "--autostart", "--no-start-menu"}
	applyInstallArgs(&opts)
	if opts.Choices != previous.Choices {
		t.Fatalf("overrides: %+v", opts)
	}
}
