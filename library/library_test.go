package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sumit/cliplay/playlist"
)

func TestScanBuildsFolderStations(t *testing.T) {
	root := t.TempDir()
	lofiDir := filepath.Join(root, "Lofi")
	synthDir := filepath.Join(root, "Synthwave")
	if err := os.MkdirAll(lofiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(synthDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Create dummy files with audio extensions.
	for _, p := range []string{
		filepath.Join(lofiDir, "Nujabes - Feather.mp3"),
		filepath.Join(lofiDir, "Rainy Study.flac"),
		filepath.Join(synthDir, "Kavinsky - Nightcall.ogg"),
		filepath.Join(synthDir, "readme.txt"),
	} {
		if err := os.WriteFile(p, []byte("dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	lib := Scan(root)
	if len(lib.AllTracks) != 3 {
		t.Fatalf("expected 3 tracks, got %d", len(lib.AllTracks))
	}
	if len(lib.Folders) != 2 {
		t.Fatalf("expected 2 folder stations, got %d", len(lib.Folders))
	}
	if lib.Folders[0].Name != "Lofi" || lib.Folders[1].Name != "Synthwave" {
		t.Fatalf("unexpected folder order: %+v", lib.Folders)
	}
	// Filename fallback should parse "Artist - Title".
	var found bool
	for _, tr := range lib.AllTracks {
		if tr.Artist == "Nujabes" && tr.Title == "Feather" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected filename fallback to parse Artist - Title: %+v", lib.AllTracks)
	}
}

func TestFuzzyMatch(t *testing.T) {
	tr := playlist.Track{Title: "Midnight City", Artist: "M83", Station: "Synthwave"}
	if _, ok := FuzzyMatch("mid", tr); !ok {
		t.Fatalf("expected substring match")
	}
	if _, ok := FuzzyMatch("mc83", tr); !ok {
		t.Fatalf("expected subsequence match")
	}
	if _, ok := FuzzyMatch("zzz", tr); ok {
		t.Fatalf("unexpected match for zzz")
	}
}

func TestFavoritesAndHistoryPersist(t *testing.T) {
	dir := t.TempDir()
	favPath := filepath.Join(dir, "favorites.json")
	fav := LoadFavorites(favPath)
	if !fav.Toggle("/music/a.mp3") {
		t.Fatalf("expected toggle on")
	}
	fav2 := LoadFavorites(favPath)
	if !fav2.Has("/music/a.mp3") {
		t.Fatalf("expected persisted favorite")
	}

	histPath := filepath.Join(dir, "history.json")
	hist := LoadHistory(histPath)
	hist.Record("/music/a.mp3")
	hist.Record("/music/b.mp3")
	hist.Record("/music/a.mp3")
	hist2 := LoadHistory(histPath)
	byPath := map[string]playlist.Track{
		"/music/a.mp3": {Path: "/music/a.mp3", Title: "A"},
		"/music/b.mp3": {Path: "/music/b.mp3", Title: "B"},
	}
	resolved := hist2.Resolve(byPath)
	if len(resolved) != 2 || resolved[0].Title != "A" || resolved[1].Title != "B" {
		t.Fatalf("unexpected history order: %+v", resolved)
	}
}
