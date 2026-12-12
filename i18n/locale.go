package i18n

import "gioui.org/io/system"

func Locale() system.Locale {
	l := system.Locale{Language: Language(), Direction: system.LTR}
	if RTL() {
		l.Direction = system.RTL
	}
	return l
}
