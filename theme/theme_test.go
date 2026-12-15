package theme

import (
	"strings"
	"testing"
)

func TestParseOmarchyColors(t *testing.T) {
	sample := `
mode = "dark"
accent = "#7daea3"
selection = "#504945"
muted = "#665c54"
background = "#282828"
lighter_background = "#3c3836"
foreground = "#d4be98"
bright_foreground = "#ebdbb2"
red = "#ea6962"
yellow = "#d8a657"
orange = "#e1875c"
green = "#a9b665"
cyan = "#89b482"
blue = "#7daea3"
magenta = "#d3869b"
`
	got, ok := ParseOmarchyColors("Omarchy (gruvbox)", strings.NewReader(sample))
	if !ok {
		t.Fatalf("expected valid parse")
	}
	if got.Accent != "#7daea3" || got.BG != "#282828" || got.Peak != "#e1875c" || got.Green != "#a9b665" {
		t.Fatalf("unexpected palette: %+v", got)
	}
}

func TestNextNameCycles(t *testing.T) {
	names := Names()
	if len(names) < 2 {
		t.Fatalf("expected multiple themes")
	}
	cur := names[0]
	for i := 1; i <= len(names); i++ {
		cur = NextName(cur)
	}
	if cur != names[0] {
		t.Fatalf("expected cycle back to %q, got %q", names[0], cur)
	}
}

func TestParseOmarchyFallbackFormats(t *testing.T) {
	kitty := `
background #1a1b26
foreground #c0caf5
selection_background #33467c
active_border_color #7aa2f7
color2 #9ece6a
color3 #e0af68
color8 #687199
`
	kt, ok := ParseKittyTheme("Omarchy (kitty)", strings.NewReader(kitty))
	if !ok || kt.BG != "#1a1b26" || kt.Accent != "#7aa2f7" || kt.Green != "#9ece6a" {
		t.Fatalf("unexpected kitty theme: ok=%v %+v", ok, kt)
	}

	alacritty := `
[colors.primary]
background = "0x282828"
foreground = "#d4be98"
[colors.normal]
blue = "#7daea3"
yellow = "#d8a657"
`
	at, ok := ParseAlacrittyTheme("Omarchy (alacritty)", strings.NewReader(alacritty))
	if !ok || at.BG != "#282828" || at.Accent != "#7daea3" || at.Yellow != "#d8a657" {
		t.Fatalf("unexpected alacritty theme: ok=%v %+v", ok, at)
	}

	btop := `
theme[main_bg]="#1e1e2e"
theme[main_fg]="#cdd6f4"
theme[hi_fg]="#cba6f7"
theme[temp_end]="#fab387"
`
	bt, ok := ParseBtopTheme("Omarchy (btop)", strings.NewReader(btop))
	if !ok || bt.BG != "#1e1e2e" || bt.Accent != "#cba6f7" || bt.Peak != "#fab387" {
		t.Fatalf("unexpected btop theme: ok=%v %+v", ok, bt)
	}
}
