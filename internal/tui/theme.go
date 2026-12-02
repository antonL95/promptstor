package tui

import (
	"image/color"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

const (
	cursorMark  = "▌"
	pillColumns = 9
)

type palette struct {
	indigo, fuchsia, green, yellow, red, gray, cream, ink, chip color.Color
}

func paletteFor(dark bool) palette {
	pick := lipgloss.LightDark(dark)
	return palette{
		indigo:  pick(lipgloss.Color("#5A56E0"), lipgloss.Color("#7571F9")),
		fuchsia: pick(lipgloss.Color("#D44FC1"), lipgloss.Color("#F780E2")),
		green:   pick(lipgloss.Color("#02A877"), lipgloss.Color("#02BF87")),
		yellow:  pick(lipgloss.Color("#B58400"), lipgloss.Color("#F5C451")),
		red:     pick(lipgloss.Color("#D93A62"), lipgloss.Color("#ED567A")),
		gray:    lipgloss.Color("243"),
		cream:   lipgloss.Color("#FFFDF5"),
		ink:     lipgloss.Color("#1A1A1F"),
		chip:    pick(lipgloss.Color("254"), lipgloss.Color("#2E2D36")),
	}
}

type styles struct {
	palette
	title, gray, bar, chip, chipText, done, answer lipgloss.Style
}

func stylesFor(dark bool) styles {
	colours := paletteFor(dark)
	plain := lipgloss.NewStyle()
	return styles{
		palette:  colours,
		title:    plain.Foreground(colours.indigo).Bold(true),
		gray:     plain.Foreground(colours.gray),
		bar:      plain.Foreground(colours.cream).Background(colours.indigo),
		chip:     plain.Background(colours.chip),
		chipText: plain.Foreground(colours.gray),
		done:     plain.Foreground(colours.green),
		answer:   plain.Foreground(colours.indigo),
	}
}

func pill(text string, bg color.Color) string {
	return pillOf(text, bg, pillColumns)
}

func pillOf(text string, bg color.Color, columns int) string {
	return lipgloss.NewStyle().
		Background(bg).
		Foreground(inkOn(bg)).
		Bold(true).
		Width(columns).
		Align(lipgloss.Center).
		Render(text)
}

func inkOn(bg color.Color) color.Color {
	for _, colours := range []palette{paletteFor(true), paletteFor(false)} {
		if bg == colours.green || bg == colours.yellow {
			return colours.ink
		}
	}
	return paletteFor(true).cream
}

type chip struct{ key, does string }

func helpLine(s styles, padded bool, chips []chip) string {
	key := s.chip
	if padded {
		key = key.Padding(0, 1)
	}
	parts := make([]string, len(chips))
	for at, c := range chips {
		parts[at] = key.Render(c.key) + " " + s.chipText.Render(c.does)
	}
	return strings.Join(parts, "  ")
}

func listTheme(current func() styles) huh.Theme {
	return huh.ThemeFunc(func(bool) *huh.Styles {
		s := current()
		t := huh.ThemeBase(true)
		plain := lipgloss.NewStyle()
		field := &t.Focused
		field.Base = plain
		field.Card = plain
		field.Title = s.title
		field.Description = s.gray.MarginBottom(1)
		field.ErrorIndicator = plain.Foreground(s.red).SetString(" *")
		field.ErrorMessage = plain.Foreground(s.red)
		field.SelectSelector = plain.SetString(cursorMark + " ")
		field.MultiSelectSelector = plain.SetString(cursorMark + " ")
		field.SelectedOption = plain
		field.UnselectedOption = plain
		field.Option = plain
		field.SelectedPrefix = plain.Foreground(s.green).SetString("◉ ")
		field.UnselectedPrefix = s.gray.SetString("○ ")
		field.PrevIndicator = plain.Foreground(s.fuchsia).MarginRight(1).SetString("‹")
		field.NextIndicator = plain.Foreground(s.fuchsia).MarginLeft(1).SetString("›")
		button := plain.Padding(0, 1).MarginRight(1)
		field.FocusedButton = button.Foreground(s.cream).Background(s.indigo).
			Transform(func(label string) string { return cursorMark + " " + label })
		field.BlurredButton = button.Transform(func(label string) string { return "  " + label })
		field.TextInput.Prompt = plain.Foreground(s.fuchsia)
		field.TextInput.Cursor = plain.Foreground(s.fuchsia)
		field.TextInput.Placeholder = s.gray
		t.Blurred = t.Focused
		t.Group.Title = s.title
		t.Group.Description = s.gray.MarginBottom(1)
		return t
	})
}

func confirmTheme(current func() styles) huh.Theme {
	list := listTheme(current)
	return huh.ThemeFunc(func(dark bool) *huh.Styles {
		t := list.Theme(dark)
		t.Focused.Description = current().gray
		t.Blurred.Description = current().gray
		return t
	})
}

func reviewTheme(current func() styles) huh.Theme {
	list := listTheme(current)
	return huh.ThemeFunc(func(dark bool) *huh.Styles {
		t := list.Theme(dark)
		t.Focused.SelectedOption = current().bar.Padding(0, 1)
		t.Focused.PrevIndicator = t.Focused.PrevIndicator.UnsetMarginRight()
		t.Focused.NextIndicator = t.Focused.NextIndicator.UnsetMarginLeft()
		return t
	})
}

func pickTheme(current func() styles) huh.Theme {
	list := listTheme(current)
	return huh.ThemeFunc(func(dark bool) *huh.Styles {
		s := current()
		t := list.Theme(dark)
		t.Focused.SelectedOption = s.bar.Padding(0, 1)
		t.Blurred.SelectedOption = lipgloss.NewStyle().Padding(0, 1)
		t.Blurred.Title = lipgloss.NewStyle().Bold(true)
		t.Blurred.PrevIndicator = lipgloss.NewStyle().MarginRight(1).SetString(" ")
		t.Blurred.NextIndicator = lipgloss.NewStyle().MarginLeft(1).SetString(" ")
		return t
	})
}
