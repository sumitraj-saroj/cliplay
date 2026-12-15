package model

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sumit/cliplay/library"
	"github.com/sumit/cliplay/player"
	"github.com/sumit/cliplay/ui"
)

// View renders the Bubbletea v2 view with strict width and height bounds
// so lines never wrap unexpectedly and the footer is never clipped.
func (m Model) View() tea.View {
	if m.quitting || m.headless {
		return tea.NewView("")
	}
	w := m.width
	h := m.height
	if w == 0 {
		w = 96
	}
	if h == 0 {
		h = 30
	}
	if w < 44 || h < 15 {
		v := tea.NewView(fmt.Sprintf("Terminal too small (%dx%d). Resize to at least 44x15.", w, h))
		v.AltScreen = true
		return v
	}

	var body string
	switch {
	case m.showHelp:
		body = m.renderHelp(w, h)
	case m.showEQ:
		body = m.renderEQOverlay(w, h)
	default:
		header := m.renderTopBar(w)
		deck := m.renderDeck(w)
		footer := m.renderFooter(w)

		// Expand the library boxes to fill all remaining vertical space right down to the footer.
		usedH := lipgloss.Height(header) + lipgloss.Height(deck) + lipgloss.Height(footer)
		libH := max(5, h-usedH)
		libView := m.renderLibrary(w, libH)

		body = lipgloss.JoinVertical(lipgloss.Left, header, deck, libView, footer)
	}

	view := tea.NewView(body)
	view.AltScreen = true
	view.BackgroundColor = m.styles.BG
	view.ForegroundColor = m.styles.FG
	return view
}

// renderTopBar renders a crisp 1-line chrome strip above the player deck.
func (m Model) renderTopBar(width int) string {
	s := m.styles
	innerW := max(20, width-2)

	stationName := "Library"
	if m.activeStation >= 0 && m.activeStation < len(m.stations) {
		stationName = m.stations[m.activeStation].Name
	}

	left := s.BrandBadge.Render("◆ CLIPLAY") + "  " + s.Header.Render(stationName)
	right := s.WarningText.Render("●") + " " + s.Subtle.Render("OFFLINE")
	return " " + joinSpread(left, right, innerW)
}

// renderDeck renders the unified Hi-Fi player deck:
// Optional left column: embedded/folder album art (Kitty graphics or half-block fallback)
// Right column:
//   Row 1: Now Playing + Format
//   Row 2: Visualizer Stage
//   Row 3: Seek Bar with elapsed/total timestamps on both ends
//   Row 3b (optional): Active synced lyric line
//   Row 4: Transport / Volume (%) / Mode Telemetry
func (m Model) activeAccent() color.Color {
	if m.cfg.ArtAccent && m.art != nil {
		if dom, ok := m.art.DominantColor(); ok {
			return ui.BlendCoverAccent(dom, m.styles.Theme)
		}
	}
	return m.styles.Accent
}

