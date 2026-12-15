package model

import (
	"image/color"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/sumit/cliplay/lyrics"
	"github.com/sumit/cliplay/ui"
)

const (
	lyricsGapThreshold   = 4 * time.Second
	lyricsScrollEaseDur  = 220 * time.Millisecond
	lyricsActiveMarker   = "› "
	lyricsActiveMarkerW  = 2
	lyricsNarrowMinWidth = 56
	lyricsNarrowMinH     = 18
)

type lyricsRowKind int

const (
	rowText lyricsRowKind = iota
	rowBlank
	rowInstrumental
)

type lyricsRow struct {
	kind       lyricsRowKind
	lineIdx    int
	text       string
	words      []lyrics.Word
	isFirstRow bool
	gapStart   time.Duration
	gapEnd     time.Duration
}

type lyricsLayout struct {
	rows         []lyricsRow
	lineStartRow []int
	contentW     int
	textW        int
	wrapW        int
	hasEdgeCol   bool
}

// showLyricsPane reports whether the full lyrics pane should be displayed.
// On narrow/short terminals it gracefully collapses back to the deck lyric strip.
func (m Model) showLyricsPane() bool {
	if !m.showLyrics {
		return false
	}
	w := m.width
	if w == 0 {
		w = 96
	}
	h := m.height
	if h == 0 {
		h = 30
	}
	return w >= lyricsNarrowMinWidth && h >= lyricsNarrowMinH
}

func (m Model) lyricsPaneInnerWidth() int {
	w := m.width
	if w == 0 {
		w = 96
	}
	if !m.showStations || w < 66 {
		return max(20, w-4)
	}
	leftBoxW := min(28, max(20, w/4))
	rightBoxW := max(24, w-leftBoxW-1)
	return max(20, rightBoxW-4)
}

func lyricsFocusRow(listRows int) int {
	if listRows <= 2 {
		return 0
	}
	// ~40% from the top of the pane.
	return (listRows * 2) / 5
}

func buildLyricsLayout(sheet lyrics.Sheet, paneW int) lyricsLayout {
	hasEdgeCol := paneW >= 24
	contentW := paneW
	if hasEdgeCol {
		contentW = max(16, paneW-1)
	}

	// Keep at least a 2-cell margin on each side, and cap text block to ~65% of pane width.
	maxAllowed := max(12, contentW-4)
	targetW := int(math.Round(float64(contentW) * 0.65))
	minReadable := min(maxAllowed, 28)
	textW := max(minReadable, min(maxAllowed, targetW))
	wrapW := max(10, textW-lyricsActiveMarkerW)

	lines := sheet.Lines
	lineStart := make([]int, len(lines))
	rows := make([]lyricsRow, 0, len(lines)*2)

	// Intro instrumental gap before the first synced line.
	if sheet.Synced && len(lines) > 0 && lines[0].Time >= lyricsGapThreshold {
		rows = append(rows, lyricsRow{
			kind:     rowInstrumental,
			lineIdx:  -1,
			gapStart: 0,
			gapEnd:   lines[0].Time,
		})
	}

	for i, ln := range lines {
		if i > 0 {
			prev := lines[i-1]
			prevEmpty := strings.TrimSpace(prev.Text) == ""
			if sheet.Synced && !prevEmpty && ln.Time-prev.Time > lyricsGapThreshold {
				rows = append(rows, lyricsRow{
					kind:     rowInstrumental,
					lineIdx:  i - 1,
					gapStart: prev.Time + lyricsGapThreshold,
					gapEnd:   ln.Time,
				})
			} else if ln.GapBefore && !prevEmpty {
				rows = append(rows, lyricsRow{
					kind:    rowBlank,
					lineIdx: i,
				})
			}
		}

		lineStart[i] = len(rows)
		trimmed := strings.TrimSpace(ln.Text)
		if trimmed == "" {
			if sheet.Synced {
				gapEnd := ln.Time + time.Hour
				if i+1 < len(lines) {
					gapEnd = lines[i+1].Time
				}
				rows = append(rows, lyricsRow{
					kind:     rowInstrumental,
					lineIdx:  i,
					gapStart: ln.Time,
					gapEnd:   gapEnd,
				})
			} else {
				rows = append(rows, lyricsRow{
					kind:    rowBlank,
					lineIdx: i,
				})
			}
			continue
		}

		if len(ln.Words) > 0 {
			wrappedWords := wrapLyricWords(ln.Words, wrapW, 2)
			for rIdx, wRow := range wrappedWords {
				rows = append(rows, lyricsRow{
					kind:       rowText,
					lineIdx:    i,
					text:       joinWordsText(wRow),
					words:      wRow,
					isFirstRow: rIdx == 0,
				})
			}
		} else {
			wrapped := wrapLyricText(trimmed, wrapW, 2)
			for rIdx, seg := range wrapped {
				rows = append(rows, lyricsRow{
					kind:       rowText,
					lineIdx:    i,
					text:       seg,
					isFirstRow: rIdx == 0,
				})
			}
		}
	}

	return lyricsLayout{
		rows:         rows,
		lineStartRow: lineStart,
		contentW:     contentW,
		textW:        textW,
		wrapW:        wrapW,
		hasEdgeCol:   hasEdgeCol,
	}
}

