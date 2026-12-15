package mediactl

import (
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

const (
	busName    = "org.mpris.MediaPlayer2.cliplay"
	objectPath = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	rootIface  = "org.mpris.MediaPlayer2"
	playIface  = "org.mpris.MediaPlayer2.Player"
)

// Actions are callbacks invoked when MPRIS clients (media keys, playerctl, Omarchy bar) control playback.
type Actions struct {
	Play      func()
	Pause     func()
	PlayPause func()
	Stop      func()
	Next      func()
	Previous  func()
	Seek      func(delta time.Duration)
	Quit      func()
}

// Metadata describes the currently active track for MPRIS.
type Metadata struct {
	Status   string // "Playing", "Paused", "Stopped"
	Title    string
	Artist   string
	Album    string
	Path     string
	Duration time.Duration
	Position time.Duration
	Rate     float64
}

// Service manages the MPRIS D-Bus registration. Safe to call on a nil receiver.
type Service struct {
	mu      sync.Mutex
	conn    *dbus.Conn
	props   *prop.Properties
	actions Actions
	last    Metadata
}

// Start connects a private D-Bus session bus connection and exports the MPRIS interface.
// If D-Bus is unavailable, it returns (nil, nil) so playback continues unaffected.
func Start(actions Actions) (*Service, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, nil
	}

	reply, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		_ = conn.Close()
		return nil, nil
	}

	s := &Service{
		conn:    conn,
		actions: actions,
		last:    Metadata{Status: "Stopped"},
	}

	root := &rootObj{s: s}
	player := &playerObj{s: s}
	_ = conn.Export(root, objectPath, rootIface)
	_ = conn.ExportMethodTable(map[string]any{
		"Next":        player.Next,
		"Previous":    player.Previous,
		"Pause":       player.Pause,
		"PlayPause":   player.PlayPause,
		"Stop":        player.Stop,
		"Play":        player.Play,
		"Seek":        player.seekOffset,
		"SetPosition": player.SetPosition,
		"OpenUri":     player.OpenUri,
	}, objectPath, playIface)

	propsSpec := map[string]map[string]*prop.Prop{
		rootIface: {
			"CanQuit":             {Value: true},
			"CanRaise":            {Value: false},
			"HasTrackList":        {Value: false},
			"Identity":            {Value: "cliplay"},
			"DesktopEntry":        {Value: "cliplay"},
			"SupportedUriSchemes": {Value: []string{"file"}},
			"SupportedMimeTypes":  {Value: []string{"audio/mpeg", "audio/flac", "audio/ogg", "audio/wav", "audio/mp4"}},
		},
		playIface: {
			"PlaybackStatus": {Value: "Stopped", Emit: prop.EmitTrue},
			"Metadata":       {Value: buildMetaMap(Metadata{}), Emit: prop.EmitTrue},
			"Position":       {Value: int64(0), Emit: prop.EmitFalse},
			"Rate":           {Value: 1.0, Emit: prop.EmitTrue},
			"MinimumRate":    {Value: 0.5, Emit: prop.EmitFalse},
			"MaximumRate":    {Value: 2.0, Emit: prop.EmitFalse},
			"CanGoNext":      {Value: true},
			"CanGoPrevious":  {Value: true},
			"CanPlay":        {Value: true},
			"CanPause":       {Value: true},
			"CanSeek":        {Value: true},
			"CanControl":     {Value: true},
		},
	}

	p, err := prop.Export(conn, objectPath, propsSpec)
	if err != nil {
		_ = conn.Close()
		return nil, nil
	}
	s.props = p
	return s, nil
}

// Update publishes updated playback status, track metadata, rate, and position to D-Bus.
func (s *Service) Update(m Metadata) {
	if s == nil {
		return
	}
	if m.Status == "" {
		m.Status = "Stopped"
	}
	if m.Rate <= 0 {
		m.Rate = 1.0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil || s.props == nil {
		return
	}
	changedStatus := m.Status != s.last.Status
	changedMeta := m.Title != s.last.Title || m.Artist != s.last.Artist || m.Album != s.last.Album || m.Path != s.last.Path || m.Duration != s.last.Duration
	changedRate := m.Rate != s.last.Rate
	s.last = m

	s.props.SetMust(playIface, "Position", m.Position.Microseconds())
	if changedRate {
		s.props.SetMust(playIface, "Rate", m.Rate)
	}
	if changedStatus {
		s.props.SetMust(playIface, "PlaybackStatus", m.Status)
	}
	if changedMeta {
		s.props.SetMust(playIface, "Metadata", buildMetaMap(m))
	}
}

// Close releases the private D-Bus connection.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	conn := s.conn
	s.conn = nil
	s.props = nil
	s.mu.Unlock()
	if conn != nil {
		_, _ = conn.ReleaseName(busName)
		_ = conn.Close()
	}
}

func buildMetaMap(m Metadata) map[string]dbus.Variant {
	meta := map[string]dbus.Variant{
		"mpris:trackid": dbus.MakeVariant(dbus.ObjectPath("/org/mpris/MediaPlayer2/cliplay/track/0")),
	}
	if m.Duration > 0 {
		meta["mpris:length"] = dbus.MakeVariant(m.Duration.Microseconds())
	}
	if m.Title != "" {
		meta["xesam:title"] = dbus.MakeVariant(m.Title)
	}
	if m.Artist != "" {
		meta["xesam:artist"] = dbus.MakeVariant([]string{m.Artist})
	}
	if m.Album != "" {
		meta["xesam:album"] = dbus.MakeVariant(m.Album)
	}
	if m.Path != "" {
		meta["xesam:url"] = dbus.MakeVariant("file://" + m.Path)
	}
	return meta
}

type rootObj struct{ s *Service }

func (r *rootObj) Raise() *dbus.Error { return nil }
func (r *rootObj) Quit() *dbus.Error {
	if r.s.actions.Quit != nil {
		r.s.actions.Quit()
	}
	return nil
}

type playerObj struct{ s *Service }

func (p *playerObj) Next() *dbus.Error {
	if p.s.actions.Next != nil {
		p.s.actions.Next()
	}
	return nil
}

func (p *playerObj) Previous() *dbus.Error {
	if p.s.actions.Previous != nil {
		p.s.actions.Previous()
	}
	return nil
}

func (p *playerObj) Pause() *dbus.Error {
	if p.s.actions.Pause != nil {
		p.s.actions.Pause()
	}
	return nil
}

func (p *playerObj) PlayPause() *dbus.Error {
	if p.s.actions.PlayPause != nil {
		p.s.actions.PlayPause()
	}
	return nil
}

func (p *playerObj) Stop() *dbus.Error {
	if p.s.actions.Stop != nil {
		p.s.actions.Stop()
	}
	return nil
}

func (p *playerObj) Play() *dbus.Error {
	if p.s.actions.Play != nil {
		p.s.actions.Play()
	}
	return nil
}

func (p *playerObj) seekOffset(offsetMicros int64) *dbus.Error {
	if p.s.actions.Seek != nil {
		p.s.actions.Seek(time.Duration(offsetMicros) * time.Microsecond)
	}
	return nil
}

func (p *playerObj) SetPosition(_ dbus.ObjectPath, _ int64) *dbus.Error { return nil }
func (p *playerObj) OpenUri(_ string) *dbus.Error                      { return nil }