func (m Model) renderDeck(width int) string {
	s := m.styles
	ic := m.icons
	// DeckBox has Border (2) + Padding(0, 1) (2) = 4 horizontal chrome cells.
	// Outer width = width; inner content width = width - 4.
	innerW := max(20, width-4)
	deckH := m.deckInnerHeight()

	artCols, artRows, showArt := m.artDims(innerW)
	contentW := innerW
	var artPanel string
	if showArt {
		var rawArt string
		if m.art.HasArt() {
			rawArt, _ = m.art.Render(artCols, artRows, s.Theme.BG)
		} else {
			rawArt = ui.RenderArtPlaceholder(artCols, artRows, ic.Lyric, s)
		}
		if rawArt != "" {
			// 1-cell margin on all sides, vertically centered within deckH.
			topPad := max(1, (deckH-artRows)/2)
			botPad := max(1, deckH-artRows-topPad)
			slotW := artCols + 2
			blank := strings.Repeat(" ", slotW)
			var panelLines []string
			for range topPad {
				panelLines = append(panelLines, blank)
			}
			for _, ln := range strings.Split(rawArt, "\n") {
				panelLines = append(panelLines, " "+ln+" ")
			}
			for range botPad {
				panelLines = append(panelLines, blank)
			}
			artPanel = strings.Join(panelLines, "\n")
			contentW = innerW - slotW - 1
		} else {
			showArt = false
		}
	}

	state := m.player.State()
	var stateIcon, stateLabel string
	switch state {
	case player.StatePlaying:
		stateIcon = s.GreenText.Render("●")
		stateLabel = s.GreenText.Render("PLAYING")
	case player.StatePaused:
		stateIcon = s.PeakText.Render("⏸")
		stateLabel = s.PeakText.Render("PAUSED ")
	default:
		stateIcon = s.Subtle.Render("■")
		stateLabel = s.Subtle.Render("STOPPED")
	}

	// Row 1: Now Playing + Format badge (timestamps now flank the progress bar)
	elapsed, total := m.player.Progress()

	var rightMeta string
	var favBadge string
	var trackMain string
	titleSt := m.titleTransitionStyle()
	if tr, ok := m.queue.Current(); ok {
		rightMeta = s.Pill.Render(tr.Format)
		if m.lib.Favorites.Has(tr.Path) {
			favBadge = " " + s.PeakText.Render("♥")
		}
		maxTitle := max(10, contentW-lipgloss.Width(rightMeta)-lipgloss.Width(favBadge)-4)
		title := tr.DisplayTitle()
		if tr.Artist != "" {
			combined := title + "  " + tr.Artist
			if len([]rune(combined)) <= maxTitle {
				trackMain = titleSt.Render(title) + "  " + s.Subtle.Render(tr.Artist)
			} else {
				trackMain = titleSt.Render(truncate(tr.DisplayLine(), maxTitle))
			}
		} else {
			trackMain = titleSt.Render(truncate(title, maxTitle))
		}
	} else {
		maxMsg := max(10, contentW-4)
		trackMain = s.Subtle.Render(truncate("Drop audio files into "+m.lib.RootDir+" and press R", maxMsg))
	}
	nowRow := joinSpread(stateIcon+" "+trackMain+favBadge, rightMeta, contentW)

	// Row 2: Visualizer Stage
	visH := m.visHeight()
	if state == player.StatePlaying {
		m.player.CopyStereo(m.sampleBuf)
	}
	visView := m.vis.RenderState(m.sampleBuf, m.player.SampleRate(), contentW, visH, state == player.StatePlaying, state == player.StatePaused, s)

	// Row 3: Progress bar with elapsed (accent) on left and total (dim) on right
	seekFlash := m.cfg.Animations && !m.seekFlashUntil.IsZero() && time.Now().Before(m.seekFlashUntil)
	seekRow := renderProgressBar(elapsed, total, contentW, seekFlash, m.activeAccent(), s)

	// Row 4: Telemetry Strip (State · Volume % · Speed/EQ · Shuffle · Repeat · Visualizer)
	volMeter := renderVolumeMeter(m.player.VolumeDB(), m.player.Muted(), contentW < 62, ic, s)
	leftCtrl := stateLabel + s.Divider.Render("  │  ") + volMeter
	if sp := m.player.Speed(); sp != 1.0 {
		leftCtrl += "  " + s.PeakText.Render(fmt.Sprintf("%.2fx", sp))
	}
	if eqOn, _ := m.player.EQState(); eqOn {
		leftCtrl += "  " + s.AccentBold.Render("EQ")
	}

	shuf := s.Subtle.Render(ic.Shuffle)
	if m.queue.Shuffle() {
		shuf = s.AccentBold.Render(ic.Shuffle)
	}
	var rpt string
	switch m.queue.Repeat() {
	case 0: // RepeatOff
		rpt = s.Subtle.Render(ic.Repeat)
	case 1: // RepeatAll
		rpt = s.AccentBold.Render(ic.Repeat + ":all")
	default: // RepeatOne
		rpt = s.AccentBold.Render(ic.RepeatOne)
	}
	visLabel := ic.Vis + " " + m.vis.Name()
	visPill := s.Subtle.Render(visLabel)
	if state == player.StatePlaying {
		visPill = s.AccentBold.Render(visLabel)
	}
	rightCtrl := shuf + "  " + rpt + s.Divider.Render("  │  ") + visPill
	if lipgloss.Width(leftCtrl)+lipgloss.Width(rightCtrl)+2 > contentW {
		rightCtrl = visPill
	}
	ctrlRow := joinSpread(leftCtrl, rightCtrl, contentW)

	divider := s.Divider.Render(strings.Repeat("─", contentW))
	deckRows := []string{nowRow, divider, visView, seekRow}
	if m.hasLyricStrip() {
		lyricLines := m.renderLyricStrip(elapsed, contentW, m.lyricStripHeight(), true, m.activeAccent(), s)
		deckRows = append(deckRows, lyricLines...)
	}
	deckRows = append(deckRows, ctrlRow)
	rightCol := lipgloss.JoinVertical(lipgloss.Left, deckRows...)

	content := rightCol
	if showArt {
		content = lipgloss.JoinHorizontal(lipgloss.Top, artPanel, " ", rightCol)
	}
	return s.DeckBox.Width(width).Render(content)
}

