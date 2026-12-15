package model

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sumit/cliplay/ipc"
	"github.com/sumit/cliplay/mediactl"
	"github.com/sumit/cliplay/player"
)

// IPCCallMsg carries a remote IPC or MPRIS request onto the Bubbletea event loop.
type IPCCallMsg struct {
	Req   ipc.Request
	Reply chan ipc.Response
}

func (m *Model) handleIPC(msg IPCCallMsg) tea.Cmd {
	req := msg.Req
	var resp ipc.Response
	var cmd tea.Cmd

	switch strings.ToLower(req.Method) {
	case "status":
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "toggle":
		if m.player.State() == player.StateStopped {
			if tr, ok := m.queue.Current(); ok {
				m.playTrack(tr)
			}
		} else {
			m.player.TogglePause()
		}
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "play":
		switch m.player.State() {
		case player.StateStopped:
			if tr, ok := m.queue.Current(); ok {
				m.playTrack(tr)
			}
		case player.StatePaused:
			m.player.TogglePause()
		}
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "pause":
		if m.player.State() == player.StatePlaying {
			m.player.TogglePause()
		}
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "stop":
		m.player.Stop()
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "next":
		if tr, ok := m.queue.Next(false); ok {
			m.playTrack(tr)
		}
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "prev":
		if tr, ok := m.queue.Prev(); ok {
			m.playTrack(tr)
		}
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "seek":
		_ = m.player.Seek(time.Duration(req.Delta * float64(time.Second)))
		m.triggerSeekFlash()
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "volume":
		db := m.player.AdjustVolumeDB(req.Delta)
		m.setStatus(fmt.Sprintf("Volume: %d%%", volumePercent(db, m.player.Muted())))
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "mute":
		m.player.ToggleMute()
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "shuffle":
		m.queue.ToggleShuffle()
		m.preloadNextTrack()
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "repeat":
		m.queue.CycleRepeat()
		m.preloadNextTrack()
		st := m.snapshotStatus()
		resp = ipc.Response{OK: true, Status: &st}

	case "station":
		found := -1
		for i, st := range m.stations {
			if strings.EqualFold(st.Name, req.Arg) {
				found = i
				break
			}
		}
		if found < 0 {
			resp = ipc.Response{OK: false, Error: fmt.Sprintf("station %q not found", req.Arg)}
		} else {
			m.selectStation(found)
			if tr, ok := m.queue.Current(); ok {
				m.playTrack(tr)
			}
			st := m.snapshotStatus()
			resp = ipc.Response{OK: true, Status: &st}
		}

	case "quit":
		m.quit()
		resp = ipc.Response{OK: true, Message: "quitting"}
		cmd = tea.Quit

	default:
		resp = ipc.Response{OK: false, Error: fmt.Sprintf("unknown method %q", req.Method)}
	}

	m.syncMediaCtl()
	if msg.Reply != nil {
		msg.Reply <- resp
	}
	return cmd
}

func (m *Model) snapshotStatus() ipc.Status {
	elapsed, total := m.player.Progress()
	eqOn, _ := m.player.EQState()

	out := ipc.Status{
		State:      m.player.State().String(),
		ElapsedSec: int(elapsed.Seconds()),
		TotalSec:   int(total.Seconds()),
		VolumeDB:   m.player.VolumeDB(),
		Muted:      m.player.Muted(),
		Shuffle:    m.queue.Shuffle(),
		Repeat:     m.queue.Repeat().String(),
		Speed:      m.player.Speed(),
		EQEnabled:  eqOn,
		Visualizer: m.vis.Name(),
	}
	if m.activeStation >= 0 && m.activeStation < len(m.stations) {
		out.Station = m.stations[m.activeStation].Name
	}
	if tr, ok := m.queue.Current(); ok {
		out.Title = tr.DisplayTitle()
		out.Artist = tr.Artist
		out.Album = tr.Album
		out.Format = tr.Format
		out.Path = tr.Path
	}
	return out
}

func (m *Model) syncMediaCtl() {
	if m.media == nil {
		return
	}
	status := "Stopped"
	switch m.player.State() {
	case player.StatePlaying:
		status = "Playing"
	case player.StatePaused:
		status = "Paused"
	}
	elapsed, total := m.player.Progress()
	meta := mediactl.Metadata{
		Status:   status,
		Duration: total,
		Position: elapsed,
		Rate:     m.player.Speed(),
	}
	if tr, ok := m.queue.Current(); ok {
		meta.Title = tr.DisplayTitle()
		meta.Artist = tr.Artist
		meta.Album = tr.Album
		meta.Path = tr.Path
	}
	m.media.Update(meta)
}
