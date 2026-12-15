package model

import (
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sumit/cliplay/player"
)

func (m *Model) handleEQKey(key string) tea.Cmd {
	enabled, bands := m.player.EQState()
	switch key {
	case "esc", "e", "q":
		m.showEQ = false
	case "left", "h":
		if m.eqCursor > 0 {
			m.eqCursor--
		}
	case "right", "l":
		if m.eqCursor < player.EQBandCount-1 {
			m.eqCursor++
		}
	case "up", "k":
		bands[m.eqCursor] = min(12.0, bands[m.eqCursor]+1.0)
		m.cfg.EQPreset = "Custom"
		m.player.SetEQ(true, bands)
	case "down", "j":
		bands[m.eqCursor] = max(-12.0, bands[m.eqCursor]-1.0)
		m.cfg.EQPreset = "Custom"
		m.player.SetEQ(true, bands)
	case "space":
		m.player.SetEQ(!enabled, bands)
	case "p":
		m.eqPresetIdx = (m.eqPresetIdx + 1) % len(player.EQPresets)
		pr := player.EQPresets[m.eqPresetIdx]
		m.cfg.EQPreset = pr.Name
		m.player.SetEQ(true, pr.Bands)
	case "0":
		m.eqPresetIdx = 0
		m.cfg.EQPreset = "Flat"
		m.player.SetEQ(enabled, player.EQPresets[0].Bands)
	}
	return nil
}

func (m Model) renderEQOverlay(width, height int) string {
	s := m.styles
	enabled, bands := m.player.EQState()

	status := s.Subtle.Render("OFF")
	if enabled {
		status = s.GreenText.Render("ON")
	}
	boxW := min(68, width-4)
	innerW := max(40, boxW-4)

	header := joinSpread(
		s.Title.Render("◆ 10-BAND EQUALIZER")+"  "+status,
		s.Subtle.Render("Preset: ")+s.AccentText.Render(m.cfg.EQPreset),
		innerW,
	)
	rule := s.Divider.Render(strings.Repeat("─", innerW))

	// Draw 11-row vertical sliders (-12 dB to +12 dB) across 10 bands.
	const sliderRows = 9
	var grid []string
	for r := range sliderRows {
		// Row 0 = +12dB, Row 4 = 0dB, Row 8 = -12dB
		rowDB := 12.0 - float64(r)*(24.0/float64(sliderRows-1))
		label := "    "
		switch r {
		case 0:
			label = "+12 "
		case 4:
			label = "  0 "
		case 8:
			label = "-12 "
		}
		var b strings.Builder
		b.WriteString(s.Subtle.Render(label))
		for i := range player.EQBandCount {
			g := bands[i]
			selected := i == m.eqCursor
			cell := "  │  "
			if r == 4 {
				cell = "──┼──"
			}
			// Check if handle sits on this row
			handleRow := int(math.Round((12.0 - g) / 24.0 * float64(sliderRows-1)))
			if r == handleRow {
				if selected {
					cell = s.PeakText.Render(" ━━━ ")
				} else if enabled {
					cell = s.AccentText.Render(" ─── ")
				} else {
					cell = s.Subtle.Render(" ─── ")
				}
			} else if enabled && ((g > 0 && rowDB <= g && rowDB >= 0) || (g < 0 && rowDB >= g && rowDB <= 0)) {
				if selected {
					cell = s.AccentText.Render("  █  ")
				} else {
					cell = s.GreenText.Render("  ┃  ")
				}
			} else {
				cell = s.Divider.Render(cell)
			}
			b.WriteString(cell)
		}
		grid = append(grid, b.String())
	}

	// Frequency labels + dB readouts
	var freqRow, dbRow strings.Builder
	freqRow.WriteString("    ")
	dbRow.WriteString("    ")
	for i := range player.EQBandCount {
		lbl := centerStr(player.EQBandLabels[i], 5)
		val := centerStr(fmt.Sprintf("%+.0f", bands[i]), 5)
		if i == m.eqCursor {
			freqRow.WriteString(s.PeakText.Render(lbl))
			dbRow.WriteString(s.Header.Render(val))
		} else {
			freqRow.WriteString(s.Subtle.Render(lbl))
			dbRow.WriteString(s.Subtle.Render(val))
		}
	}

	hints := s.KeyCap.Render("←/→") + " " + s.Subtle.Render("Band") + "  " +
		s.KeyCap.Render("↑/↓") + " " + s.Subtle.Render("±1dB") + "  " +
		s.KeyCap.Render("p") + " " + s.Subtle.Render("Preset") + "  " +
		s.KeyCap.Render("Space") + " " + s.Subtle.Render("On/Off") + "  " +
		s.KeyCap.Render("0") + " " + s.Subtle.Render("Flat") + "  " +
		s.KeyCap.Render("Esc") + " " + s.Subtle.Render("Close")

	content := lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		rule,
		"",
		strings.Join(grid, "\n"),
		"",
		freqRow.String(),
		dbRow.String(),
		"",
		hints,
	)
	box := s.DeckBox.Width(boxW).Render(content)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func centerStr(s string, w int) string {
	r := []rune(s)
	if len(r) >= w {
		return string(r[:w])
	}
	left := (w - len(r)) / 2
	right := w - len(r) - left
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
}