// renderLyricStrip renders a centered 1- or 2-line lyric strip framed by one blank row
// above and below: bright current line + dim next line for synced lyrics, plain centered
// lines for unsynced lyrics, and nil (no strip) when absent or when the full pane is open.
func (m Model) renderLyricStrip(elapsed time.Duration, width, numLines int, active bool, accent color.Color, s ui.Styles) []string {
	if !active || m.showLyricsPane() || !m.hasLyrics || len(m.lyricsSheet.Lines) == 0 || width < 8 || numLines <= 0 {
		return nil
	}

	blank := strings.Repeat(" ", width)
	content := make([]string, numLines)
	for i := range content {
		content[i] = blank
	}

	centerLine := func(txt string, st lipgloss.Style) string {
		if txt == "" {
			return blank
		}
		clipped := truncate(txt, max(4, width-2))
		return lipgloss.PlaceHorizontal(width, lipgloss.Center, st.Render(clipped))
	}

	hasText := false
	if m.lyricsSheet.Synced {
		idx := m.lyricsSheet.ActiveIndex(elapsed)
		curSt := lipgloss.NewStyle().Foreground(accent).Bold(true)
		if idx >= 0 {
			if cur := strings.TrimSpace(m.lyricsSheet.Lines[idx].Text); cur != "" {
				content[0] = centerLine(cur, curSt)
				hasText = true
			}
		}
		if numLines >= 2 {
			start := max(0, idx+1)
			for i := start; i < len(m.lyricsSheet.Lines); i++ {
				if nxt := strings.TrimSpace(m.lyricsSheet.Lines[i].Text); nxt != "" {
					content[1] = centerLine(nxt, s.LyricDist2)
					hasText = true
					break
				}
			}
		} else if !hasText {
			// Single-line strip before the first vocal: show first upcoming line dim.
			for i := max(0, idx+1); i < len(m.lyricsSheet.Lines); i++ {
				if nxt := strings.TrimSpace(m.lyricsSheet.Lines[i].Text); nxt != "" {
					content[0] = centerLine(nxt, s.LyricDist2)
					hasText = true
					break
				}
			}
		}
	} else {
		// Unsynced lyrics: show the first lines plainly with no highlighting or scrolling.
		row := 0
		for _, l := range m.lyricsSheet.Lines {
			if row >= numLines {
				break
			}
			if txt := strings.TrimSpace(l.Text); txt != "" {
				content[row] = centerLine(txt, s.LyricDist1)
				hasText = true
				row++
			}
		}
	}

	if !hasText {
		// Still reserve blank framed rows only if lyrics exist (e.g. mid-instrumental break),
		// never emitting stray punctuation.
		return append([]string{blank}, append(content, blank)...)
	}
	out := make([]string, 0, numLines+2)
	out = append(out, blank)
	out = append(out, content...)
	out = append(out, blank)
	return out
}

