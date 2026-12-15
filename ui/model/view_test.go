package model

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/sumit/cliplay/config"
	"github.com/sumit/cliplay/library"
	"github.com/sumit/cliplay/lyrics"
	"github.com/sumit/cliplay/player"
	"github.com/sumit/cliplay/playlist"
)

func TestViewLayoutNeverOverflowsOrClipsFooter(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	cfg := config.Default()
	cfg.Theme = "Gruvbox"
	lib := library.Scan(t.TempDir())
	adHoc := []playlist.Track{
		{Path: "/music/Protocols-An-Operating-Manual-A.mp3", Title: "Protocols-An-Operating-Manual-A", Format: "MP3", Duration: 18*3600*1e9 + 5*60*1e9 + 33*1e9},
		{Path: "/music/Lofi-Beats-Midnight.flac", Title: "Midnight Rain", Artist: "Nujabes", Format: "FLAC", Duration: 245 * 1e9},
	}
	p := player.New(0)
	defer p.Close()

	sizes := [][2]int{
		{60, 18},
		{80, 24},
		{110, 30},
		{140, 38},
	}

	for _, sz := range sizes {
		m := New(cfg, lib, adHoc, p)
		m.width = sz[0]
		m.height = sz[1]
		v := m.View()
		out := v.Content
		lines := strings.Split(out, "\n")

		if len(lines) > sz[1] {
			t.Errorf("%dx%d: rendered %d lines, exceeds terminal height %d", sz[0], sz[1], len(lines), sz[1])
		}
		for i, line := range lines {
			lw := lipgloss.Width(line)
			if lw > sz[0] {
				t.Errorf("%dx%d line %d: width %d exceeds %d: %q", sz[0], sz[1], i, lw, sz[0], line)
			}
		}
		if !strings.Contains(out, "Space") || !strings.Contains(out, "Quit") {
			t.Errorf("%dx%d: footer hints missing from rendered view", sz[0], sz[1])
		}
	}
}

