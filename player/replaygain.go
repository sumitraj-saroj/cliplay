package player

import (
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/dhowden/tag"
	"github.com/gopxl/beep/v2"
)

// ReplayGainMode controls which ReplayGain tag is applied.
type ReplayGainMode string

const (
	ReplayGainOff   ReplayGainMode = "off"
	ReplayGainTrack ReplayGainMode = "track"
	ReplayGainAlbum ReplayGainMode = "album"
)

// ParseReplayGain parses "off", "track", or "album".
func ParseReplayGain(s string) ReplayGainMode {
	switch strings.ToLower(s) {
	case "track":
		return ReplayGainTrack
	case "album":
		return ReplayGainAlbum
	default:
		return ReplayGainOff
	}
}

// NextReplayGain cycles off -> track -> album -> off.
func NextReplayGain(m ReplayGainMode) ReplayGainMode {
	switch m {
	case ReplayGainOff:
		return ReplayGainTrack
	case ReplayGainTrack:
		return ReplayGainAlbum
	default:
		return ReplayGainOff
	}
}

// ReadReplayGainDB inspects audio metadata tags for ReplayGain track/album gain in dB.
// Returns (gainDB, ok).
func ReadReplayGainDB(path string, mode ReplayGainMode) (float64, bool) {
	if mode == ReplayGainOff || path == "" {
		return 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()

	m, err := tag.ReadFrom(f)
	if err != nil {
		return 0, false
	}
	raw := m.Raw()
	if len(raw) == 0 {
		return 0, false
	}

	var keys []string
	if mode == ReplayGainAlbum {
		keys = []string{"replaygain_album_gain", "replaygain_track_gain"}
	} else {
		keys = []string{"replaygain_track_gain", "replaygain_album_gain"}
	}

	for _, want := range keys {
		for k, v := range raw {
			if strings.EqualFold(strings.TrimSpace(k), want) {
				if db, ok := parseDBString(v); ok {
					return db, true
				}
			}
		}
	}
	return 0, false
}

func parseDBString(v any) (float64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimSuffix(s, "db")
	s = strings.TrimSpace(s)
	db, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(db) || math.IsInf(db, 0) {
		return 0, false
	}
	// Safety clamp to [-18, +12] dB.
	if db < -18 {
		db = -18
	} else if db > 12 {
		db = 12
	}
	return db, true
}

// GainStreamer applies a linear amplitude multiplier derived from ReplayGain dB.
type GainStreamer struct {
	s    beep.Streamer
	mu   sync.Mutex
	mult float64
}

// NewGainStreamer creates a GainStreamer applying gainDB (0 dB = unity gain).
func NewGainStreamer(s beep.Streamer, gainDB float64) *GainStreamer {
	return &GainStreamer{
		s:    s,
		mult: dbToLinear(gainDB),
	}
}

// SetGainDB updates the ReplayGain offset in dB.
func (g *GainStreamer) SetGainDB(gainDB float64) {
	g.mu.Lock()
	g.mult = dbToLinear(gainDB)
	g.mu.Unlock()
}

// Stream scales samples in place.
func (g *GainStreamer) Stream(samples [][2]float64) (int, bool) {
	n, ok := g.s.Stream(samples)
	if n == 0 {
		return n, ok
	}
	g.mu.Lock()
	mult := g.mult
	g.mu.Unlock()
	if math.Abs(mult-1.0) < 1e-4 {
		return n, ok
	}
	for i := range n {
		samples[i][0] = softClip(samples[i][0] * mult)
		samples[i][1] = softClip(samples[i][1] * mult)
	}
	return n, ok
}

// Err forwards the underlying streamer error.
func (g *GainStreamer) Err() error {
	return g.s.Err()
}

func dbToLinear(db float64) float64 {
	if math.Abs(db) < 0.05 {
		return 1.0
	}
	return math.Pow(10, db/20.0)
}