// titleTransitionStyle provides a cheap 3-step fade-in on track change when animations are enabled.
func (m Model) titleTransitionStyle() lipgloss.Style {
	s := m.styles
	if !m.cfg.Animations || m.titleAnimStart.IsZero() {
		return s.Header
	}
	dt := time.Since(m.titleAnimStart)
	switch {
	case dt < 80*time.Millisecond:
		return s.Subtle
	case dt < 160*time.Millisecond:
		return s.AccentText
	case dt < 240*time.Millisecond:
		return s.AccentBold
	default:
		return s.Header
	}
}

// renderLibrary renders Stations and Tracks inside consistent rounded boxes,
// highlighting the focused pane's border with the theme accent color.
func (m Model) renderLibrary(width, totalH int) string {
	s := m.styles
	// totalH includes 2 rounded border lines + 2 header/divider lines + listRows rows.
	listRows := max(1, totalH-4)

	focusedStyle := s.PaneBoxFocused.BorderForeground(m.activeAccent())

	if !m.showStations || width < 66 {
		innerW := max(20, width-4)
		if m.showLyricsPane() {
			return focusedStyle.Width(width).Render(m.renderLyricsColumn(innerW, listRows, true))
		}
		return focusedStyle.Width(width).Render(m.renderTrackColumn(innerW, listRows, true))
	}

	leftBoxW := min(28, max(20, width/4))
	gapW := 1
	rightBoxW := max(24, width-leftBoxW-gapW)

	leftStyle := s.PaneBox
	rightStyle := s.PaneBox
	if m.focus == focusStations {
		leftStyle = focusedStyle
	} else {
		rightStyle = focusedStyle
	}

	leftCol := leftStyle.Width(leftBoxW).Render(m.renderStationColumn(max(12, leftBoxW-4), listRows))
	rightInnerW := max(20, rightBoxW-4)
	var rightBody string
	if m.showLyricsPane() {
		rightBody = m.renderLyricsColumn(rightInnerW, listRows, m.focus == focusTracks)
	} else {
		rightBody = m.renderTrackColumn(rightInnerW, listRows, m.focus == focusTracks)
	}
	rightCol := rightStyle.Width(rightBoxW).Render(rightBody)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftCol, " ", rightCol)
}

func (m Model) renderStationColumn(w, listRows int) string {
	s := m.styles
	ic := m.icons
	titleStyle := s.Subtle
	if m.focus == focusStations {
		titleStyle = s.Title
	}

	header := padToWidth(titleStyle.Render("STATIONS"), w)
	rule := s.Divider.Render(strings.Repeat("─", w))
	rows := make([]string, 0, listRows+2)
	rows = append(rows, header, rule)

	end := min(len(m.stations), m.stationScroll+listRows)
	for i := m.stationScroll; i < end; i++ {
		st := m.stations[i]
		icon := stationIcon(st, ic)
		displayName := strings.TrimPrefix(st.Name, "♥ ")
		countStr := fmt.Sprintf(" %d ", len(st.Tracks))
		prefix := " " + icon + " "
		prefixW := lipgloss.Width(prefix)
		labelMax := max(4, w-prefixW-len(countStr))
		name := truncate(displayName, labelMax)
		namePadded := padRight(name, labelMax)
		plain := prefix + namePadded + countStr

		var rendered string
		switch {
		case m.focus == focusStations && i == m.stationCursor:
			rendered = s.RowSelected.Render(plain)
		case i == m.activeStation:
			rendered = s.RowActive.Render(plain)
		case st.Kind == library.StationFolder:
			rendered = s.Subtle.Render(prefix) + s.Row.Render(namePadded) + s.VeryDim.Render(countStr)
		default:
			rendered = s.AccentText.Render(prefix) + s.Row.Render(namePadded) + s.VeryDim.Render(countStr)
		}
		rows = append(rows, rendered)
	}
	for len(rows) < listRows+2 {
		rows = append(rows, strings.Repeat(" ", w))
	}
	return strings.Join(rows, "\n")
}

