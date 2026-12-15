package theme

import (
	"strings"
)

// Theme defines the color palette used across the cliplay TUI and visualizers.
type Theme struct {
	Name      string
	Mode      string // "dark" or "light"
	BG        string
	Surface   string
	Selection string
	Accent    string
	Peak      string
	FG        string
	BrightFG  string
	Muted     string
	Green     string
	Yellow    string
	Red       string
	Blue      string
	Magenta   string
	Cyan      string
}

var builtins = []Theme{
	{
		Name:      "Midnight",
		Mode:      "dark",
		BG:        "#0a0b17",
		Surface:   "#161627",
		Selection: "#2c2c40",
		Accent:    "#bda6ff",
		Peak:      "#ffab80",
		FG:        "#ceccdf",
		BrightFG:  "#f6f5ff",
		Muted:     "#82809b",
		Green:     "#92dfb5",
		Yellow:    "#f5d782",
		Red:       "#ff7b89",
		Blue:      "#8370fc",
		Magenta:   "#f193ca",
		Cyan:      "#7dcfff",
	},
	{
		Name:      "Winamp",
		Mode:      "dark",
		BG:        "#14141c",
		Surface:   "#1e1e2b",
		Selection: "#2d3548",
		Accent:    "#00e676",
		Peak:      "#ff5252",
		FG:        "#b0bec5",
		BrightFG:  "#eceff1",
		Muted:     "#607d8b",
		Green:     "#00e676",
		Yellow:    "#ffd740",
		Red:       "#ff5252",
		Blue:      "#40c4ff",
		Magenta:   "#e040fb",
		Cyan:      "#18ffff",
	},
	{
		Name:      "Tokyo Night",
		Mode:      "dark",
		BG:        "#1a1b26",
		Surface:   "#24283b",
		Selection: "#33467c",
		Accent:    "#7aa2f7",
		Peak:      "#ff9e64",
		FG:        "#c0caf5",
		BrightFG:  "#e2e8ff",
		Muted:     "#687199",
		Green:     "#9ece6a",
		Yellow:    "#e0af68",
		Red:       "#f7768e",
		Blue:      "#7aa2f7",
		Magenta:   "#bb9af7",
		Cyan:      "#7dcfff",
	},
	{
		Name:      "Gruvbox",
		Mode:      "dark",
		BG:        "#282828",
		Surface:   "#3c3836",
		Selection: "#504945",
		Accent:    "#7daea3",
		Peak:      "#e1875c",
		FG:        "#d4be98",
		BrightFG:  "#ebdbb2",
		Muted:     "#7c6f64",
		Green:     "#a9b665",
		Yellow:    "#d8a657",
		Red:       "#ea6962",
		Blue:      "#7daea3",
		Magenta:   "#d3869b",
		Cyan:      "#89b482",
	},
	{
		Name:      "Catppuccin",
		Mode:      "dark",
		BG:        "#1e1e2e",
		Surface:   "#313244",
		Selection: "#45475a",
		Accent:    "#cba6f7",
		Peak:      "#fab387",
		FG:        "#cdd6f4",
		BrightFG:  "#f5e0dc",
		Muted:     "#6c7086",
		Green:     "#a6e3a1",
		Yellow:    "#f9e2af",
		Red:       "#f38ba8",
		Blue:      "#89b4fa",
		Magenta:   "#f5c2e7",
		Cyan:      "#94e2d5",
	},
	{
		Name:      "Nord",
		Mode:      "dark",
		BG:        "#2e3440",
		Surface:   "#3b4252",
		Selection: "#434c5e",
		Accent:    "#88c0d0",
		Peak:      "#d08770",
		FG:        "#d8dee9",
		BrightFG:  "#eceff4",
		Muted:     "#616e88",
		Green:     "#a3be8c",
		Yellow:    "#ebcb8b",
		Red:       "#bf616a",
		Blue:      "#81a1c1",
		Magenta:   "#b48ead",
		Cyan:      "#8fbcbb",
	},
}

// Builtins returns a copy of all built-in themes.
func Builtins() []Theme {
	out := make([]Theme, len(builtins))
	copy(out, builtins)
	return out
}

// Names returns all selectable theme names ("omarchy" first, then built-ins).
func Names() []string {
	names := make([]string, 0, len(builtins)+1)
	names = append(names, "omarchy")
	for _, t := range builtins {
		names = append(names, t.Name)
	}
	return names
}

// Load resolves a theme by name. "omarchy" loads the live Omarchy system theme
// and falls back to Midnight if Omarchy theme files are unavailable.
func Load(name string) Theme {
	if name == "" || strings.EqualFold(name, "omarchy") {
		if t, ok := LoadOmarchy(); ok {
			return t
		}
		return builtins[0]
	}
	for _, t := range builtins {
		if strings.EqualFold(t.Name, name) {
			return t
		}
	}
	return builtins[0]
}

// NextName cycles to the next theme name after current.
func NextName(current string) string {
	names := Names()
	for i, n := range names {
		if strings.EqualFold(n, current) {
			return names[(i+1)%len(names)]
		}
	}
	return names[0]
}
