package model

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sumit/cliplay/config"
	"github.com/sumit/cliplay/library"
	"github.com/sumit/cliplay/lyrics"
	"github.com/sumit/cliplay/mediactl"
	"github.com/sumit/cliplay/player"
	"github.com/sumit/cliplay/playlist"
	"github.com/sumit/cliplay/theme"
	"github.com/sumit/cliplay/ui"
)

type focusPane int

const (
	focusTracks focusPane = iota
	focusStations
)

type tickMsg struct {
	gen uint64
	t   time.Time
}
type trackDoneMsg struct{}
type gaplessMsg player.GaplessEvent
type lyricsLoadedMsg struct {
	path  string
	sheet lyrics.Sheet
	ok    bool
}

// Model is the Bubbletea v2 root model for cliplay.
type Model struct {
	cfg     config.Config
	lib     *library.Library
	player  *player.Player
	queue   *playlist.Queue
	vis      *ui.Visualizer
	art      *ui.ArtCache
	icons    ui.IconSet
	styles   ui.Styles
	watcher  *theme.OmarchyWatcher
	media    *mediactl.Service
	headless bool

	stations      []library.Station
	activeStation int
	stationCursor int
	trackCursor   int
	trackScroll   int
	stationScroll int
	focus         focusPane
	showStations  bool

	// Search / filter state
	searching   bool
	searchQuery string
	filteredIdx []int // maps visible row -> index in queue.Tracks()

	// UI state
	showHelp     bool
	showEQ       bool
	eqCursor     int
	eqPresetIdx  int
	showLyrics         bool
	lyricsSheet        lyrics.Sheet
	hasLyrics          bool
	lyricsScroll       int
	lyricsScrollPos    float64
	lyricsScrollFrom   float64
	lyricsScrollTarget float64
	lyricsScrollStart  time.Time
	lyricsManual       bool
	lyricsLastActive   int
	lyricsPending      *playlist.Track
	lyricsFetching     bool
	statusMsg        string
	statusExpiry   time.Time
	seekFlashUntil time.Time
	titleAnimStart time.Time
	width          int
	height         int
	tickCount      int
	tickGen        uint64
	lastThemeCheck time.Time
	lastMediaSync  time.Time
	sampleBuf      [][2]float64
	quitting       bool
}

// New initializes the Model from config, library, optional ad-hoc tracks, and player.
func New(cfg config.Config, lib *library.Library, adHoc []playlist.Track, p *player.Player) Model {
	t := theme.Load(cfg.Theme)
	styles := ui.NewStyles(t)
	vis := ui.NewVisualizer(ui.ParseVisMode(cfg.Visualizer))
	vis.SetOptions(ui.VisOptions{
		BarWidth:    cfg.VisBarWidth,
		BarGap:      cfg.VisBarGap,
		BrailleBars: cfg.VisBraille,
	})
	stations := lib.Stations()

	var initialTracks []playlist.Track
	activeStation := 0

	if len(adHoc) > 0 {
		adHocStation := library.Station{
			ID:     "args",
			Name:   "CLI Arguments",
			Kind:   library.StationFolder,
			Tracks: adHoc,
		}
		stations = append([]library.Station{adHocStation}, stations...)
		initialTracks = adHoc
		activeStation = 0
	} else {
		// Restore last station if present, otherwise first non-empty folder or All Tracks.
		for i, st := range stations {
			if cfg.LastStation != "" && st.Name == cfg.LastStation && len(st.Tracks) > 0 {
				activeStation = i
				break
			}
		}
		if activeStation < len(stations) {
			initialTracks = stations[activeStation].Tracks
		}
	}

	q := playlist.NewQueue(initialTracks)
	q.SetShuffle(cfg.Shuffle)
	q.SetRepeat(playlist.ParseRepeat(cfg.Repeat))

	// Apply saved DSP settings to player.
	p.SetEQ(cfg.EQEnabled, cfg.EQBands)
	if cfg.Speed >= player.MinSpeed && cfg.Speed <= player.MaxSpeed {
		p.SetSpeed(cfg.Speed)
	}
	p.SetReplayGainMode(player.ParseReplayGain(cfg.ReplayGain))

	eqPresetIdx := 0
	for i, pr := range player.EQPresets {
		if pr.Name == cfg.EQPreset {
			eqPresetIdx = i
			break
		}
	}

	m := Model{
		cfg:           cfg,
		lib:           lib,
		player:        p,
		queue:         q,
		vis:           vis,
		art:           ui.NewArtCache(cfg.AlbumArt, cfg.ArtEffects),
		icons:         ui.Icons(cfg.NerdFonts),
		styles:        styles,
		watcher:       theme.NewOmarchyWatcher(),
		stations:      stations,
		activeStation: activeStation,
		stationCursor: activeStation,
		focus:            focusTracks,
		showStations:     true,
		eqPresetIdx:      eqPresetIdx,
		lyricsLastActive: -1,
		sampleBuf:        make([][2]float64, 2048),
	}
	m.rebuildFilter()
	return m
}