func stationIcon(st library.Station, ic ui.IconSet) string {
	if st.ID == "args" {
		return ic.StationArgs
	}
	switch st.Kind {
	case library.StationAll:
		return ic.StationAll
	case library.StationFavorites:
		return ic.StationFav
	case library.StationRecent:
		return ic.StationRecent
	default:
		return ic.StationFolder
	}
}

var eqGlyphFrames = []string{"▂▆▄", "▅▃▇", "▇▅▂", "▃▇▅", "▆▂▆", "▄▅▃"}

func (m Model) playingPrefix(state player.State) string {
	if state == player.StatePaused {
		return padRight(" "+m.icons.Pause, 4)
	}
	if !m.cfg.Animations {
		return "▂▆▄ "
	}
	idx := (m.tickCount / 4) % len(eqGlyphFrames)
	return eqGlyphFrames[idx] + " "
}

func marqueeSlice(s string, width, tick int, playing bool) string {
	runes := []rune(s)
	if len(runes) <= width || width <= 0 {
		return truncate(s, width)
	}
	stepDiv := 8 // ~266ms per char at 30 FPS
	if !playing {
		stepDiv = 1 // 500ms per char at 2 FPS
	}
	const hold = 6
	sep := []rune("   ·   ")
	loop := append(append([]rune(nil), runes...), sep...)
	cycle := len(loop) + hold
	phase := (tick / stepDiv) % cycle
	offset := 0
	if phase > hold {
		offset = phase - hold
	}
	out := make([]rune, width)
	for i := range width {
		out[i] = loop[(offset+i)%len(loop)]
	}
	return string(out)
}

