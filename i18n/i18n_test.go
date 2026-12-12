package i18n

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func TestCatalogs(t *testing.T) {
	for key, value := range languages["en"].values {
		fa, ok := languages["fa"].values[key]
		if !ok || value == "" || fa == "" {
			t.Errorf("missing translation: %q", key)
		}
		for _, translated := range []string{value, fa} {
			if !reflect.DeepEqual(directive.FindAllString(key, -1), directive.FindAllString(translated, -1)) {
				t.Errorf("format directives changed: %q => %q", key, translated)
			}
		}
	}
	if len(languages["en"].values) != len(languages["fa"].values) {
		t.Fatal("catalog key counts differ")
	}
}

// Catch untranslated new labels and service messages while allowing native
// language names in the selector and the PowerShell shortcut script.
func TestSourceCoverage(t *testing.T) {
	for _, dir := range []string{"ui", "cmd/setup", "internal/langmenu", "engine", "install", "control", "winsvc"} {
		files, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if dir == "ui" {
			files = append(files, filepath.Join("..", "main.go"))
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(node ast.Node) bool {
				lit, ok := node.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.ContainsFunc(value, func(r rune) bool { return unicode.In(r, unicode.Cyrillic) }) {
					return true
				}
				if value == "Русский" {
					return true
				}
				for lang, c := range languages {
					if _, ok := c.values[value]; !ok {
						t.Errorf("%s: %s missing %q", path, lang, value)
					}
				}
				return true
			})
		}
	}
}

func TestTranslation(t *testing.T) {
	defer Set("ru")
	for _, tc := range []struct{ lang, source, want string }{
		{"ru", "Подключено", "Подключено"},
		{"en", "Сканирую QUIC: 12/32, ответили 3", "Scanning QUIC: 12/32, 3 responded"},
		{"fa", "Подключиться", "اتصال"},
		{"fa", "Сканирую QUIC: 12/32, ответили 3", "در حال اسکن QUIC: 12/32، 3 پاسخ"},
		{"en", "Подключаюсь: 162.159.192.7:2408 · QUIC", "Connecting: 162.159.192.7:2408 · QUIC"},
		{"en", "соединение потеряно: нет входящего трафика", "Connection lost: No incoming traffic"},
		{"en", "Подключаюсь: [2606:4700::1]:2408 · QUIC\nПовторю автоматически.", "Connecting: [2606:4700::1]:2408 · QUIC\nWill retry automatically."},
		{"en", "Вручную: маскировка Усиленная", "Manual: obfuscation Heavy"},
		{"en", "2.0 КБ", "2.0 KB"},
		{"en", "ByeByeRKN\nПодключено · Франкфурт", "ByeByeRKN\nConnected · Frankfurt"},
		{"fa", "[2606:4700::1]:2408", "[2606:4700::1]:2408"},
	} {
		Set(tc.lang)
		if got := strings.NewReplacer("\u2066", "", "\u2069", "").Replace(T(tc.source)); got != tc.want {
			t.Errorf("%s: %q => %q, want %q", tc.lang, tc.source, got, tc.want)
		}
	}
	for _, lang := range []string{"ru", "en", "fa"} {
		Set(lang)
		if RTL() != (lang == "fa") {
			t.Errorf("wrong direction for %s", lang)
		}
		if got := T("byebyerkn.conf"); got != "byebyerkn.conf" {
			t.Fatal(got)
		}
	}
	Set("fa")
	if got := T("Сканирую QUIC: 12/32, ответили 3"); !strings.Contains(got, "\u2066QUIC: 12/32\u2069") {
		t.Fatalf("technical run must preserve its LTR order: %q", got)
	}
}

func TestPreference(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	args := os.Args
	defer func() { os.Args = args; Set("ru") }()
	os.Args = []string{"test"}
	if err := Save("fa"); err != nil {
		t.Fatal(err)
	}
	Set("en")
	Load()
	if Language() != "fa" {
		t.Fatal("preference did not survive reload")
	}
	os.Args = []string{"test", "--lang=en"}
	Load()
	if Language() != "en" {
		t.Fatal("command override ignored")
	}
	os.Args = []string{"test"}
	Load()
	if Language() != "fa" {
		t.Fatal("temporary override overwrote saved preference")
	}
	if err := Save("invalid"); err == nil || Language() != "fa" {
		t.Fatal("invalid language accepted")
	}
	path, err := preferencePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	Load()
	if !Valid(Language()) {
		t.Fatal("invalid persisted language did not fall back")
	}
	if !strings.Contains(fmt.Sprint(Locale()), Language()) {
		t.Fatal("locale does not match language")
	}
}