// SetHeadless enables or disables headless daemon mode (no TUI rendering, low-power tick).
func (m *Model) SetHeadless(on bool) {
	m.headless = on
}

// SetMediaCtl attaches an MPRIS D-Bus service to publish playback state.
func (m *Model) SetMediaCtl(svc *mediactl.Service) {
	m.media = svc
}

// Init starts the animation tick, EOF listener, and gapless advance listener.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.tickCmd(),
		waitTrackDone(m.player.DoneChan()),
		waitGapless(m.player.GaplessChan()),
	)
}

func (m Model) hasActiveTransition(now time.Time) bool {
	if !m.cfg.Animations {
		return false
	}
	if !m.seekFlashUntil.IsZero() && now.Before(m.seekFlashUntil) {
		return true
	}
	if !m.titleAnimStart.IsZero() && now.Sub(m.titleAnimStart) < 260*time.Millisecond {
		return true
	}
	if m.showLyricsPane() && m.hasLyrics && m.lyricsSheet.Synced && !m.lyricsManual &&
		math.Abs(m.lyricsScrollTarget-m.lyricsScrollPos) > 0.05 {
		return true
	}
	return false
}

func (m Model) tickCmd() tea.Cmd {
	interval := 500 * time.Millisecond
	if m.headless {
		interval = 250 * time.Millisecond
	} else if m.player.State() == player.StatePlaying || m.hasActiveTransition(time.Now()) {
		interval = 33 * time.Millisecond
	}
	gen := m.tickGen
	return tea.Tick(interval, func(t time.Time) tea.Msg {
		return tickMsg{gen: gen, t: t}
	})
}

func (m *Model) kickTick() tea.Cmd {
	m.tickGen++
	return m.tickCmd()
}

func waitTrackDone(ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		<-ch
		return trackDoneMsg{}
	}
}

func waitGapless(ch <-chan player.GaplessEvent) tea.Cmd {
	return func() tea.Msg {
		ev := <-ch
		return gaplessMsg(ev)
	}
}

