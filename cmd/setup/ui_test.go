package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/alexus282/ByeByeRKN-Windows/i18n"
	"github.com/alexus282/ByeByeRKN-Windows/install"
)

const testScale = 1.25

func TestLocalizedInstallerScreens(t *testing.T) {
	defer i18n.Set("ru")
	for _, lang := range []string{"ru", "en", "fa"} {
		i18n.Set(lang)
		in := newTestInstaller()
		save(t, render(t, in, 640, 600), "setup-form-"+lang)
		save(t, render(t, in, 560, 520), "setup-small-"+lang)
		save(t, render(t, in, 560, 560), "setup-mid-"+lang)
		in.errText = errPath.Error()
		save(t, render(t, in, 560, 520), "setup-error-"+lang)
		in.errText = ""
		in.language.Open()
		save(t, render(t, in, 560, 520), "setup-menu-"+lang)
		in.done = true
		in.resultDir = `C:\Program Files\ByeByeRKN`
		save(t, render(t, in, 640, 600), "setup-done-"+lang)
	}
}

func render(t *testing.T, in *installer, widthDp, heightDp int) *image.RGBA {
	t.Helper()
	size := image.Pt(int(float32(widthDp)*testScale), int(float32(heightDp)*testScale))
	win, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skipf("no GPU for headless rendering: %v", err)
	}
	defer win.Release()
	var router input.Router
	ops := new(op.Ops)
	now := time.Now()
	for frame := range 2 {
		ops.Reset()
		gtx := layout.Context{
			Ops: ops, Source: router.Source(),
			Metric:      unit.Metric{PxPerDp: testScale, PxPerSp: testScale},
			Now:         now.Add(time.Duration(frame) * time.Second),
			Constraints: layout.Exact(size),
		}
		in.layout(gtx)
	}
	if err := win.Frame(ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := win.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	return img
}

func save(t *testing.T, img image.Image, name string) {
	dir := os.Getenv("BBR_SCREENSHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

func newTestInstaller() *installer {
	return newInstaller(install.Options{Dir: "C:\\Program Files\\ByeByeRKN", Choices: install.Choices{StartMenu: true, Launch: true}})
}

func TestInstallerRestoresChoices(t *testing.T) {
	opts := install.Options{Dir: t.TempDir(), Choices: install.Choices{Desktop: true, Autostart: true}}
	in := newInstaller(opts)
	if in.dir.Text() != opts.Dir || in.launch || in.startMenu || !in.desktop || !in.autostart {
		t.Fatal("wizard did not restore the previous choices")
	}
}

func TestInstallerScreens(t *testing.T) {
	in := newTestInstaller()
	save(t, render(t, in, 640, 600), "setup-form")

	in.mu.Lock()
	in.done = true
	in.resultDir = `C:\Program Files\ByeByeRKN`
	in.mu.Unlock()
	save(t, render(t, in, 640, 600), "setup-done")

	in = newTestInstaller()
	in.mu.Lock()
	in.installing = true
	in.mu.Unlock()
	save(t, render(t, in, 640, 600), "setup-installing")
}

func TestPathValidation(t *testing.T) {
	in := newTestInstaller()
	for _, dir := range []string{"relative\\folder", `C:\`, `\\server\share`} {
		if err := in.runInstall(dir, install.Choices{StartMenu: true}); err == nil {
			t.Fatalf("%q must be rejected before the payload is touched", dir)
		}
	}
}

func TestExpandEnv(t *testing.T) {
	t.Setenv("BBR_SETUP_TEST", `D:\Apps`)
	if got := expandEnv(`%BBR_SETUP_TEST%\ByeByeRKN`); got != `D:\Apps\ByeByeRKN` {
		t.Fatalf("got %q", got)
	}
	if got := expandEnv(`C:\NoVariables`); got != `C:\NoVariables` {
		t.Fatalf("got %q", got)
	}
	if got := normalizeDir(` "%BBR_SETUP_TEST%\ByeByeRKN" `); got != `D:\Apps\ByeByeRKN` {
		t.Fatalf("normalizeDir got %q", got)
	}
}

func TestInstallerLanguageInput(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	defer i18n.Set("ru")
	i18n.Set("ru")
	in := newTestInstaller()
	var router input.Router
	gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Constraints: layout.Exact(image.Pt(560, 520)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	frame := func() {
		gtx.Reset()
		gtx.Now = time.Now()
		in.layout(gtx)
		router.Frame(gtx.Ops)
	}
	click := func(x, y float32) {
		at := f32.Pt(x, y)
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
		frame()
	}
	press := func(name key.Name) {
		router.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
		frame()
	}
	frame()
	click(470, 40)
	if i18n.Language() != "ru" {
		t.Fatal("opening changed language")
	}
	click(470, 128)
	if i18n.Language() != "en" {
		t.Fatalf("expected English, got %s", i18n.Language())
	}
	click(470, 40)
	click(60, 260)
	if in.desktop {
		t.Fatal("click outside passed through to the form")
	}
	click(60, 260)
	if !in.desktop {
		t.Fatal("click outside did not dismiss dropdown")
	}
	click(470, 40)
	press(key.NameEscape)
	click(60, 260)
	if in.desktop {
		t.Fatal("Escape did not dismiss dropdown")
	}
	click(470, 40)
	press(key.NameDownArrow)
	press(key.NameReturn)
	if i18n.Language() != "fa" {
		t.Fatalf("keyboard: got %s", i18n.Language())
	}
	click(90, 40)
	click(90, 91)
	if i18n.Language() != "ru" {
		t.Fatalf("RTL: got %s", i18n.Language())
	}
	if !in.startMenu || in.desktop || in.autostart || !in.launch {
		t.Fatal("changing language changed installer choices")
	}
}
