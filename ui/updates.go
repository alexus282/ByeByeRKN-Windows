package ui

import (
	"fmt"

	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
	"golang.org/x/sys/windows"

	"github.com/alexus282/ByeByeRKN-Windows/update"
)

var icUpdate = mustIcon(icons.ActionSystemUpdateAlt)

// Only the window goroutine reads or changes this state.
type updateState struct {
	banner, check, release            widget.Clickable
	version                           string
	checking, manual, failed, checked bool
}

func (s *updateState) title() string {
	return fmt.Sprintf("Доступна версия %s", s.version)
}

func (u *UI) checkUpdates(manual bool) {
	s := &u.updates
	s.manual = s.manual || manual
	if s.checking {
		return
	}
	s.checking = true
	go func() {
		version, err := update.Check(Version, manual)
		u.post(func() {
			// A click during the startup cache read still requests a fresh check.
			s.checking = false
			if !manual && s.manual {
				u.checkUpdates(true)
				return
			}
			s.manual = false
			s.checked = err == nil
			s.failed = err != nil && manual
			if err == nil || version != "" {
				s.version = version
			}
			if s.failed {
				u.toast("Не удалось проверить обновления")
			}
		})
	}()
}

func (u *UI) updateRow(gtx C) D {
	s := &u.updates
	r := row{title: "Проверить обновления", summary: "GitHub Releases", trail: trailArrow}
	switch {
	case s.checking:
		r.summary = "Проверяю обновления…"
	case s.version != "":
		r.summary = s.title()
	case s.failed:
		r.summary = "Не удалось проверить обновления"
	case s.checked:
		r.summary = "Обновлений нет"
	}
	return r.layout(gtx, u.th, &s.check, nil)
}

func (u *UI) openRelease() {
	go func() {
		url, _ := windows.UTF16PtrFromString(update.Latest)
		if err := windows.ShellExecute(0, nil, url, nil, nil, windows.SW_SHOWNORMAL); err != nil {
			u.post(func() { u.toast("Не удалось открыть GitHub") })
		}
	}()
}