// Update handles Bubbletea messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.art.RefreshCellAspect()
		m.adjustScroll()
		if m.showLyricsPane() && !m.lyricsManual {
			m.recenterLyrics()
		}
		return m, m.syncArtCmd()

	case tickMsg:
		if msg.gen != m.tickGen {
			return m, nil
		}
		m.tickCount++
		now := msg.t
		// Poll Omarchy theme generation once per second when in TUI + omarchy theme mode.
		if !m.headless && now.Sub(m.lastThemeCheck) >= time.Second && (m.cfg.Theme == "" || strings.EqualFold(m.cfg.Theme, "omarchy")) {
			m.lastThemeCheck = now
			if newTheme, ok := m.watcher.CheckReload(); ok {
				m.styles = ui.NewStyles(newTheme)
				m.setStatus("Theme synced: " + newTheme.Name)
			}
		}
		if now.Sub(m.lastMediaSync) >= 330*time.Millisecond {
			m.lastMediaSync = now
			m.syncMediaCtl()
		}
		if m.statusMsg != "" && now.After(m.statusExpiry) {
			m.statusMsg = ""
		}
		m.stepLyricsScroll()
		return m, m.tickCmd()

	case IPCCallMsg:
		wasPlaying := m.player.State() == player.StatePlaying
		cmd := m.handleIPC(msg)
		cmds := []tea.Cmd{cmd, m.syncArtCmd(), m.popLyricsCmd()}
		if !wasPlaying && m.player.State() == player.StatePlaying {
			cmds = append(cmds, m.kickTick())
		}
		return m, tea.Batch(cmds...)

	case trackDoneMsg:
		if tr, ok := m.queue.Next(true); ok {
			m.playTrack(tr)
		}
		m.syncMediaCtl()
		return m, tea.Batch(waitTrackDone(m.player.DoneChan()), m.syncArtCmd(), m.popLyricsCmd())

	case gaplessMsg:
		// Only advance if the preloaded track matches what is actually next in the queue.
		if peek, ok := m.queue.PeekNext(); ok && peek.Path == msg.Path {
			if tr, ok := m.queue.Next(true); ok {
				if evDur := msg.Duration; evDur > 0 {
					if idx := m.queue.Index(); idx >= 0 && idx < len(m.queue.Tracks()) {
						m.queue.Tracks()[idx].Duration = evDur
					}
				}
				m.onTrackStarted(tr)
			}
		}
		m.syncMediaCtl()
		return m, tea.Batch(waitGapless(m.player.GaplessChan()), m.syncArtCmd(), m.popLyricsCmd())

	case lyricsLoadedMsg:
		if cur, ok := m.queue.Current(); ok && cur.Path == msg.path {
			m.lyricsFetching = false
			if msg.ok && (!m.hasLyrics || (!m.lyricsSheet.Synced && msg.sheet.Synced)) {
				m.lyricsSheet = msg.sheet
				m.hasLyrics = true
				m.lyricsScroll = 0
				m.lyricsScrollPos = 0
				m.lyricsScrollFrom = 0
				m.lyricsScrollTarget = 0
				m.lyricsScrollStart = time.Time{}
				m.lyricsManual = false
				m.lyricsLastActive = -1
				if m.showLyrics {
					m.recenterLyrics()
				}
				m.adjustScroll()
				return m, m.syncArtCmd()
			}
		}
		return m, nil

	case tea.KeyPressMsg:
		wasPlaying := m.player.State() == player.StatePlaying
		wasTrans := m.hasActiveTransition(time.Now())
		wasOverlay := m.showHelp || m.showEQ
		cmd := m.handleKey(msg)
		isOverlay := m.showHelp || m.showEQ
		if !wasOverlay && isOverlay {
			m.art.InvalidatePlacement()
		}
		m.adjustScroll()
		m.syncMediaCtl()
		cmds := []tea.Cmd{cmd, m.syncArtCmd(), m.popLyricsCmd()}
		if (!wasPlaying && m.player.State() == player.StatePlaying) || (!wasTrans && m.hasActiveTransition(time.Now())) {
			cmds = append(cmds, m.kickTick())
		}
		return m, tea.Batch(cmds...)
	}
	return m, nil
}

func (m *Model) playTrack(tr playlist.Track) {
	dur, err := m.player.Play(tr.Path)
	if err != nil {
		m.setStatus(fmt.Sprintf("Playback error: %v", err))
		return
	}
	if dur > 0 {
		if idx := m.queue.Index(); idx >= 0 && idx < len(m.queue.Tracks()) {
			m.queue.Tracks()[idx].Duration = dur
		}
	}
	m.onTrackStarted(tr)
}

func (m *Model) onTrackStarted(tr playlist.Track) {
	m.lib.History.Record(tr.Path)
	m.refreshVirtualStations()
	m.syncCursorToPlaying()
	m.loadLyricsForTrack(tr)
	m.art.LoadTrack(tr.Path)
	if m.cfg.Animations {
		m.titleAnimStart = time.Now()
	}
	m.preloadNextTrack()
}

func (m *Model) triggerSeekFlash() {
	if m.cfg.Animations {
		m.seekFlashUntil = time.Now().Add(260 * time.Millisecond)
	}
}

func (m *Model) loadLyricsForTrack(tr playlist.Track) {
	m.lyricsScroll = 0
	m.lyricsScrollPos = 0
	m.lyricsScrollFrom = 0
	m.lyricsScrollTarget = 0
	m.lyricsScrollStart = time.Time{}
	m.lyricsManual = false
	m.lyricsLastActive = -1
	m.lyricsPending = nil
	m.lyricsFetching = false
	sheet, ok := lyrics.Lookup(tr.Path)
	m.lyricsSheet = sheet
	m.hasLyrics = ok
	if ok && m.showLyrics {
		m.recenterLyrics()
	}
	// If local lyrics are missing OR unsynced, try LRCLIB in the background to upgrade to synced lyrics.
	if (!ok || !sheet.Synced) && m.cfg.LyricsNetwork && tr.Artist != "" && tr.DisplayTitle() != "" {
		cp := tr
		m.lyricsPending = &cp
		m.lyricsFetching = !ok
	}
}