func (m Model) renderTrackColumn(w, listRows int, focused bool) string {
	s := m.styles
	titleStyle := s.Subtle
	if focused {
		titleStyle = s.Title
	}

	var headerLeft, headerRight string
	if m.searching {
		headerLeft = s.AccentText.Render("/ " + m.searchQuery + "█")
		headerRight = s.Subtle.Render(fmt.Sprintf("%d matches", len(m.filteredIdx)))
	} else if m.searchQuery != "" {
		headerLeft = titleStyle.Render("TRACKS") + "  " + s.PeakText.Render(fmt.Sprintf("filter: %q", m.searchQuery))
		headerRight = s.Subtle.Render(fmt.Sprintf("%d / %d", len(m.filteredIdx), m.queue.Len()))
	} else {
		headerLeft = titleStyle.Render("TRACKS")
		noun := "tracks"
		if len(m.filteredIdx) == 1 {
			noun = "track"
		}
		headerRight = s.Subtle.Render(fmt.Sprintf("%d %s", len(m.filteredIdx), noun))
	}

	header := joinSpread(headerLeft, headerRight, w)
	rule := s.Divider.Render(strings.Repeat("─", w))
	rows := make([]string, 0, listRows+2)
	rows = append(rows, header, rule)

	playingIdx := m.queue.Index()
	state := m.player.State()
	isActivePlay := state != player.StateStopped

	totalRows := len(m.filteredIdx)
	hasScroll := totalRows > listRows
	contentW := w
	if hasScroll {
		contentW = max(20, w-1)
	}

	// Determine exact duration column width so long tracks (e.g. 18:05:33) never shift the scrollbar.
	durW := 5
	tracks := m.queue.Tracks()
	for _, tr := range tracks {
		if w := len(formatDuration(tr.Duration)); w > durW {
			durW = w
		}
	}

	showFormat := contentW >= 54
	showArtist := contentW >= 46
	const prefixW = 4
	const favW = 2
	durColW := durW + 2 // " " + dur + " "
	fmtColW := 0
	if showFormat {
		fmtColW = 5 // " %-4s"
	}
	midW := max(8, contentW-prefixW-favW-durColW-fmtColW)
	artistW := 0
	titleW := midW
	if showArtist && midW >= 24 {
		artistW = max(10, min(22, midW/3))
		titleW = max(8, midW-artistW-2) // 2-space gap between title & artist
	} else {
		showArtist = false
	}

	// Precompute scrollbar thumb geometry.
	thumbH := 1
	thumbTop := 0
	if hasScroll {
		thumbH = max(1, (listRows*listRows)/totalRows)
		maxScroll := max(1, totalRows-listRows)
		thumbTop = (m.trackScroll * (listRows - thumbH)) / maxScroll
	}

	if totalRows == 0 {
		rows = append(rows, padToWidth(s.Subtle.Render("  No matching tracks — press R to rescan or Tab to switch station"), w))
	} else {
		end := min(totalRows, m.trackScroll+listRows)
		prevArtist := ""
		for visRow := m.trackScroll; visRow < end; visRow++ {
			qIdx := m.filteredIdx[visRow]
			tr := tracks[qIdx]

			isPlayingRow := isActivePlay && qIdx == playingIdx
			isSelectedRow := focused && visRow == m.trackCursor

			prefix := fmt.Sprintf("%3d ", qIdx+1)
			if isPlayingRow {
				prefix = m.playingPrefix(state)
			}
			fav := "  "
			if m.lib.Favorites.Has(tr.Path) {
				fav = "♥ "
			}

			rawTitle := tr.DisplayTitle()
			var titleText string
			if isSelectedRow && m.cfg.Animations && len([]rune(rawTitle)) > titleW {
				titleText = padRight(marqueeSlice(rawTitle, titleW, m.tickCount, state == player.StatePlaying), titleW)
			} else {
				titleText = padRight(truncate(rawTitle, titleW), titleW)
			}

			artistNorm := strings.ToLower(strings.TrimSpace(tr.Artist))
			sameArtist := artistNorm != "" && artistNorm == prevArtist
			prevArtist = artistNorm

			var artistCol string
			if showArtist {
				artistCol = "  " + padRight(truncate(tr.Artist, artistW), artistW)
			}

			durCol := fmt.Sprintf(" %*s ", durW, formatDuration(tr.Duration))
			fmtCol := ""
			if showFormat {
				fmtCol = fmt.Sprintf(" %-4s", truncate(tr.Format, 4))
			}

			var rowStr string
			switch {
			case isSelectedRow:
				rowStr = s.RowSelected.Render(prefix + fav + titleText + artistCol + durCol + fmtCol)
			case isPlayingRow:
				artistStyled := ""
				if showArtist {
					if sameArtist {
						artistStyled = s.VeryDim.Render(artistCol)
					} else {
						artistStyled = s.Subtle.Render(artistCol)
					}
				}
				favStyled := fav
				if fav == "♥ " {
					favStyled = s.PeakText.Render(fav)
				}
				rowStr = s.RowPlaying.Render(prefix) + favStyled + s.RowPlaying.Render(titleText) +
					artistStyled + s.Subtle.Render(durCol) + s.VeryDim.Render(fmtCol)
			default:
				favStyled := fav
				if fav == "♥ " {
					favStyled = s.PeakText.Render(fav)
				}
				artistStyled := ""
				if showArtist {
					if sameArtist {
						artistStyled = s.VeryDim.Render(artistCol)
					} else {
						artistStyled = s.Subtle.Render(artistCol)
					}
				}
				rowStr = s.VeryDim.Render(prefix) + favStyled + s.RowBright.Render(titleText) +
					artistStyled + s.Subtle.Render(durCol) + s.VeryDim.Render(fmtCol)
			}

			if hasScroll {
				rowIdx := visRow - m.trackScroll
				if rowIdx >= thumbTop && rowIdx < thumbTop+thumbH {
					if focused {
						rowStr += s.AccentText.Render("┃")
					} else {
						rowStr += s.Subtle.Render("┃")
					}
				} else {
					rowStr += s.Divider.Render("│")
				}
			}
			rows = append(rows, rowStr)
		}
	}

	for len(rows) < listRows+2 {
		rows = append(rows, strings.Repeat(" ", w))
	}
	return strings.Join(rows, "\n")
}

