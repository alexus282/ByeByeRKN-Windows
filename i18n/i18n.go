// Package i18n localizes presentation text. The service protocol and diagnostic
// source strings remain stable; each user's window chooses its own language.
package i18n

import (
	"embed"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"unicode"
)

//go:embed en.json fa.json
var catalogs embed.FS

type catalog struct {
	rtl      bool
	values   map[string]string
	replacer *strings.Replacer
	patterns []pattern
}
type pattern struct {
	re    *regexp.Regexp
	parts []string
}

var current atomic.Value
var languages = map[string]*catalog{}
var directive = regexp.MustCompile(`%[-+0-9.#]*[sdqvfw]`)
var latinRun = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9:./\[\]_%+@()\- ,]*[A-Za-z0-9)\]]|[A-Za-z0-9]`)

func init() {
	for _, lang := range []string{"en", "fa"} {
		data, _ := catalogs.ReadFile(lang + ".json")
		c := &catalog{rtl: lang == "fa"}
		if err := json.Unmarshal(data, &c.values); err != nil {
			panic(err)
		}
		keys := make([]string, 0, len(c.values))
		for key := range c.values {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			if len(keys[i]) == len(keys[j]) {
				return keys[i] < keys[j]
			}
			return len(keys[i]) > len(keys[j])
		})
		var pairs []string
		for _, key := range keys {
			value := c.values[key]
			if directive.MatchString(key) {
				parts := directive.Split(key, -1)
				expr := "(?s)^" + regexp.QuoteMeta(parts[0])
				for _, part := range parts[1:] {
					expr += "(.+?)" + regexp.QuoteMeta(part)
				}
				c.patterns = append(c.patterns, pattern{regexp.MustCompile(expr + "$"), directive.Split(value, -1)})
			} else {
				pairs = append(pairs, key, value)
			}
		}
		c.replacer = strings.NewReplacer(pairs...)
		languages[lang] = c
	}
	current.Store("ru")
}

func Language() string       { return current.Load().(string) }
func Valid(lang string) bool { return lang == "ru" || lang == "en" || lang == "fa" }
func Set(lang string) {
	if !Valid(lang) {
		lang = "en"
	}
	current.Store(lang)
}
func RTL() bool { return Language() == "fa" }
func LanguageName() string {
	switch Language() {
	case "ru":
		return "Русский"
	case "fa":
		return "فارسی"
	default:
		return "English"
	}
}

// T also accepts formatted service events and composed labels. Only call it at
// presentation boundaries, never on exported configurations or protocol data.
func T(s string) string {
	c := languages[Language()]
	if c == nil {
		return s
	}
	s = c.translate(s, 0)
	if c.rtl && strings.ContainsFunc(s, func(r rune) bool { return unicode.In(r, unicode.Arabic) }) {
		// Keep complete technical runs (including ratios such as 12/32) LTR.
		s = latinRun.ReplaceAllString(s, "\u2066${0}\u2069")
	}
	return s
}
func (c *catalog) translate(s string, depth int) string {
	if value, ok := c.values[s]; ok {
		return value
	}
	if strings.Contains(s, "\n") {
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			lines[i] = c.translate(line, depth)
		}
		return c.replacer.Replace(strings.Join(lines, "\n"))
	}
	if depth < 8 {
		for _, p := range c.patterns {
			if matches := p.re.FindStringSubmatch(s); matches != nil {
				var b strings.Builder
				b.WriteString(p.parts[0])
				for i, match := range matches[1:] {
					b.WriteString(c.translate(match, depth+1))
					b.WriteString(p.parts[i+1])
				}
				return b.String()
			}
		}
	}
	return c.replacer.Replace(s)
}

func preferencePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ByeByeRKN", "language"), nil
}

// Load chooses an explicit --lang= override, a per-user preference, then Windows'
// UI language. It is called by interactive executables, never by the service.
func Load() {
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "--lang=") && Valid(strings.TrimPrefix(arg, "--lang=")) {
			Set(strings.TrimPrefix(arg, "--lang="))
			return
		}
	}
	if path, err := preferencePath(); err == nil {
		if data, err := os.ReadFile(path); err == nil && Valid(strings.TrimSpace(string(data))) {
			Set(strings.TrimSpace(string(data)))
			return
		}
	}
	Set(systemLanguage())
}

func Save(lang string) error {
	if !Valid(lang) {
		return os.ErrInvalid
	}
	path, err := preferencePath()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(path, []byte(lang+"\n"), 0600); err != nil {
		return err
	}
	Set(lang)
	return nil
}