func (m *Model) stepLyricsScroll() {
	if !m.showLyricsPane() || !m.hasLyrics || !m.lyricsSheet.Synced || len(m.lyricsSheet.Lines) == 0 {
		return
	}
	elapsed, _ := m.player.Progress()
	layout := buildLyricsLayout(m.lyricsSheet, m.lyricsPaneInnerWidth())
	activeVisRow, activeLine, _ := layout.activeState(m.lyricsSheet, elapsed)

	if activeLine != m.lyricsLastActive {
		// Line changed: automatically resume auto-follow.
		m.lyricsLastActive = activeLine
		m.lyricsManual = false
	}
	if m.lyricsManual {
		return
	}
	listRows := m.listHeight()
	minScroll, maxScroll := layout.scrollBounds(true, listRows)
	target := float64(max(minScroll, min(maxScroll, activeVisRow-lyricsFocusRow(listRows))))
	if !m.cfg.Animations {
		m.lyricsScrollFrom = target
		m.lyricsScrollTarget = target
		m.lyricsScrollPos = target
		m.lyricsScroll = int(math.Round(target))
		return
	}
	now := time.Now()
	if math.Abs(target-m.lyricsScrollTarget) > 0.01 {
		m.lyricsScrollFrom = m.lyricsScrollPos
		m.lyricsScrollTarget = target
		m.lyricsScrollStart = now
	}
	if m.lyricsScrollStart.IsZero() {
		m.lyricsScrollPos = target
	} else {
		u := float64(now.Sub(m.lyricsScrollStart)) / float64(lyricsScrollEaseDur)
		if u >= 1.0 {
			m.lyricsScrollPos = m.lyricsScrollTarget
		} else if u > 0 {
			ease := 1.0 - math.Pow(1.0-u, 3)
			m.lyricsScrollPos = m.lyricsScrollFrom + (m.lyricsScrollTarget-m.lyricsScrollFrom)*ease
		}
	}
	m.lyricsScroll = int(math.Round(m.lyricsScrollPos))
}

func (m *Model) recenterLyrics() {
	m.lyricsManual = false
	if !m.hasLyrics || len(m.lyricsSheet.Lines) == 0 {
		m.lyricsScroll = 0
		m.lyricsScrollPos = 0
		m.lyricsScrollFrom = 0
		m.lyricsScrollTarget = 0
		m.lyricsScrollStart = time.Time{}
		return
	}
	if !m.lyricsSheet.Synced {
		m.lyricsScroll = 0
		m.lyricsScrollPos = 0
		m.lyricsScrollFrom = 0
		m.lyricsScrollTarget = 0
		m.lyricsScrollStart = time.Time{}
		return
	}
	elapsed, _ := m.player.Progress()
	layout := buildLyricsLayout(m.lyricsSheet, m.lyricsPaneInnerWidth())
	activeVisRow, activeLine, _ := layout.activeState(m.lyricsSheet, elapsed)
	m.lyricsLastActive = activeLine
	listRows := m.listHeight()
	minScroll, maxScroll := layout.scrollBounds(true, listRows)
	target := max(minScroll, min(maxScroll, activeVisRow-lyricsFocusRow(listRows)))
	m.lyricsScroll = target
	m.lyricsScrollPos = float64(target)
	m.lyricsScrollFrom = float64(target)
	m.lyricsScrollTarget = float64(target)
	m.lyricsScrollStart = time.Time{}
}

func (m *Model) popLyricsCmd() tea.Cmd {
	if m.lyricsPending == nil {
		return nil
	}
	tr := *m.lyricsPending
	m.lyricsPending = nil
	return func() tea.Msg {
		sheet, ok := lyrics.FetchLRCLIB(context.Background(), lyrics.Query{
			Artist:   tr.Artist,
			Title:    tr.DisplayTitle(),
			Album:    tr.Album,
			Duration: tr.Duration,
		})
		return lyricsLoadedMsg{path: tr.Path, sheet: sheet, ok: ok}
	}
}