// renderFooter renders a guaranteed 1-line, context-aware, grouped keycap bar.
func (m Model) renderFooter(width int) string {
	s := m.styles
	maxW := max(20, width-2)

	if m.statusMsg != "" {
		return " " + s.AccentText.Render(truncate("› "+m.statusMsg, maxW))
	}

	right := s.KeyCap.Render("?") + " " + s.Subtle.Render("Help") + "  " +
		s.KeyCap.Render("q") + " " + s.Subtle.Render("Quit")
	rightW := lipgloss.Width(right)
	if rightW+12 > maxW {
		right = s.KeyCap.Render("q") + " " + s.Subtle.Render("Quit")
		rightW = lipgloss.Width(right)
	}
	availLeft := max(0, maxW-rightW-2)

	hint := func(key, label string, accent bool) string {
		if accent {
			return s.KeyCapAccent.Render(key) + " " + s.Subtle.Render(label)
		}
		return s.KeyCap.Render(key) + " " + s.Subtle.Render(label)
	}

	var groups [][]string
	switch {
	case m.searching:
		groups = [][]string{
			{hint("Enter", "Play", true), hint("↑/↓", "Select", false), hint("Esc", "Clear", false)},
		}
	case m.showLyricsPane() && m.focus == focusTracks:
		groups = [][]string{
			// Lyrics navigation
			{hint("j/k", "Scroll", false), hint("g", "Center", false), hint("L", "Tracks", true)},
			// Playback
			{hint("Space", "Play", false), hint("←/→", "Seek", false)},
			// Navigation
			{hint("Tab", "Stations", false)},
		}
	case m.focus == focusStations:
		groups = [][]string{
			// Navigation
			{hint("Enter", "Open", true), hint("Tab", "Tracks", false)},
			// Playback
			{hint("Space", "Play", false)},
			// View
			{hint("v", "Vis", false), hint("t", "Theme", false)},
		}
	default: // focusTracks
		groups = [][]string{
			// Playback
			{hint("Space", "Play", true), hint("n/b", "Skip", false), hint("←/→", "Seek", false)},
			// Navigation
			{hint("Tab", "Stations", false), hint("/", "Search", false), hint("f", "Fav", false)},
			// View
			{hint("e", "EQ", false), hint("L", "Lyrics", false), hint("v", "Vis", false), hint("t", "Theme", false)},
		}
	}

	groupSep := s.Divider.Render(" │ ")
	groupSepW := lipgloss.Width(groupSep)

	var b strings.Builder
	curW := 0
	wroteAny := false
	for _, grp := range groups {
		firstInGrp := true
		for _, item := range grp {
			iw := lipgloss.Width(item)
			sepStr := ""
			sepW := 0
			if wroteAny {
				if firstInGrp {
					sepStr = groupSep
					sepW = groupSepW
				} else {
					sepStr = "  "
					sepW = 2
				}
			}
			if curW+sepW+iw > availLeft {
				continue
			}
			b.WriteString(sepStr)
			b.WriteString(item)
			curW += sepW + iw
			wroteAny = true
			firstInGrp = false
		}
	}
	return " " + joinSpread(b.String(), right, maxW)
}