// activeVisualRow returns the visual row to center on, the active lyric line index,
// and whether playback is currently inside an instrumental gap.
func (l lyricsLayout) activeState(sheet lyrics.Sheet, elapsed time.Duration) (visRow int, activeLine int, inInstrumental bool) {
	if !sheet.Synced || len(sheet.Lines) == 0 {
		return 0, -1, false
	}
	activeLine = sheet.ActiveIndex(elapsed)
	for i, r := range l.rows {
		if r.kind == rowInstrumental && elapsed >= r.gapStart && elapsed < r.gapEnd {
			return i, activeLine, true
		}
	}
	if activeLine >= 0 && activeLine < len(l.lineStartRow) {
		return l.lineStartRow[activeLine], activeLine, false
	}
	return 0, activeLine, false
}

func (l lyricsLayout) scrollBounds(synced bool, listRows int) (minScroll, maxScroll int) {
	if synced {
		focus := lyricsFocusRow(listRows)
		minScroll = -focus
		maxScroll = max(minScroll, len(l.rows)-1-focus)
		return minScroll, maxScroll
	}
	return 0, max(0, len(l.rows)-listRows)
}

// wrapLyricText wraps s onto at most maxRows lines of width <= maxW at word boundaries,
// truncating the final row with "…" if the text still exceeds capacity.
func wrapLyricText(s string, maxW, maxRows int) []string {
	if maxW <= 0 {
		return []string{""}
	}
	if maxRows <= 1 || lipgloss.Width(s) <= maxW {
		return []string{truncate(s, maxW)}
	}

	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}

	var rows []string
	var cur strings.Builder
	curW := 0

	for i, w := range words {
		ww := lipgloss.Width(w)
		if curW == 0 {
			if ww > maxW && len(rows)+1 < maxRows {
				// Hard-split an overly long single word across rows.
				runes := []rune(w)
				cut := min(len(runes), maxW)
				rows = append(rows, string(runes[:cut]))
				rest := string(runes[cut:])
				if rest != "" {
					rem := rest
					if i+1 < len(words) {
						rem += " " + strings.Join(words[i+1:], " ")
					}
					rows = append(rows, truncate(rem, maxW))
				}
				return rows
			}
			cur.WriteString(w)
			curW = ww
			continue
		}

		if curW+1+ww <= maxW {
			cur.WriteByte(' ')
			cur.WriteString(w)
			curW += 1 + ww
			continue
		}

		// Current row is full.
		rows = append(rows, cur.String())
		cur.Reset()
		curW = 0

		if len(rows) == maxRows-1 {
			rem := strings.Join(words[i:], " ")
			rows = append(rows, truncate(rem, maxW))
			return rows
		}
		cur.WriteString(w)
		curW = ww
	}

	if cur.Len() > 0 {
		rows = append(rows, truncate(cur.String(), maxW))
	}
	if len(rows) == 0 {
		return []string{""}
	}
	return rows
}