// hasLyricStrip reports whether the Now-Playing lyric strip should be rendered in the deck.
// It is hidden while the full lyrics pane is open or when the active track has no lyrics.
func (m Model) hasLyricStrip() bool {
	if m.showLyricsPane() {
		return false
	}
	if !m.hasLyrics || len(m.lyricsSheet.Lines) == 0 {
		return false
	}
	return m.player.State() != player.StateStopped
}

func (m *Model) lyricStripHeight() int {
	if (m.width > 0 && m.width < 70) || (m.height > 0 && m.height < 22) {
		return 1
	}
	return 2
}

// lyricStripBlockHeight returns total rows occupied by the strip (1 blank above + lines + 1 blank below),
// or 0 when the strip is hidden.
func (m *Model) lyricStripBlockHeight() int {
	if !m.hasLyricStrip() {
		return 0
	}
	return m.lyricStripHeight() + 2
}

func (m *Model) deckInnerHeight() int {
	// nowRow (1) + divider (1) + vis + seekRow (1) + lyricStripBlock (0 or 3..4) + ctrlRow (1)
	return m.visHeight() + 4 + m.lyricStripBlockHeight()
}

func (m *Model) artDims(deckInnerW int) (cols, rows int, ok bool) {
	if m.art == nil || m.art.Protocol() == ui.ArtNone || deckInnerW < 70 {
		return 0, 0, false
	}
	deckH := m.deckInnerHeight()
	// 1-cell margin top and bottom, capped at 9-10 rows so visualizer/progress/lyrics get room.
	rows = min(10, deckH-2)
	if rows < 4 {
		return 0, 0, false
	}
	cols = int(math.Round(float64(rows) * m.art.CellAspect() * m.art.ImageAspect()))
	maxCols := min(deckInnerW/3, deckInnerW-49) // reserve 3 margin/gap cols + >=46 right cols
	if maxCols < 6 {
		return 0, 0, false
	}
	cols = max(6, min(cols, maxCols))
	return cols, rows, true
}

func (m *Model) syncArtCmd() tea.Cmd {
	if m.headless || m.art == nil || m.art.Protocol() != ui.ArtKitty {
		return nil
	}
	cleanup := m.art.DrainCleanup()
	if m.quitting || m.showHelp || m.showEQ {
		if seq := m.art.InvalidatePlacement(); seq != "" {
			cleanup += seq
		}
		cleanup += m.art.DrainCleanup()
		if cleanup != "" {
			return tea.Raw(cleanup)
		}
		return nil
	}
	w := m.width
	if w == 0 {
		w = 96
	}
	innerW := max(20, w-4)
	cols, rows, ok := m.artDims(innerW)
	if !ok || !m.art.HasArt() {
		if seq := m.art.Cleanup(); seq != "" {
			cleanup += seq
		}
		if cleanup != "" {
			return tea.Raw(cleanup)
		}
		return nil
	}
	_, tx := m.art.Render(cols, rows, m.styles.Theme.BG)
	combined := cleanup + tx
	if combined != "" {
		return tea.Raw(combined)
	}
	return nil
}

func (m *Model) preloadNextTrack() {
	if nxt, ok := m.queue.PeekNext(); ok {
		m.player.PreloadNext(nxt.Path)
	} else {
		m.player.PreloadNext("")
	}
}

func (m *Model) loadLyricsFor(path string) {
	m.lyricsScroll = 0
	sheet, ok := lyrics.Lookup(path)
	m.lyricsSheet = sheet
	m.hasLyrics = ok
}

func (m *Model) selectStation(idx int) {
	if idx < 0 || idx >= len(m.stations) {
		return
	}
	m.activeStation = idx
	m.stationCursor = idx
	st := m.stations[idx]
	m.cfg.LastStation = st.Name
	m.queue.SetTracks(st.Tracks)
	m.searchQuery = ""
	m.searching = false
	m.trackCursor = 0
	m.trackScroll = 0
	m.rebuildFilter()
	m.setStatus(fmt.Sprintf("Station: %s (%d tracks)", st.Name, len(st.Tracks)))
}

func (m *Model) refreshVirtualStations() {
	fresh := m.lib.Stations()
	// Keep CLI Arguments station if present at index 0.
	if len(m.stations) > 0 && m.stations[0].ID == "args" {
		m.stations = append([]library.Station{m.stations[0]}, fresh...)
	} else {
		m.stations = fresh
	}
	if m.activeStation >= len(m.stations) {
		m.activeStation = 0
	}
}

