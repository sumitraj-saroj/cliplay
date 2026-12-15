package config

import (
	"path/filepath"
	"testing"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")

	want := Config{
		MusicDir:       filepath.Join(dir, "Music"),
		Theme:          "omarchy",
		Visualizer:     "Omarchy",
		VolumeDB:       -4.5,
		Shuffle:        true,
		Repeat:         "all",
		LastStation:    "Lofi",
		DownloadFormat: "opus",
		EQEnabled:      true,
		EQPreset:       "Vocal / Book",
		EQBands:        [10]float64{-2, -1, 0, 2, 4, 4, 3, 1, 0, -1},
		Speed:          1.25,
		ReplayGain:     "album",
		VisBarWidth:    3,
		VisBarGap:      1,
		VisBraille:     true,
		AlbumArt:       "blocks",
		ArtEffects:     false,
		ArtAccent:      false,
		LyricsNetwork:  false,
		NerdFonts:      false,
		Animations:     false,
	}
	if err := SaveTo(p, want); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}
	got, err := LoadFrom(p)
	if err != nil {
		t.Fatalf("LoadFrom failed: %v", err)
	}
	if got != want {
		t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestLoadMissingReturnsDefault(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing.toml")
	got, err := LoadFrom(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Theme != "omarchy" || got.Visualizer != "ClassicLED" || got.DownloadFormat != "mp3" || got.VisBarWidth != 2 || got.VisBarGap != 0 || got.VisBraille || got.AlbumArt != "auto" || !got.ArtEffects || !got.ArtAccent || !got.LyricsNetwork || !got.NerdFonts || !got.Animations {
		t.Fatalf("unexpected defaults: %+v", got)
	}
}
