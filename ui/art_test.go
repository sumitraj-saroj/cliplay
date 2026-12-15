package ui

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/sumit/cliplay/theme"
)

func makeTestImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(x * 255 / max(1, w)),
				G: uint8(y * 255 / max(1, h)),
				B: 160,
				A: 255,
			})
		}
	}
	return img
}

func TestDetectArtProtocol(t *testing.T) {
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("WEZTERM_EXECUTABLE", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("TERM", "alacritty")

	if got := DetectArtProtocol("auto"); got != ArtHalfBlock {
		t.Fatalf("alacritty: expected ArtHalfBlock, got %v", got)
	}
	if got := DetectArtProtocol("off"); got != ArtNone {
		t.Fatalf("off: expected ArtNone, got %v", got)
	}
	if got := DetectArtProtocol("kitty"); got != ArtKitty {
		t.Fatalf("kitty override: expected ArtKitty, got %v", got)
	}

	t.Setenv("GHOSTTY_RESOURCES_DIR", "/usr/share/ghostty")
	if got := DetectArtProtocol("auto"); got != ArtKitty {
		t.Fatalf("ghostty: expected ArtKitty, got %v", got)
	}
	if got := DetectArtProtocol("blocks"); got != ArtHalfBlock {
		t.Fatalf("blocks override: expected ArtHalfBlock, got %v", got)
	}
}

func TestRenderHalfBlockExactDimensions(t *testing.T) {
	img := makeTestImage(64, 64)
	out := RenderHalfBlock(img, 12, 6)
	lines := strings.Split(out, "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 rows, got %d", len(lines))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != 12 {
			t.Fatalf("row %d: expected width 12, got %d", i, w)
		}
	}
}

func TestBuildKittyArtDimensionsAndSequence(t *testing.T) {
	img := makeTestImage(64, 64)
	tx, grid := BuildKittyArt(img, 7, 10, 5)
	if !strings.HasPrefix(tx, "\x1b_Ga=T,U=1,f=100,i=7,c=10,r=5,q=2") {
		t.Fatalf("unexpected kitty transmit header: %q", tx[:min(60, len(tx))])
	}
	lines := strings.Split(grid, "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 grid rows, got %d", len(lines))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != 10 {
			t.Fatalf("grid row %d: expected width 10, got %d", i, w)
		}
	}
}

func TestIconsFallback(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	plain := Icons(false)
	if plain.Nerd || plain.Shuffle != "SHUF" || plain.VolHigh != "VOL" {
		t.Fatalf("unexpected plain icons: %+v", plain)
	}
	nerd := Icons(true)
	if !nerd.Nerd || !strings.Contains(nerd.Shuffle, "SHUF") || !strings.Contains(nerd.Vis, "VIS") {
		t.Fatalf("unexpected nerd icons: %+v", nerd)
	}
	t.Setenv("TERM", "dumb")
	autoPlain := Icons(true)
	if autoPlain.Nerd {
		t.Fatalf("expected dumb TERM to fall back to plain icons")
	}
}

func TestTrimUniformBorders(t *testing.T) {
	// 100x100 image with 10px white border around a dark purple center.
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 100 {
			if x < 10 || x >= 90 || y < 10 || y >= 90 {
				img.SetRGBA(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 120, G: 60, B: 180, A: 255})
			}
		}
	}
	trimmed := trimUniformBorders(img)
	b := trimmed.Bounds()
	if b.Dx() != 80 || b.Dy() != 80 {
		t.Fatalf("expected 80x80 after trimming 10px white border, got %dx%d", b.Dx(), b.Dy())
	}
}

func TestExtractDominantColorAndPlaceholder(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			img.SetRGBA(x, y, color.RGBA{R: 230, G: 90, B: 40, A: 255})
		}
	}
	dom, ok := ExtractDominantColor(img)
	if !ok || dom.R < 180 {
		t.Fatalf("expected warm dominant color, got ok=%v %+v", ok, dom)
	}
	th := theme.Load("Midnight")
	if c := BlendCoverAccent(dom, th); c == nil {
		t.Fatalf("expected non-nil blended accent color")
	}

	s := NewStyles(th)
	ph := RenderArtPlaceholder(16, 8, "♫", s)
	lines := strings.Split(ph, "\n")
	if len(lines) != 8 {
		t.Fatalf("placeholder: expected 8 rows, got %d", len(lines))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != 16 {
			t.Fatalf("placeholder row %d: expected width 16, got %d", i, w)
		}
	}
	if !strings.Contains(ph, "♫") {
		t.Fatalf("placeholder missing music glyph")
	}
}

func TestArtCacheKittyCleanup(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ac := NewArtCache("kitty", true)
	ac.img = makeTestImage(64, 64)
	ac.hasImg = true
	ac.fileSig = "test-track"

	grid, tx := ac.Render(10, 5, "#1a1b26")
	if grid == "" || !strings.Contains(tx, "a=T,U=1") {
		t.Fatalf("expected kitty grid and transmit seq")
	}
	// Invalidating placement should queue a delete sequence.
	_ = ac.InvalidatePlacement()
	del := ac.DrainCleanup()
	if !strings.Contains(del, "a=d,d=i,i=1") {
		t.Fatalf("expected kitty delete seq for image 1, got %q", del)
	}
}
