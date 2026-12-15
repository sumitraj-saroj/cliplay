package ui

import (
	"math"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/sumit/cliplay/theme"
)

func TestAllVisualizersRenderCleanly(t *testing.T) {
	stereo := make([][2]float64, 2048)
	for i := range stereo {
		s := math.Sin(2 * math.Pi * 440 * float64(i) / 44100.0)
		stereo[i] = [2]float64{s, s * 0.8}
	}
	styles := NewStyles(theme.Load("Midnight"))
	for mode := range VisCount {
		vis := NewVisualizer(mode)
		out := vis.Render(stereo, 44100, 60, 8, true, styles)
		lines := strings.Split(out, "\n")
		if len(lines) != 8 {
			t.Fatalf("mode %s: expected 8 lines, got %d", vis.Name(), len(lines))
		}
		for r, line := range lines {
			if w := lipgloss.Width(line); w > 60 {
				t.Fatalf("mode %s row %d: width %d exceeds 60", vis.Name(), r, w)
			}
		}
	}
}

func TestHighFrequencyTiltVisibility(t *testing.T) {
	stereo := make([][2]float64, 2048)
	for i := range stereo {
		// Low-amplitude 10 kHz tone representing treble energy (cymbals/hi-hats).
		s := 0.08 * math.Sin(2*math.Pi*10000*float64(i)/44100.0)
		stereo[i] = [2]float64{s, s}
	}
	bands := ComputeBands(stereo, 44100, 32)
	var maxHigh float64
	for _, b := range bands[24:] {
		if b > maxHigh {
			maxHigh = b
		}
	}
	if maxHigh < 0.35 {
		t.Fatalf("expected visible high-frequency band energy (>=0.35), got %.3f", maxHigh)
	}
}

func TestVisualizerPauseFreezesAndCaches(t *testing.T) {
	stereo := make([][2]float64, 2048)
	for i := range stereo {
		s := 0.6 * math.Sin(2*math.Pi*330*float64(i)/44100.0)
		stereo[i] = [2]float64{s, s}
	}
	styles := NewStyles(theme.Load("Midnight"))
	vis := NewVisualizer(VisClassicLED)
	_ = vis.RenderState(stereo, 44100, 60, 8, true, false, styles)
	frameBefore := vis.frame
	frozen1 := vis.RenderState(nil, 44100, 60, 8, false, true, styles)
	frozen2 := vis.RenderState(nil, 44100, 60, 8, false, true, styles)
	if vis.frame != frameBefore {
		t.Fatalf("expected paused visualizer not to advance frame (%d != %d)", vis.frame, frameBefore)
	}
	if frozen1 != frozen2 {
		t.Fatalf("expected paused visualizer to return identical cached frame")
	}
}

func TestVisualizerBarWidthAndBrailleOptions(t *testing.T) {
	stereo := make([][2]float64, 2048)
	for i := range stereo {
		s := 0.5 * math.Sin(2*math.Pi*500*float64(i)/44100.0)
		stereo[i] = [2]float64{s, s}
	}
	styles := NewStyles(theme.Load("Midnight"))
	vis := NewVisualizer(VisClassicLED)
	vis.SetOptions(VisOptions{BarWidth: 3, BarGap: 1, BrailleBars: true})
	out := vis.Render(stereo, 44100, 60, 8, true, styles)
	if len(strings.Split(out, "\n")) != 8 {
		t.Fatalf("expected 8 lines for braille bar option")
	}
}

func BenchmarkVisualizerPlaying(b *testing.B) {
	stereo := make([][2]float64, 2048)
	for i := range stereo {
		s := 0.5*math.Sin(2*math.Pi*220*float64(i)/44100.0) +
			0.3*math.Sin(2*math.Pi*4000*float64(i)/44100.0)
		stereo[i] = [2]float64{s, s * 0.9}
	}
	styles := NewStyles(theme.Load("Midnight"))
	vis := NewVisualizer(VisClassicLED)
	b.ResetTimer()
	for range b.N {
		_ = vis.Render(stereo, 44100, 100, 8, true, styles)
	}
}

func BenchmarkVisualizerIdle(b *testing.B) {
	stereo := make([][2]float64, 2048)
	styles := NewStyles(theme.Load("Midnight"))
	vis := NewVisualizer(VisClassicLED)
	b.ResetTimer()
	for range b.N {
		_ = vis.Render(stereo, 44100, 100, 8, false, styles)
	}
}
