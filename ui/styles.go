package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/sumit/cliplay/theme"
)

// Styles holds all Lip Gloss v2 styles derived from the active Theme.
type Styles struct {
	Theme theme.Theme

	// Semantic color roles derived from Theme (never hardcoded in widgets).
	BG        color.Color
	Surface   color.Color
	Selection color.Color
	Accent    color.Color
	Accent2   color.Color // secondary accent / peak
	Dim       color.Color // dim borders, secondary metadata
	FG        color.Color
	BrightFG  color.Color
	Muted     color.Color
	Warning   color.Color
	Success   color.Color
	Error     color.Color
	Peak      color.Color
	Green     color.Color
	Yellow    color.Color
	Red       color.Color
	Blue      color.Color
	Magenta   color.Color
	Cyan      color.Color

	BrandBadge     lipgloss.Style
	DeckBox        lipgloss.Style
	PaneBox        lipgloss.Style
	PaneBoxFocused lipgloss.Style
	Header       lipgloss.Style
	Title        lipgloss.Style
	Subtle       lipgloss.Style
	VeryDim      lipgloss.Style
	AccentText   lipgloss.Style
	AccentBold   lipgloss.Style
	GreenText    lipgloss.Style
	WarningText  lipgloss.Style
	PeakText     lipgloss.Style
	ErrorText    lipgloss.Style
	Pill         lipgloss.Style
	PillActive   lipgloss.Style
	PillLive     lipgloss.Style
	Row          lipgloss.Style
	RowBright    lipgloss.Style
	RowSelected  lipgloss.Style
	RowActive    lipgloss.Style
	RowPlaying   lipgloss.Style
	KeyCap       lipgloss.Style
	KeyCapAccent lipgloss.Style
	Divider      lipgloss.Style

	// Lyrics distance-fade styles derived strictly from Theme BG and FG roles.
	LyricDist1      lipgloss.Style // ~70% brightness
	LyricDist2      lipgloss.Style // ~50% brightness
	LyricDist3      lipgloss.Style // ~35% brightness
	LyricDistFar    lipgloss.Style // very dim
	LyricWordDim    lipgloss.Style // unsung words inside enhanced LRC active line
	LyricInstrDim   lipgloss.Style // dim instrumental notes
	LyricInstrPulse lipgloss.Style // pulsing instrumental note
}

// NewStyles builds a Styles palette from t.
func NewStyles(t theme.Theme) Styles {
	s := Styles{
		Theme:     t,
		BG:        lipgloss.Color(t.BG),
		Surface:   lipgloss.Color(t.Surface),
		Selection: lipgloss.Color(t.Selection),
		Accent:    lipgloss.Color(t.Accent),
		Accent2:   lipgloss.Color(t.Peak),
		Dim:       lipgloss.Color(t.Selection),
		Peak:      lipgloss.Color(t.Peak),
		FG:        lipgloss.Color(t.FG),
		BrightFG:  lipgloss.Color(t.BrightFG),
		Muted:     lipgloss.Color(t.Muted),
		Warning:   lipgloss.Color(t.Yellow),
		Success:   lipgloss.Color(t.Green),
		Error:     lipgloss.Color(t.Red),
		Green:     lipgloss.Color(t.Green),
		Yellow:    lipgloss.Color(t.Yellow),
		Red:       lipgloss.Color(t.Red),
		Blue:      lipgloss.Color(t.Blue),
		Magenta:   lipgloss.Color(t.Magenta),
		Cyan:      lipgloss.Color(t.Cyan),
	}

	s.BrandBadge = lipgloss.NewStyle().
		Foreground(s.BG).
		Background(s.Accent).
		Bold(true).
		Padding(0, 1)

	s.DeckBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Dim).
		Padding(0, 1)

	s.PaneBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Dim).
		Padding(0, 1)

	s.PaneBoxFocused = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Accent).
		Padding(0, 1)

	s.Header = lipgloss.NewStyle().
		Bold(true).
		Foreground(s.BrightFG)

	s.Title = lipgloss.NewStyle().
		Bold(true).
		Foreground(s.Accent)

	s.Subtle = lipgloss.NewStyle().
		Foreground(s.Muted)

	s.VeryDim = lipgloss.NewStyle().
		Foreground(s.Muted).
		Faint(true)

	s.AccentText = lipgloss.NewStyle().
		Foreground(s.Accent)

	s.AccentBold = lipgloss.NewStyle().
		Foreground(s.Accent).
		Bold(true)

	s.GreenText = lipgloss.NewStyle().
		Foreground(s.Success)

	s.WarningText = lipgloss.NewStyle().
		Foreground(s.Warning)

	s.PeakText = lipgloss.NewStyle().
		Foreground(s.Accent2)

	s.ErrorText = lipgloss.NewStyle().
		Foreground(s.Error).
		Bold(true)

	s.Pill = lipgloss.NewStyle().
		Foreground(s.Muted).
		Background(s.Surface).
		Padding(0, 1)

	s.PillActive = lipgloss.NewStyle().
		Foreground(s.BG).
		Background(s.Accent).
		Bold(true).
		Padding(0, 1)

	s.PillLive = lipgloss.NewStyle().
		Foreground(s.Green).
		Bold(true)

	s.Row = lipgloss.NewStyle().
		Foreground(s.FG)

	s.RowBright = lipgloss.NewStyle().
		Foreground(s.BrightFG)

	s.RowSelected = lipgloss.NewStyle().
		Foreground(s.BrightFG).
		Background(s.Selection).
		Bold(true)

	s.RowActive = lipgloss.NewStyle().
		Foreground(s.Accent).
		Background(s.Surface).
		Bold(true)

	s.RowPlaying = lipgloss.NewStyle().
		Foreground(s.Green).
		Bold(true)

	s.KeyCap = lipgloss.NewStyle().
		Foreground(s.Accent).
		Background(s.Surface).
		Padding(0, 1)

	s.KeyCapAccent = lipgloss.NewStyle().
		Foreground(s.BG).
		Background(s.Accent).
		Bold(true).
		Padding(0, 1)

	s.Divider = lipgloss.NewStyle().
		Foreground(s.Selection)

	// Blend Theme.BG -> Theme.FG for distance-based lyric fading so both dark and light
	// Omarchy themes fade smoothly without any hardcoded colors.
	bgRGB := parseHexRGB(t.BG)
	fgRGB := parseHexRGB(t.FG)
	s.LyricDist1 = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.70)))
	s.LyricDist2 = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.50)))
	s.LyricDist3 = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.35)))
	s.LyricDistFar = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.22)))
	s.LyricWordDim = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.52)))
	s.LyricInstrDim = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.30)))
	s.LyricInstrPulse = lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(bgRGB, fgRGB, 0.62)))

	return s
}
