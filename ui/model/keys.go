package model

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sumit/cliplay/player"
	"github.com/sumit/cliplay/theme"
	"github.com/sumit/cliplay/ui"
)

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()

	if key == "ctrl+c" {
		m.quit()
		return tea.Quit
	}

	// Help overlay intercepts keys.
	if m.showHelp {
		if key == "esc" || key == "?" || key == "ctrl+k" || key == "q" || key == "enter" {
			m.showHelp = false
		}
		return nil
	}

	// EQ overlay intercepts keys.
	if m.showEQ {
		return m.handleEQKey(key)
	}

	// Search input mode.
	if m.searching {
		switch key {
		case "esc":
			m.searching = false
			m.searchQuery = ""
			m.rebuildFilter()
		case "enter":
			m.searching = false
			if len(m.filteredIdx) > 0 && m.trackCursor < len(m.filteredIdx) {
				if tr, ok := m.queue.Select(m.filteredIdx[m.trackCursor]); ok {
					m.playTrack(tr)
				}
			}
		case "backspace":
			if len(m.searchQuery) > 0 {
				r := []rune(m.searchQuery)
				m.searchQuery = string(r[:len(r)-1])
				m.rebuildFilter()
			}
		case "up", "ctrl+p":
			if m.trackCursor > 0 {
				m.trackCursor--
			}
		case "down", "ctrl+n":
			if m.trackCursor+1 < len(m.filteredIdx) {
				m.trackCursor++
			}
		default:
			if msg.Text != "" {
				m.searchQuery += msg.Text
				m.rebuildFilter()
			}
		}
		return nil
	}

	switch key {
	case "q":
		m.quit()
		return tea.Quit

	case "?", "ctrl+k":
		m.showHelp = true

	case "/":
		m.searching = true
		m.focus = focusTracks

	case "esc":
		if m.showLyrics {
			m.showLyrics = false
		} else if m.searchQuery != "" {
			m.searchQuery = ""
			m.rebuildFilter()
		}

	case "tab":
		if !m.showStations {
			m.showStations = true
			m.focus = focusStations
		} else if m.focus == focusTracks {
			m.focus = focusStations
		} else {
			m.focus = focusTracks
		}

	case "s":
		m.showStations = !m.showStations
		if !m.showStations {
			m.focus = focusTracks
		}

	case "up", "k":
		if m.focus == focusStations {
			if m.stationCursor > 0 {
				m.stationCursor--
			}
		} else if m.showLyricsPane() {
			layout := buildLyricsLayout(m.lyricsSheet, m.lyricsPaneInnerWidth())
			minScroll, _ := layout.scrollBounds(m.lyricsSheet.Synced, m.listHeight())
			if m.lyricsScroll > minScroll {
				m.lyricsScroll--
				m.lyricsScrollPos = float64(m.lyricsScroll)
				m.lyricsScrollTarget = m.lyricsScrollPos
				m.lyricsManual = true
			}
		} else {
			if m.trackCursor > 0 {
				m.trackCursor--
			}
		}

	case "down", "j":
		if m.focus == focusStations {
			if m.stationCursor+1 < len(m.stations) {
				m.stationCursor++
			}
		} else if m.showLyricsPane() {
			layout := buildLyricsLayout(m.lyricsSheet, m.lyricsPaneInnerWidth())
			_, maxScroll := layout.scrollBounds(m.lyricsSheet.Synced, m.listHeight())
			if m.lyricsScroll < maxScroll {
				m.lyricsScroll++
				m.lyricsScrollPos = float64(m.lyricsScroll)
				m.lyricsScrollTarget = m.lyricsScrollPos
				m.lyricsManual = true
			}
		} else {
			if m.trackCursor+1 < len(m.filteredIdx) {
				m.trackCursor++
			}
		}

	case "g", "home":
		if m.focus == focusStations {
			m.stationCursor = 0
		} else if m.showLyricsPane() {
			m.recenterLyrics()
		} else {
			m.trackCursor = 0
		}

	case "G", "end":
		if m.focus == focusStations {
			m.stationCursor = max(0, len(m.stations)-1)
		} else if m.showLyricsPane() {
			layout := buildLyricsLayout(m.lyricsSheet, m.lyricsPaneInnerWidth())
			_, maxScroll := layout.scrollBounds(m.lyricsSheet.Synced, m.listHeight())
			m.lyricsScroll = maxScroll
			m.lyricsScrollPos = float64(maxScroll)
			m.lyricsScrollTarget = m.lyricsScrollPos
			m.lyricsManual = true
		} else {
			m.trackCursor = max(0, len(m.filteredIdx)-1)
		}

	case "enter":
		if m.focus == focusStations {
			m.selectStation(m.stationCursor)
			m.focus = focusTracks
			if tr, ok := m.queue.Current(); ok {
				m.playTrack(tr)
			}
		} else if len(m.filteredIdx) > 0 && m.trackCursor < len(m.filteredIdx) {
			if tr, ok := m.queue.Select(m.filteredIdx[m.trackCursor]); ok {
				m.playTrack(tr)
			}
		}

	case "space", "p":
		if m.player.State() == player.StateStopped {
			if len(m.filteredIdx) > 0 && m.trackCursor < len(m.filteredIdx) {
				if tr, ok := m.queue.Select(m.filteredIdx[m.trackCursor]); ok {
					m.playTrack(tr)
				}
			}
		} else {
			st := m.player.TogglePause()
			if st == player.StatePaused {
				m.setStatus("Paused")
			} else {
				m.setStatus("Playing")
			}
		}

	case "x":
		m.player.Stop()
		m.setStatus("Stopped")

	case "n", ">":
		if tr, ok := m.queue.Next(false); ok {
			m.playTrack(tr)
		}

	case "b", "<":
		if tr, ok := m.queue.Prev(); ok {
			m.playTrack(tr)
		}

	case "right", "l":
		_ = m.player.Seek(5 * time.Second)
		m.triggerSeekFlash()
		m.stepLyricsScroll()

	case "left", "h":
		_ = m.player.Seek(-5 * time.Second)
		m.triggerSeekFlash()
		m.stepLyricsScroll()

	case "+", "=":
		db := m.player.AdjustVolumeDB(1.5)
		m.setStatus(fmt.Sprintf("Volume: %d%%", volumePercent(db, m.player.Muted())))

	case "-", "_":
		db := m.player.AdjustVolumeDB(-1.5)
		m.setStatus(fmt.Sprintf("Volume: %d%%", volumePercent(db, m.player.Muted())))

	case "m":
		muted := m.player.ToggleMute()
		if muted {
			m.setStatus("Muted")
		} else {
			m.setStatus("Unmuted")
		}

	case "v":
		name := m.vis.Next()
		m.setStatus("Visualizer: " + name)

	case "V":
		name := m.vis.Prev()
		m.setStatus("Visualizer: " + name)

	case "t":
		m.cfg.Theme = theme.NextName(m.cfg.Theme)
		loaded := theme.Load(m.cfg.Theme)
		m.styles = ui.NewStyles(loaded)
		m.setStatus("Theme: " + loaded.Name)

	case "z":
		on := m.queue.ToggleShuffle()
		m.preloadNextTrack()
		if on {
			m.setStatus("Shuffle: ON")
		} else {
			m.setStatus("Shuffle: OFF")
		}

	case "r":
		mode := m.queue.CycleRepeat()
		m.preloadNextTrack()
		m.setStatus("Repeat: " + mode.String())

	case "e":
		m.showEQ = true

	case "L":
		if m.showLyrics {
			m.showLyrics = false
		} else {
			if !m.hasLyrics && !m.lyricsFetching {
				if tr, ok := m.currentTrackOrSelected(); ok {
					m.loadLyricsForTrack(tr)
				}
			}
			m.showLyrics = true
			m.focus = focusTracks
			if !m.showLyricsPane() {
				m.setStatus("Terminal narrow — showing lyrics in strip")
			} else {
				m.recenterLyrics()
			}
		}

	case "[":
		sp := m.player.AdjustSpeed(-0.05)
		m.setStatus(fmt.Sprintf("Speed: %.2fx", sp))

	case "]":
		sp := m.player.AdjustSpeed(0.05)
		m.setStatus(fmt.Sprintf("Speed: %.2fx", sp))

	case "\\":
		m.player.SetSpeed(1.0)
		m.setStatus("Speed: 1.00x (reset)")

	case "E":
		nextMode := player.NextReplayGain(m.player.ReplayGainMode())
		m.player.SetReplayGainMode(nextMode)
		m.setStatus("ReplayGain: " + string(nextMode))

	case "f":
		if tr, ok := m.currentTrackOrSelected(); ok {
			added := m.lib.Favorites.Toggle(tr.Path)
			m.refreshVirtualStations()
			if added {
				m.setStatus("♥ Added to Favorites: " + tr.DisplayTitle())
			} else {
				m.setStatus("Removed from Favorites: " + tr.DisplayTitle())
			}
		}

	case "a":
		if m.focus == focusTracks && m.trackCursor < len(m.filteredIdx) {
			idx := m.filteredIdx[m.trackCursor]
			m.queue.EnqueueNext(idx)
			m.preloadNextTrack()
			m.setStatus("Queued next: " + m.queue.Tracks()[idx].DisplayTitle())
		}

	case "R":
		m.lib.Rescan()
		m.refreshVirtualStations()
		m.selectStation(m.activeStation)
		m.setStatus(fmt.Sprintf("Rescanned %s (%d tracks)", m.lib.RootDir, len(m.lib.AllTracks)))
	}

	return nil
}

func (m *Model) quit() {
	m.quitting = true
	m.saveConfig()
	m.player.Close()
}