func (m *Model) rebuildFilter() {
	tracks := m.queue.Tracks()
	m.filteredIdx = m.filteredIdx[:0]
	if strings.TrimSpace(m.searchQuery) == "" {
		for i := range tracks {
			m.filteredIdx = append(m.filteredIdx, i)
		}
	} else {
		type scored struct {
			idx   int
			score int
		}
		var matches []scored
		for i, tr := range tracks {
			if sc, ok := library.FuzzyMatch(m.searchQuery, tr); ok {
				matches = append(matches, scored{idx: i, score: sc})
			}
		}
		slices.SortStableFunc(matches, func(a, b scored) int {
			return cmp.Compare(b.score, a.score) // highest score first
		})
		for _, match := range matches {
			m.filteredIdx = append(m.filteredIdx, match.idx)
		}
	}
	if m.trackCursor >= len(m.filteredIdx) {
		m.trackCursor = max(0, len(m.filteredIdx)-1)
	}
}

func (m *Model) syncCursorToPlaying() {
	playingIdx := m.queue.Index()
	for row, idx := range m.filteredIdx {
		if idx == playingIdx {
			m.trackCursor = row
			return
		}
	}
}

func (m *Model) setStatus(msg string) {
	m.statusMsg = msg
	m.statusExpiry = time.Now().Add(3 * time.Second)
}

func (m *Model) saveConfig() {
	m.cfg.Visualizer = m.vis.Name()
	m.cfg.VolumeDB = m.player.VolumeDB()
	m.cfg.Shuffle = m.queue.Shuffle()
	m.cfg.Repeat = m.queue.Repeat().String()
	m.cfg.EQEnabled, m.cfg.EQBands = m.player.EQState()
	m.cfg.Speed = m.player.Speed()
	m.cfg.ReplayGain = string(m.player.ReplayGainMode())
	_ = config.Save(m.cfg)
}

func (m *Model) visHeight() int {
	// Reclaim rows for a taller visualizer whenever the deck lyric strip is hidden
	// (full lyrics pane open or track has no lyrics).
	if m.hasLyricStrip() {
		switch {
		case m.height >= 36:
			return 6
		case m.height >= 26:
			return 5
		case m.height >= 22:
			return 4
		default:
			return 2
		}
	}
	switch {
	case m.height >= 36:
		return 8
	case m.height >= 26:
		return 7
	case m.height >= 22:
		return 6
	default:
		return 4
	}
}

func (m *Model) listHeight() int {
	// Exact chrome height:
	//   top header bar:  1 line
	//   deck box:        deckInnerHeight + 2 (borders)
	//   library boxes:   4 lines (rounded borders 2 + header 1 + divider 1)
	//   footer:          1 line
	chrome := 1 + (m.deckInnerHeight() + 2) + 4 + 1
	return max(1, m.height-chrome)
}

func (m *Model) adjustScroll() {
	h := m.listHeight()
	if m.trackCursor < m.trackScroll {
		m.trackScroll = m.trackCursor
	} else if m.trackCursor >= m.trackScroll+h {
		m.trackScroll = m.trackCursor - h + 1
	}
	if m.trackScroll < 0 {
		m.trackScroll = 0
	}

	if m.stationCursor < m.stationScroll {
		m.stationScroll = m.stationCursor
	} else if m.stationCursor >= m.stationScroll+h {
		m.stationScroll = m.stationCursor - h + 1
	}
	if m.stationScroll < 0 {
		m.stationScroll = 0
	}
}

func (m *Model) currentTrackOrSelected() (playlist.Track, bool) {
	if tr, ok := m.queue.Current(); ok && m.player.State() != player.StateStopped {
		return tr, true
	}
	if m.trackCursor >= 0 && m.trackCursor < len(m.filteredIdx) {
		idx := m.filteredIdx[m.trackCursor]
		return m.queue.Tracks()[idx], true
	}
	return playlist.Track{}, false
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "--:--"
	}
	total := int(d.Seconds())
	mins := total / 60
	secs := total % 60
	if mins >= 60 {
		return fmt.Sprintf("%d:%02d:%02d", mins/60, mins%60, secs)
	}
	return fmt.Sprintf("%02d:%02d", mins, secs)
}
