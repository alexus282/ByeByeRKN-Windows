// Package langmenu provides the same language picker in Setup and Settings.
package langmenu

import (
	"image"
	"image/color"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/alexus282/ByeByeRKN-Windows/i18n"
)

var languages = [...]struct{ code, name string }{
	{"ru", "Русский"}, {"en", "English"}, {"fa", "فارسی"},
}

var (
	globe = icon(icons.ActionLanguage)
	down  = icon(icons.NavigationExpandMore)
	up    = icon(icons.NavigationExpandLess)
	check = icon(icons.NavigationCheck)
)

func icon(data []byte) *widget.Icon {
	i, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return i
}

type Menu struct {
	trigger, outside widget.Clickable
	items            [len(languages)]widget.Clickable
	open             bool
	cursor           int
}

// Open highlights the current language without changing the saved preference.
func (m *Menu) Open() {
	m.open = true
	for i, l := range languages {
		if l.code == i18n.Language() {
			m.cursor = i
		}
	}
}

// Update runs at the window root before layout, so a change applies to the
// entire frame and clicking outside the popup cannot activate a control below.
func (m *Menu) Update(gtx layout.Context) string {
	if m.trigger.Clicked(gtx) {
		if m.open {
			m.open = false
			return languages[m.cursor].code
		}
		m.Open()
		gtx.Execute(key.FocusCmd{Tag: &m.trigger})
	}
	if !m.open {
		return ""
	}
	if m.outside.Clicked(gtx) {
		m.open = false
		return ""
	}
	for i := range m.items {
		if m.items[i].Clicked(gtx) {
			m.open = false
			return languages[i].code
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameDownArrow}, key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameTab, Optional: key.ModShift})
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NameEscape, key.NameTab:
			m.open = false
			return ""
		case key.NameDownArrow:
			m.cursor = (m.cursor + 1) % len(languages)
		case key.NameUpArrow:
			m.cursor = (m.cursor + len(languages) - 1) % len(languages)
		}
	}
	// Register the dismiss area above the form but below the deferred menu.
	cover := op.Record(gtx.Ops)
	m.outside.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} })
	op.Defer(gtx.Ops, cover.Stop())
	return ""
}

func (m *Menu) Layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	size := image.Pt(gtx.Dp(146), gtx.Dp(38))
	gtx.Constraints = layout.Exact(size)
	dims := m.trigger.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.DescriptionOp(i18n.T("Язык интерфейса")).Add(gtx.Ops)
		bg := color.NRGBA{0x2a, 0x2a, 0x30, 255}
		edge := color.NRGBA{0x49, 0x49, 0x51, 255}
		fg := th.Fg
		arrow := down
		if m.trigger.Hovered() {
			bg = color.NRGBA{0x38, 0x38, 0x40, 255}
		}
		if m.open {
			arrow = up
		}
		if m.open || gtx.Focused(&m.trigger) {
			edge = th.ContrastBg
		}
		if !gtx.Enabled() {
			fg.A = 128
		}
		return panel(gtx, bg, edge, func(gtx layout.Context) layout.Dimensions {
			return line(gtx, th, i18n.LanguageName(), fg, globe, arrow)
		})
	})
	if m.open {
		// A deferred operation keeps the button position but escapes card/list clipping.
		rec := op.Record(gtx.Ops)
		offset := op.Offset(image.Pt(0, size.Y+gtx.Dp(5))).Push(gtx.Ops)
		rowHeight, pad := gtx.Dp(38), gtx.Dp(4)
		size.Y = len(languages)*rowHeight + 2*pad
		gtx.Constraints = layout.Exact(size)
		panel(gtx, color.NRGBA{0x25, 0x25, 0x2b, 255}, color.NRGBA{0x50, 0x50, 0x58, 255}, func(gtx layout.Context) layout.Dimensions {
			for i, lang := range languages {
				item := &m.items[i]
				pos := op.Offset(image.Pt(pad, pad+i*rowHeight)).Push(gtx.Ops)
				gtx.Constraints = layout.Exact(image.Pt(size.X-2*pad, rowHeight))
				item.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					fg := th.Fg
					var mark *widget.Icon
					if lang.code == i18n.Language() {
						fg = th.ContrastBg
						mark = check
					}
					if item.Hovered() || i == m.cursor {
						rect := image.Rectangle{Max: gtx.Constraints.Max}
						paint.FillShape(gtx.Ops, color.NRGBA{0x37, 0x37, 0x40, 255}, clip.UniformRRect(rect, gtx.Dp(6)).Op(gtx.Ops))
					}
					return line(gtx, th, lang.name, fg, nil, mark)
				})
				pos.Pop()
			}
			return layout.Dimensions{Size: size}
		})
		offset.Pop()
		op.Defer(gtx.Ops, rec.Stop())
	}
	return dims
}

func panel(gtx layout.Context, bg, edge color.NRGBA, w layout.Widget) layout.Dimensions {
	rect := image.Rectangle{Max: gtx.Constraints.Max}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, gtx.Dp(10)).Op(gtx.Ops))
	return widget.Border{Color: edge, Width: 1, CornerRadius: 10}.Layout(gtx, w)
}

func line(gtx layout.Context, th *material.Theme, name string, fg color.NRGBA, left, right *widget.Icon) layout.Dimensions {
	if gtx.Enabled() {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	draw := func(icon *widget.Icon) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			if icon == nil {
				return layout.Dimensions{}
			}
			side := gtx.Dp(19)
			gtx.Constraints = layout.Exact(image.Pt(side, side))
			return icon.Layout(gtx, fg)
		}
	}
	return layout.Inset{Left: 11, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		label := material.Label(th, 15, name)
		label.Color = fg
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(draw(left)),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if left == nil {
					gtx.Constraints.Min.Y = 0
					return label.Layout(gtx)
				}
				return layout.Center.Layout(gtx, label.Layout)
			}),
			layout.Rigid(draw(right)),
		)
	})
}