// wrapLyricWords wraps enhanced LRC word slices onto at most maxRows lines of width <= maxW.
func wrapLyricWords(words []lyrics.Word, maxW, maxRows int) [][]lyrics.Word {
	if len(words) == 0 {
		return nil
	}
	if maxRows <= 1 || lipgloss.Width(joinWordsText(words)) <= maxW {
		return [][]lyrics.Word{truncateWordRow(words, maxW)}
	}

	var rows [][]lyrics.Word
	var cur []lyrics.Word
	curW := 0

	for i, w := range words {
		ww := lipgloss.Width(w.Text)
		if len(cur) > 0 && curW+ww > maxW {
			trimTrailingSpaceWord(cur)
			rows = append(rows, cur)
			cur = nil
			curW = 0
			if len(rows) == maxRows-1 {
				rem := make([]lyrics.Word, len(words[i:]))
				copy(rem, words[i:])
				if len(rem) > 0 {
					rem[0].Text = strings.TrimLeft(rem[0].Text, " \t")
				}
				rows = append(rows, truncateWordRow(rem, maxW))
				return rows
			}
			w.Text = strings.TrimLeft(w.Text, " \t")
			ww = lipgloss.Width(w.Text)
		}
		cur = append(cur, w)
		curW += ww
	}
	if len(cur) > 0 {
		trimTrailingSpaceWord(cur)
		rows = append(rows, truncateWordRow(cur, maxW))
	}
	return rows
}

func trimTrailingSpaceWord(words []lyrics.Word) {
	if len(words) == 0 {
		return
	}
	words[len(words)-1].Text = strings.TrimRight(words[len(words)-1].Text, " \t")
}

func joinWordsText(words []lyrics.Word) string {
	var b strings.Builder
	for _, w := range words {
		b.WriteString(w.Text)
	}
	return b.String()
}

func truncateWordRow(words []lyrics.Word, maxW int) []lyrics.Word {
	if maxW <= 0 || len(words) == 0 {
		return nil
	}
	if lipgloss.Width(joinWordsText(words)) <= maxW {
		return words
	}
	var out []lyrics.Word
	used := 0
	for _, w := range words {
		ww := lipgloss.Width(w.Text)
		if used+ww <= maxW-1 {
			out = append(out, w)
			used += ww
			continue
		}
		avail := max(0, maxW-1-used)
		r := []rune(w.Text)
		if avail > 0 && len(r) > 0 {
			out = append(out, lyrics.Word{Time: w.Time, Text: string(r[:min(avail, len(r))]) + "…"})
		} else if len(out) > 0 {
			out[len(out)-1].Text = strings.TrimRight(out[len(out)-1].Text, " ") + "…"
		} else {
			out = append(out, lyrics.Word{Time: w.Time, Text: "…"})
		}
		break
	}
	return out
}

func (m Model) renderInstrumentalRow(contentW int, s ui.Styles) string {
	if !m.cfg.Animations {
		txt := s.LyricInstrDim.Render("♪  ♪  ♪")
		return lipgloss.PlaceHorizontal(contentW, lipgloss.Center, txt)
	}
	// Gentle wave pulse across the three notes (~360ms per step at 30fps).
	step := (m.tickCount / 11) % 4
	notes := [3]string{"♪", "♪", "♪"}
	var b strings.Builder
	for i := range 3 {
		if i > 0 {
			b.WriteString("  ")
		}
		if step == i {
			b.WriteString(s.LyricInstrPulse.Render(notes[i]))
		} else {
			b.WriteString(s.LyricInstrDim.Render(notes[i]))
		}
	}
	return lipgloss.PlaceHorizontal(contentW, lipgloss.Center, b.String())
}

