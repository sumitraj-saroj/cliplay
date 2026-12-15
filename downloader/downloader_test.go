package downloader

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestBuildArgsDefaultsAndValidation(t *testing.T) {
	dir, args, err := BuildArgs(Options{
		URL:      "https://example.com/track",
		MusicDir: "/home/user/Music",
		Station:  "Lofi",
		Format:   "mp3",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dir != filepath.Join("/home/user/Music", "Lofi") {
		t.Fatalf("unexpected targetDir: %s", dir)
	}
	if !slices.Contains(args, "mp3") || !slices.Contains(args, "320K") {
		t.Fatalf("expected mp3 320K args, got %v", args)
	}

	// Path traversal in station name must fail.
	if _, _, err := BuildArgs(Options{
		URL:      "https://example.com/track",
		MusicDir: "/home/user/Music",
		Station:  "../etc",
		Format:   "mp3",
	}); err == nil {
		t.Fatalf("expected error for path traversal station")
	}

	// Invalid format must fail.
	if _, _, err := BuildArgs(Options{
		URL:      "https://example.com/track",
		MusicDir: "/home/user/Music",
		Format:   "wav",
	}); err == nil {
		t.Fatalf("expected error for unsupported format")
	}
}