func (m Model) renderHelp(width, height int) string {
	s := m.styles
	lines := []string{
		s.Title.Render("◆ CLIPLAY — KEYBINDINGS"),
		"",
		s.Header.Render("Playback"),
		"  Space / p      Play or pause",
		"  Enter          Play selected track or open station",
		"  x              Stop playback",
		"  n / >          Next track",
		"  b / <          Previous track",
		"  ← / → (h/l)    Seek -5s / +5s",
		"  + / -          Volume up / down",
		"  m              Mute / unmute",
		"  [ / ] / \\      Speed -0.05x / +0.05x / reset 1.0x",
		"  z / r          Toggle shuffle / cycle repeat (off/all/one)",
		"  e / E          Open 10-band EQ / cycle ReplayGain (off/track/album)",
		"  L              Toggle full karaoke Lyrics pane (j/k scroll, g center)",
		"",
		s.Header.Render("Library & Stations"),
		"  Tab            Switch focus between Stations and Tracks",
		"  s              Toggle Stations sidebar",
		"  /              Fuzzy search tracks (Esc to clear)",
		"  f              Toggle ♥ Favorite on current/selected track",
		"  a              Queue selected track to play next",
		"  R              Rescan music directory",
		"",
		s.Header.Render("Appearance"),
		"  v / V          Next / previous visualizer (10 modes)",
		"  t              Cycle theme (Omarchy live sync + built-ins)",
		"  ? / Ctrl+K     Toggle this help overlay",
		"  q / Ctrl+C     Quit and save settings",
		"",
		s.Subtle.Render("Press Esc, ?, or Enter to close."),
	}
	box := s.DeckBox.Width(min(64, width-4)).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderProgressBar(elapsed, total time.Duration, width int, flash bool, accent color.Color, s ui.Styles) string {
	barSt := lipgloss.NewStyle().Foreground(accent)
	if flash {
		barSt = s.PeakText.Bold(true)
	}
	leftTS := barSt.Render(formatDuration(elapsed))
	rightTS := s.Subtle.Render(formatDuration(total))
	barW := width - lipgloss.Width(leftTS) - lipgloss.Width(rightTS) - 2
	if barW < 4 {
		return joinSpread(leftTS, rightTS, width)
	}
	if total <= 0 {
		return leftTS + " " + s.Divider.Render(strings.Repeat("─", barW)) + " " + rightTS
	}
	frac := max(0.0, min(1.0, elapsed.Seconds()/total.Seconds()))
	pos := int(math.Round(frac * float64(barW-1)))
	filled := strings.Repeat("━", pos)
	head := "╸"
	if pos >= barW-1 {
		head = "━"
	}
	rem := strings.Repeat("─", max(0, barW-1-pos))
	return leftTS + " " + barSt.Render(filled+head) + s.Divider.Render(rem) + " " + rightTS
}

// volumePercent maps player volume dB [-30, +6] to 0-100%.
func volumePercent(db float64, muted bool) int {
	if muted || db <= -30 {
		return 0
	}
	pct := int(math.Round((db + 30.0) / 36.0 * 100.0))
	return max(0, min(100, pct))
}

func renderVolumeMeter(db float64, muted, compact bool, ic ui.IconSet, s ui.Styles) string {
	slots := 10
	if compact {
		slots = 6
	}
	pct := volumePercent(db, muted)
	if pct == 0 {
		return fmt.Sprintf("%s %s %s",
			s.ErrorText.Render(ic.VolMute),
			s.Divider.Render(strings.Repeat("▱", slots)),
			s.ErrorText.Render("0%"),
		)
	}
	blocks := int(math.Round(float64(pct) / 100.0 * float64(slots)))
	blocks = max(1, min(slots, blocks))
	volIcon := ic.VolHigh
	if pct < 50 {
		volIcon = ic.VolLow
	}
	bar := s.AccentText.Render(strings.Repeat("▰", blocks)) +
		s.Divider.Render(strings.Repeat("▱", slots-blocks))
	return fmt.Sprintf("%s %s %s",
		s.AccentText.Render(volIcon),
		bar,
		s.Subtle.Render(fmt.Sprintf("%d%%", pct)),
	)
}

func joinSpread(left, right string, width int) string {
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	if lw+rw+1 > width {
		// Prevent wrap by dropping gap to 1 and letting caller keep inputs bounded.
		return left + " " + right
	}
	return left + strings.Repeat(" ", width-lw-rw) + right
}

func padToWidth(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func truncate(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(r[:maxRunes-1]) + "…"
}

func padRight(s string, width int) string {
	r := []rune(s)
	if len(r) >= width {
		return string(r[:width])
	}
	return s + strings.Repeat(" ", width-len(r))
}