func renderActiveWordRow(words []lyrics.Word, elapsed time.Duration, isFirstRow bool, accent color.Color, s ui.Styles) string {
	sungSt := lipgloss.NewStyle().Foreground(accent).Bold(true)
	unsungSt := s.LyricWordDim

	var b strings.Builder
	if isFirstRow {
		b.WriteString(sungSt.Render(lyricsActiveMarker))
	}
	for _, w := range words {
		if w.Time <= elapsed {
			b.WriteString(sungSt.Render(w.Text))
		} else {
			b.WriteString(unsungSt.Render(w.Text))
		}
	}
	return b.String()
}

func lyricDistanceStyle(dist int, s ui.Styles) lipgloss.Style {
	switch dist {
	case 1:
		return s.LyricDist1
	case 2:
		return s.LyricDist2
	case 3:
		return s.LyricDist3
	default:
		return s.LyricDistFar
	}
}

// renderLyricsColumn renders the refined full lyrics pane in place of the Tracks pane.
func (m Model) renderLyricsColumn(w, listRows int, focused bool) string {
	s := m.styles
	titleStyle := s.Subtle
	if focused {
		titleStyle = s.Title
	}

	// Header: "LYRICS <title>" on left, source & sync status on right (e.g. "synced · embedded").
	var statusRight string
	switch {
	case m.hasLyrics && len(m.lyricsSheet.Lines) > 0:
		syncTag := "unsynced"
		if m.lyricsSheet.Synced {
			syncTag = "synced"
		}
		src := m.lyricsSheet.Source
		if src == "" {
			src = "local"
		}
		statusRight = syncTag + " · " + src
		if m.lyricsManual && m.lyricsSheet.Synced {
			statusRight += " · manual"
		}
	case m.lyricsFetching:
		statusRight = "searching LRCLIB…"
	default:
		statusRight = "not found"
	}

	headerLeft := titleStyle.Render("LYRICS")
	if tr, ok := m.currentTrackOrSelected(); ok {
		maxMeta := max(0, w-lipgloss.Width(headerLeft)-len([]rune(statusRight))-4)
		if maxMeta >= 10 {
			headerLeft += "  " + s.Subtle.Render(truncate(tr.DisplayTitle(), maxMeta))
		}
	}
	header := joinSpread(headerLeft, s.Subtle.Render(statusRight), w)
	rule := s.Divider.Render(strings.Repeat("─", w))

	rows := make([]string, 0, listRows+2)
	rows = append(rows, header, rule)

	if !m.hasLyrics || len(m.lyricsSheet.Lines) == 0 {
		msg1 := "No lyrics found for this track"
		msg2 := "Add a .lrc file, embed lyrics tags, or enable LRCLIB lookup"
		if m.lyricsFetching {
			msg1 = "Looking up lyrics on LRCLIB…"
			msg2 = ""
		}
		topBlank := max(0, (listRows-2)/2)
		for range topBlank {
			rows = append(rows, strings.Repeat(" ", w))
		}
		rows = append(rows, lipgloss.PlaceHorizontal(w, lipgloss.Center, s.Subtle.Render(truncate(msg1, w-2))))
		if msg2 != "" && len(rows) < listRows+2 {
			rows = append(rows, lipgloss.PlaceHorizontal(w, lipgloss.Center, s.VeryDim.Render(truncate(msg2, w-2))))
		}
		for len(rows) < listRows+2 {
			rows = append(rows, strings.Repeat(" ", w))
		}
		return strings.Join(rows, "\n")
	}

	layout := buildLyricsLayout(m.lyricsSheet, w)
	elapsed, total := m.player.Progress()
	activeVisRow, activeLine, inInstrumental := layout.activeState(m.lyricsSheet, elapsed)
	autoFollow := m.lyricsSheet.Synced && !m.lyricsManual

	minScroll, maxScroll := layout.scrollBounds(m.lyricsSheet.Synced, listRows)
	start := m.lyricsScroll
	if autoFollow && !m.cfg.Animations {
		start = activeVisRow - lyricsFocusRow(listRows)
	}
	start = max(minScroll, min(maxScroll, start))

	// Scrollbar geometry (only when auto-follow is off and content overflows).
	showScrollbar := layout.hasEdgeCol && !autoFollow && len(layout.rows) > listRows
	thumbH := 1
	thumbTop := 0
	if showScrollbar {
		scrollSpan := max(1, maxScroll-minScroll)
		thumbH = max(1, (listRows*listRows)/max(1, len(layout.rows)))
		thumbTop = ((start - minScroll) * (listRows - thumbH)) / scrollSpan
	}

	// Thin vertical song-progress indicator when auto-follow is on.
	showProgress := layout.hasEdgeCol && autoFollow
	progressRows := 0
	if showProgress {
		frac := 0.0
		if total > 0 {
			frac = max(0.0, min(1.0, elapsed.Seconds()/total.Seconds()))
		} else if len(m.lyricsSheet.Lines) > 1 && activeLine >= 0 {
			frac = max(0.0, min(1.0, float64(activeLine)/float64(len(m.lyricsSheet.Lines)-1)))
		}
		progressRows = int(math.Round(frac * float64(listRows)))
	}

	accent := m.activeAccent()
	accentBoldSt := lipgloss.NewStyle().Foreground(accent).Bold(true)
	accentEdgeSt := lipgloss.NewStyle().Foreground(accent)
	blankContent := strings.Repeat(" ", layout.contentW)

	for r := range listRows {
		idx := start + r
		var styled string
		if idx < 0 || idx >= len(layout.rows) {
			styled = blankContent
		} else {
			lr := layout.rows[idx]
			switch lr.kind {
			case rowBlank:
				styled = blankContent
			case rowInstrumental:
				if m.lyricsSheet.Synced && elapsed >= lr.gapStart && elapsed < lr.gapEnd {
					styled = m.renderInstrumentalRow(layout.contentW, s)
				} else {
					styled = blankContent
				}
			default: // rowText
				if m.lyricsSheet.Synced {
					isCurrent := !inInstrumental && lr.lineIdx == activeLine
					if isCurrent {
						var lineStr string
						if len(lr.words) > 0 {
							lineStr = renderActiveWordRow(lr.words, elapsed, lr.isFirstRow, accent, s)
						} else if lr.isFirstRow {
							lineStr = accentBoldSt.Render(lyricsActiveMarker + lr.text)
						} else {
							lineStr = accentBoldSt.Render(lr.text)
						}
						styled = lipgloss.PlaceHorizontal(layout.contentW, lipgloss.Center, lineStr)
					} else {
						var dist int
						switch {
						case inInstrumental:
							// Fade away from the gap boundary: lines immediately before/after are distance 1.
							if lr.lineIdx <= activeLine {
								dist = (activeLine - lr.lineIdx) + 1
							} else {
								dist = lr.lineIdx - activeLine
							}
						case activeLine < 0:
							// Before the first synced line: upcoming lines fade gently from distance 1.
							dist = lr.lineIdx + 1
						default:
							dist = lr.lineIdx - activeLine
							if dist < 0 {
								dist = -dist
							}
						}
						st := lyricDistanceStyle(dist, s)
						styled = lipgloss.PlaceHorizontal(layout.contentW, lipgloss.Center, st.Render(lr.text))
					}
				} else {
					styled = lipgloss.PlaceHorizontal(layout.contentW, lipgloss.Center, s.Row.Render(lr.text))
				}
			}
		}

		if layout.hasEdgeCol {
			switch {
			case showProgress:
				if r < progressRows {
					styled += accentEdgeSt.Render("│")
				} else {
					styled += s.Divider.Render("│")
				}
			case showScrollbar:
				if r >= thumbTop && r < thumbTop+thumbH {
					if focused {
						styled += accentEdgeSt.Render("┃")
					} else {
						styled += s.Subtle.Render("┃")
					}
				} else {
					styled += s.Divider.Render("│")
				}
			default:
				styled += " "
			}
		}
		rows = append(rows, styled)
	}

	return strings.Join(rows, "\n")
}