func TestNowPlayingPhase2ProgressVolumeLyricsAndArt(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()

	// Create a dummy cover.png next to track so art loader exercises half-block rendering.
	coverPath := filepath.Join(dir, "cover.png")
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	f, err := os.Create(coverPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	cfg := config.Default()
	cfg.Theme = "Midnight"
	cfg.AlbumArt = "blocks"
	cfg.NerdFonts = false

	lib := library.Scan(dir)
	trackPath := filepath.Join(dir, "song.mp3")
	adHoc := []playlist.Track{
		{Path: trackPath, Title: "Midnight Rain", Artist: "Nujabes", Format: "FLAC", Duration: 210 * time.Second},
	}
	p := player.New(0)
	defer p.Close()

	m := New(cfg, lib, adHoc, p)
	m.art.LoadTrack(trackPath)
	m.hasLyrics = true
	m.lyricsSheet = lyrics.Parse("[00:00.00]Walking through the midnight rain\n[00:10.00]Second line", "song.lrc")
	m.width = 110
	m.height = 30

	out := m.View().Content
	lines := strings.Split(out, "\n")
	if len(lines) > m.height {
		t.Fatalf("rendered %d lines, exceeds height %d", len(lines), m.height)
	}
	for i, line := range lines {
		if lw := lipgloss.Width(line); lw > m.width {
			t.Fatalf("line %d: width %d exceeds %d", i, lw, m.width)
		}
	}
	if strings.Contains(out, "dB") {
		t.Errorf("expected volume percentage instead of dB in Now Playing panel")
	}
	if !strings.Contains(out, "%") {
		t.Errorf("expected volume percentage (%%) in Now Playing panel")
	}
	if !strings.Contains(out, "VIS ClassicLED") {
		t.Errorf("expected VIS ClassicLED indicator in Now Playing panel")
	}
	if !strings.Contains(out, "▀") {
		t.Errorf("expected half-block album art to render on wide terminal")
	}

	// Narrow terminal should hide album art gracefully without overflow.
	m.width = 58
	m.height = 20
	narrow := m.View().Content
	for i, line := range strings.Split(narrow, "\n") {
		if lw := lipgloss.Width(line); lw > m.width {
			t.Fatalf("narrow line %d: width %d exceeds %d", i, lw, m.width)
		}
	}
}

func TestPhase3TrackColumnsScrollbarAndStations(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	cfg := config.Default()
	cfg.Theme = "Midnight"
	cfg.NerdFonts = false

	lib := library.Scan(t.TempDir())
	// Create 20 tracks so the track list overflows and renders a scrollbar.
	tracks := make([]playlist.Track, 20)
	for i := range tracks {
		dur := time.Duration((180+i*15)*1e9)
		if i == 2 {
			dur = 0 // verify --:-- duration still appears on every row
		}
		tracks[i] = playlist.Track{
			Path:     filepath.Join("/music", "track.mp3"),
			Title:    "Very Long Atmospheric Track Title Number " + string(rune('A'+i)),
			Artist:   "Nujabes",
			Format:   "FLAC",
			Duration: dur,
		}
	}
	p := player.New(0)
	defer p.Close()

	m := New(cfg, lib, tracks, p)
	m.width = 110
	m.height = 24
	out := m.View().Content
	lines := strings.Split(out, "\n")
	if len(lines) > m.height {
		t.Fatalf("rendered %d lines, exceeds %d", len(lines), m.height)
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > m.width {
			t.Fatalf("line %d: width %d exceeds %d", i, lw, m.width)
		}
	}
	if !strings.Contains(out, "┃") {
		t.Errorf("expected scrollbar thumb ┃ when track list overflows")
	}
	if !strings.Contains(out, "--:--") {
		t.Errorf("expected right-aligned --:-- duration on rows without probed duration")
	}
	if !strings.Contains(out, "FLAC") {
		t.Errorf("expected format badge FLAC on track rows")
	}
	if strings.Contains(out, "♥ ♥") {
		t.Errorf("Favorites station icon should not duplicate ♥")
	}
	if got := m.playingPrefix(player.StatePlaying); !strings.ContainsAny(got, "▁▂▃▄▅▆▇█") {
		t.Errorf("expected animated 3-bar equalizer glyph, got %q", got)
	}
	if got := m.playingPrefix(player.StatePaused); !strings.Contains(got, m.icons.Pause) {
		t.Errorf("expected pause icon in paused prefix, got %q", got)
	}
}

func TestPhase4RoundedBoxesAndContextFooter(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	cfg := config.Default()
	cfg.Theme = "Tokyo Night"
	lib := library.Scan(t.TempDir())
	tracks := []playlist.Track{
		{Path: "/music/a.mp3", Title: "Song A", Artist: "Artist", Format: "MP3", Duration: 18*time.Hour + 5*time.Minute + 33*time.Second},
		{Path: "/music/b.flac", Title: "Song B", Artist: "Artist", Format: "FLAC", Duration: 4 * time.Minute},
	}
	p := player.New(0)
	defer p.Close()

	m := New(cfg, lib, tracks, p)
	m.width = 110
	m.height = 28

	// Tracks focus: all three panels have rounded corners (╭...╮ / ╰...╯) and Tracks footer hints.
	outTracks := m.View().Content
	if strings.Count(outTracks, "╭") < 3 || strings.Count(outTracks, "╰") < 3 {
		t.Errorf("expected rounded borders on all 3 panels (now playing, stations, tracks)")
	}
	if !strings.Contains(outTracks, "Stations") || !strings.Contains(outTracks, "Search") {
		t.Errorf("expected Tracks-focused footer hints")
	}

	// Switch focus to Stations: footer switches to Stations context ("Open", "Tracks").
	m.focus = focusStations
	outStations := m.View().Content
	if !strings.Contains(outStations, "Open") || !strings.Contains(outStations, "Tracks") {
		t.Errorf("expected Stations-focused footer hints")
	}
	for i, l := range strings.Split(outStations, "\n") {
		if lw := lipgloss.Width(l); lw > m.width {
			t.Fatalf("stations-focused line %d: width %d exceeds %d", i, lw, m.width)
		}
	}
}

func TestLyricStripSyncedUnsyncedAndEmpty(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	cfg := config.Default()
	lib := library.Scan(t.TempDir())
	p := player.New(0)
	defer p.Close()

	m := New(cfg, lib, nil, p)
	m.width = 100
	m.height = 30

	// Empty lyrics: no strip at all (never a stray "…").
	empty := m.renderLyricStrip(5*time.Second, 60, 2, true, m.styles.Accent, m.styles)
	if len(empty) != 0 {
		t.Fatalf("expected no strip when no lyrics, got %q", empty)
	}

	// Synced lyrics with pane closed: 1 blank row above, current line bright, next line dim, 1 blank row below.
	m.hasLyrics = true
	m.lyricsSheet = lyrics.Parse("[00:02.00]Current lyric line\n[00:08.00]Upcoming lyric line", "LRCLIB")
	synced := m.renderLyricStrip(5*time.Second, 60, 2, true, m.styles.Accent, m.styles)
	if len(synced) != 4 {
		t.Fatalf("expected 4 rows (blank + 2 lyric lines + blank), got %d: %q", len(synced), synced)
	}
	if strings.TrimSpace(synced[0]) != "" || strings.TrimSpace(synced[3]) != "" {
		t.Fatalf("expected blank row above and below lyric strip, got %q", synced)
	}
	if !strings.Contains(synced[1], "Current lyric line") || !strings.Contains(synced[2], "Upcoming lyric line") {
		t.Fatalf("unexpected synced strip: %q", synced)
	}

	// Full lyrics pane open: strip is hidden so rows are reclaimed.
	m.showLyrics = true
	if hidden := m.renderLyricStrip(5*time.Second, 60, 2, true, m.styles.Accent, m.styles); len(hidden) != 0 {
		t.Fatalf("expected strip hidden while full lyrics pane is open, got %q", hidden)
	}
	if m.lyricStripBlockHeight() != 0 {
		t.Fatalf("expected 0 strip block height while full lyrics pane is open, got %d", m.lyricStripBlockHeight())
	}
	// Visualizer height should be taller when strip is hidden (7 vs 5 at height=30).
	if vh := m.visHeight(); vh != 7 {
		t.Fatalf("expected reclaimed visualizer height 7 at h=30 when strip hidden, got %d", vh)
	}
	m.showLyrics = false

	// Unsynced lyrics: plain display of first lines with blank padding above & below.
	m.lyricsSheet = lyrics.Parse("First plain line\nSecond plain line", "embedded")
	unsynced := m.renderLyricStrip(5*time.Second, 60, 2, true, m.styles.Accent, m.styles)
	if len(unsynced) != 4 || strings.TrimSpace(unsynced[0]) != "" || strings.TrimSpace(unsynced[3]) != "" {
		t.Fatalf("expected blank-padded unsynced strip, got %q", unsynced)
	}
	if !strings.Contains(unsynced[1], "First plain line") || !strings.Contains(unsynced[2], "Second plain line") {
		t.Fatalf("unexpected unsynced strip: %q", unsynced)
	}

	// Narrow terminal shrinks lyric strip to 1 line, and collapses full lyrics pane so strip remains usable.
	m.width = 52
	m.showLyrics = true
	if h := m.lyricStripHeight(); h != 1 {
		t.Fatalf("expected 1 lyric line on narrow terminal, got %d", h)
	}
	narrowStrip := m.renderLyricStrip(5*time.Second, 44, 1, true, m.styles.Accent, m.styles)
	if len(narrowStrip) != 3 || !strings.Contains(narrowStrip[1], "First plain line") {
		t.Fatalf("expected narrow terminal to collapse full pane and show 1-line strip, got %q", narrowStrip)
	}
}

func TestFullLyricsPaneSwapAndRestore(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	cfg := config.Default()
	cfg.LyricsNetwork = false
	lib := library.Scan(t.TempDir())
	tracks := make([]playlist.Track, 12)
	for i := range tracks {
		tracks[i] = playlist.Track{
			Path:   filepath.Join("/music", "song.mp3"),
			Title:  "Track " + string(rune('A'+i)),
			Artist: "Artist",
			Format: "MP3",
		}
	}
	p := player.New(0)
	defer p.Close()

	m := New(cfg, lib, tracks, p)
	m.width = 110
	m.height = 28
	m.trackCursor = 5
	m.trackScroll = 3
	m.hasLyrics = true
	m.lyricsSheet = lyrics.Parse("[00:01.00]Line 1\n[00:05.00]Line 2\n[00:10.00]Line 3\n[00:15.00]Line 4", "LRCLIB")

	// Toggle Lyrics pane on.
	m.showLyrics = true
	out := m.View().Content
	lines := strings.Split(out, "\n")
	if len(lines) > m.height {
		t.Fatalf("lyrics pane rendered %d lines, exceeds %d", len(lines), m.height)
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > m.width {
			t.Fatalf("lyrics pane line %d: width %d exceeds %d", i, lw, m.width)
		}
	}
	if !strings.Contains(out, "STATIONS") || !strings.Contains(out, "LYRICS") || !strings.Contains(out, "synced · LRCLIB") {
		t.Errorf("expected Stations + LYRICS header with 'synced · LRCLIB'")
	}

	// Empty state renders friendly message cleanly.
	m.hasLyrics = false
	m.lyricsSheet = lyrics.Sheet{}
	emptyOut := m.View().Content
	if !strings.Contains(emptyOut, "No lyrics found") {
		t.Errorf("expected friendly empty lyrics state")
	}

	// Closing Lyrics restores Tracks with exact previous cursor and scroll.
	m.showLyrics = false
	if m.trackCursor != 5 || m.trackScroll != 3 {
		t.Errorf("expected track cursor/scroll (5, 3) preserved, got (%d, %d)", m.trackCursor, m.trackScroll)
	}
}

func TestPhase1LyricsLayoutWrappingGapsInstrumentalAndWordTimings(t *testing.T) {
	t.Setenv("CLIPLAY_CONFIG_DIR", t.TempDir())
	cfg := config.Default()
	cfg.Theme = "Midnight"
	cfg.Animations = false
	lib := library.Scan(t.TempDir())
	p := player.New(0)
	defer p.Close()

	// 1. Wrapping to 2 rows at ~65% width, blank line gap, and >4s timestamp gap.
	raw := "[00:05.00]This is a deliberately very long lyric line that must wrap cleanly across two centered rows inside the sixty five percent text block\n" +
		"[00:07.00]Short line\n\n" +
		"[00:09.00]After blank line\n" +
		"[00:18.00]After instrumental gap\n"
	sheet := lyrics.Parse(raw, "embedded")
	layout := buildLyricsLayout(sheet, 80)

	// Text width should be capped near 65% of content width (79 * 0.65 ≈ 51).
	if layout.textW > 54 || layout.textW < 45 {
		t.Fatalf("expected textW near 65%% of 79 (~51), got %d", layout.textW)
	}

	// Intro instrumental gap (>=4s before first line at 5s), 2 wrapped rows for line 0,
	// 1 row for line 1, 1 blank row before line 2, 1 row for line 2, 1 instrumental row before line 3, 1 row for line 3.
	if layout.rows[0].kind != rowInstrumental {
		t.Fatalf("expected intro instrumental row at index 0, got %+v", layout.rows[0])
	}
	if layout.rows[1].lineIdx != 0 || layout.rows[2].lineIdx != 0 || !layout.rows[1].isFirstRow || layout.rows[2].isFirstRow {
		t.Fatalf("expected line 0 to wrap onto 2 rows with isFirstRow only on first, got %+v and %+v", layout.rows[1], layout.rows[2])
	}
	hasBlank := false
	hasMidInstr := false
	for _, r := range layout.rows[1:] {
		if r.kind == rowBlank {
			hasBlank = true
		}
		if r.kind == rowInstrumental {
			hasMidInstr = true
		}
	}
	if !hasBlank || !hasMidInstr {
		t.Fatalf("expected both blank gap row (%v) and mid-song instrumental row (%v)", hasBlank, hasMidInstr)
	}

	// During intro instrumental gap (2s < 5s), activeState reports inInstrumental = true.
	_, _, inInstr := layout.activeState(sheet, 2*time.Second)
	if !inInstr {
		t.Fatalf("expected inInstrumental=true during intro gap at 2s")
	}
	// During mid-song >4s gap (at 14s, 5s after line at 9s and before 18s), inInstrumental = true.
	_, _, inInstr = layout.activeState(sheet, 14*time.Second)
	if !inInstr {
		t.Fatalf("expected inInstrumental=true during mid-song gap at 14s")
	}

	// 2. Render pane with auto-follow on: no scrollbar thumb ┃, shows progress │, shows ♪ ♪ ♪ at elapsed=0 (intro gap).
	m := New(cfg, lib, []playlist.Track{{Path: "/music/s.mp3", Title: "Song", Format: "FLAC", Duration: 30 * time.Second}}, p)
	m.width = 110
	m.height = 30
	m.showLyrics = true
	m.hasLyrics = true
	m.lyricsSheet = sheet
	m.recenterLyrics()

	outAuto := m.renderLyricsColumn(80, 14, true)
	if strings.Contains(outAuto, "┃") {
		t.Errorf("expected no scrollbar thumb ┃ while auto-follow is on")
	}
	if !strings.Contains(outAuto, "│") {
		t.Errorf("expected thin vertical progress indicator │ while auto-follow is on")
	}
	if !strings.Contains(outAuto, "♪") {
		t.Errorf("expected instrumental ♪ ♪ ♪ indicator during intro gap")
	}
	if !strings.Contains(outAuto, "synced · embedded") {
		t.Errorf("expected header status 'synced · embedded'")
	}

	// 3. Manual scroll enables scrollbar when overflowing, and 'manual' tag in header.
	var many strings.Builder
	for i := range 30 {
		many.WriteString("[00:")
		if i < 10 {
			many.WriteByte('0')
		}
		many.WriteString(string(rune('0'+i/10)) + string(rune('0'+i%10)))
		many.WriteString(".00]Line number ")
		many.WriteString(string(rune('A' + i%26)))
		many.WriteByte('\n')
	}
	m.lyricsSheet = lyrics.Parse(many.String(), "embedded")
	m.lyricsManual = true
	outManual := m.renderLyricsColumn(80, 10, true)
	if !strings.Contains(outManual, "┃") {
		t.Errorf("expected scrollbar thumb ┃ when manually scrolling overflowing lyrics")
	}
	if !strings.Contains(outManual, "manual") {
		t.Errorf("expected 'manual' indicator in header during manual scroll")
	}

	// 4. Enhanced LRC progressive word highlighting renders both sung and unsung segments cleanly.
	elrc := lyrics.Parse("[00:00.00]<00:00.00>Hello <00:02.00>bright <00:04.00>world", "embedded")
	wordOut := renderActiveWordRow(elrc.Lines[0].Words, 2500*time.Millisecond, true, m.styles.Accent, m.styles)
	if !strings.Contains(wordOut, "› ") || !strings.Contains(wordOut, "Hello") || !strings.Contains(wordOut, "world") {
		t.Fatalf("unexpected enhanced word row output: %q", wordOut)
	}

	// 5. Narrow terminal collapses full lyrics pane back to tracks + strip.
	m.width = 50
	m.height = 24
	if m.showLyricsPane() {
		t.Errorf("expected full lyrics pane to collapse on narrow terminal (width=50)")
	}
	narrowOut := m.View().Content
	if !strings.Contains(narrowOut, "TRACKS") {
		t.Errorf("expected narrow terminal to fall back to TRACKS view")
	}
}
