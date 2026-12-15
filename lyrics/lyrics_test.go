package lyrics

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseSyncedLRC(t *testing.T) {
	raw := `
[ti:Test Song]
[ar:Tester]
[00:10.50]First line
[00:20.00][01:00.00]Chorus line
[00:30.250]Verse two
`
	sheet := Parse(raw, "test.lrc")
	if !sheet.Synced {
		t.Fatalf("expected synced sheet")
	}
	if len(sheet.Lines) != 4 {
		t.Fatalf("expected 4 expanded lines, got %d", len(sheet.Lines))
	}
	if sheet.Lines[0].Text != "First line" || sheet.Lines[0].Time != 10500*time.Millisecond {
		t.Fatalf("unexpected line 0: %+v", sheet.Lines[0])
	}
	if idx := sheet.ActiveIndex(25 * time.Second); idx != 1 {
		t.Fatalf("expected active index 1 at 25s, got %d", idx)
	}
	if idx := sheet.ActiveIndex(65 * time.Second); idx != 3 {
		t.Fatalf("expected active index 3 at 65s, got %d", idx)
	}
}

func TestLookupSiblingLRC(t *testing.T) {
	dir := t.TempDir()
	mp3 := filepath.Join(dir, "track.mp3")
	lrc := filepath.Join(dir, "track.lrc")
	_ = os.WriteFile(mp3, []byte("dummy"), 0o644)
	_ = os.WriteFile(lrc, []byte("[00:01.00]Hello offline world\n"), 0o644)

	sheet, ok := Lookup(mp3)
	if !ok || !sheet.Synced || len(sheet.Lines) != 1 || sheet.Lines[0].Text != "Hello offline world" {
		t.Fatalf("unexpected lookup result: ok=%v sheet=%+v", ok, sheet)
	}
}

func TestParseEnhancedLRCStripsWordTimestampsAndVoicePrefix(t *testing.T) {
	raw := `[01:43.143]v1: <01:43.143>You're <01:43.665>just <01:43.932>a <01:44.198>moving target
[01:46.924]bg: <01:46.924>Oh, <01:47.182>yeah`
	sheet := Parse(raw, "embedded tag")
	if !sheet.Synced || len(sheet.Lines) != 2 {
		t.Fatalf("unexpected sheet: %+v", sheet)
	}
	if sheet.Lines[0].Text != "You're just a moving target" {
		t.Fatalf("line 0 not cleaned: %q", sheet.Lines[0].Text)
	}
	if sheet.Lines[1].Text != "Oh, yeah" {
		t.Fatalf("line 1 not cleaned: %q", sheet.Lines[1].Text)
	}
	if len(sheet.Lines[0].Words) != 4 {
		t.Fatalf("expected 4 word timings on line 0, got %+v", sheet.Lines[0].Words)
	}
	if sheet.Lines[0].Words[0].Text != "You're " || sheet.Lines[0].Words[0].Time != (103143*time.Millisecond) {
		t.Fatalf("unexpected word 0: %+v", sheet.Lines[0].Words[0])
	}
	if sheet.Lines[0].Words[3].Text != "moving target" || sheet.Lines[0].Words[3].Time != (104198*time.Millisecond) {
		t.Fatalf("unexpected word 3: %+v", sheet.Lines[0].Words[3])
	}
}

func TestParseBlankLinesPreservedAsGapBefore(t *testing.T) {
	raw := "[00:01.00]Verse 1 line 1\n[00:03.00]Verse 1 line 2\n\n[00:05.00]Verse 2 line 1\n"
	sheet := Parse(raw, ".lrc")
	if len(sheet.Lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(sheet.Lines))
	}
	if sheet.Lines[0].GapBefore || sheet.Lines[1].GapBefore || !sheet.Lines[2].GapBefore {
		t.Fatalf("expected GapBefore only on line 2, got %+v", sheet.Lines)
	}

	plainRaw := "First stanza\n\nSecond stanza\n"
	plain := Parse(plainRaw, "embedded")
	if len(plain.Lines) != 2 || plain.Lines[0].GapBefore || !plain.Lines[1].GapBefore {
		t.Fatalf("expected GapBefore on plain line 1, got %+v", plain.Lines)
	}
}

func TestParseOffsetTag(t *testing.T) {
	raw := "[offset:+500]\n[00:10.00]Shifted line\n"
	sheet := Parse(raw, ".lrc")
	if !sheet.Synced || len(sheet.Lines) != 1 || sheet.Lines[0].Time != 10500*time.Millisecond {
		t.Fatalf("expected offset-shifted line at 10.5s, got %+v", sheet)
	}
}

func TestParseSYLTFrame(t *testing.T) {
	// Build a minimal ID3v2 SYLT frame: UTF-8(3), lang "eng", ms(2), lyrics(1), empty desc(0), then 2 lines.
	var frame []byte
	frame = append(frame, 3, 'e', 'n', 'g', 2, 1, 0)
	frame = append(frame, []byte("First SYLT line")...)
	frame = append(frame, 0)
	var ts [4]byte
	binary.BigEndian.PutUint32(ts[:], 2500)
	frame = append(frame, ts[:]...)
	frame = append(frame, []byte("Second SYLT line")...)
	frame = append(frame, 0)
	binary.BigEndian.PutUint32(ts[:], 6000)
	frame = append(frame, ts[:]...)

	sheet, ok := parseSYLTFrame(frame)
	if !ok || !sheet.Synced || len(sheet.Lines) != 2 {
		t.Fatalf("unexpected SYLT parse: ok=%v sheet=%+v", ok, sheet)
	}
	if sheet.Lines[0].Text != "First SYLT line" || sheet.Lines[0].Time != 2500*time.Millisecond {
		t.Fatalf("unexpected SYLT line 0: %+v", sheet.Lines[0])
	}
}

func TestFetchLRCLIBAndDiskCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"syncedLyrics":"[00:05.00]Cached line\n[00:10.00]Next line"}`))
	}))
	defer srv.Close()

	q := Query{Artist: "Nujabes", Title: "Feather", Album: "Modal Soul", Duration: 175 * time.Second}
	s1, ok := fetchLRCLIBWithEndpoint(context.Background(), srv.URL, q)
	if !ok || !s1.Synced || s1.Source != "LRCLIB" || len(s1.Lines) != 2 {
		t.Fatalf("unexpected first fetch: ok=%v sheet=%+v", ok, s1)
	}
	// Second call must hit disk cache, not HTTP.
	s2, ok := fetchLRCLIBWithEndpoint(context.Background(), srv.URL, q)
	if !ok || len(s2.Lines) != 2 || hits.Load() != 1 {
		t.Fatalf("expected disk cache hit (hits=%d): ok=%v sheet=%+v", hits.Load(), ok, s2)
	}
}
