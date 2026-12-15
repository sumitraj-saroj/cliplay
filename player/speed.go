package player

import (
	"sync"

	"github.com/gopxl/beep/v2"
)

const (
	MinSpeed = 0.50
	MaxSpeed = 2.00
)

// SpeedStreamer adjusts playback speed smoothly via linear interpolation resampling.
// At 1.0x it passes samples straight through with zero overhead.
type SpeedStreamer struct {
	s beep.Streamer

	mu    sync.Mutex
	ratio float64
	buf   [][2]float64
	bufN  int
	pos   float64
	eof   bool
}

// NewSpeedStreamer wraps s with playback speed ratio (clamped to [0.5, 2.0]).
func NewSpeedStreamer(s beep.Streamer, ratio float64) *SpeedStreamer {
	return &SpeedStreamer{
		s:     s,
		ratio: clampSpeed(ratio),
		buf:   make([][2]float64, 2048),
	}
}

// SetRatio updates the playback speed ratio.
func (sp *SpeedStreamer) SetRatio(r float64) float64 {
	sp.mu.Lock()
	sp.ratio = clampSpeed(r)
	out := sp.ratio
	sp.mu.Unlock()
	return out
}

// Ratio returns the current playback speed ratio.
func (sp *SpeedStreamer) Ratio() float64 {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.ratio
}

// Stream fills samples at the configured playback speed.
func (sp *SpeedStreamer) Stream(samples [][2]float64) (int, bool) {
	sp.mu.Lock()
	ratio := sp.ratio
	sp.mu.Unlock()

	if ratio == 1.0 && sp.bufN == 0 {
		return sp.s.Stream(samples)
	}

	written := 0
	for written < len(samples) {
		idx := int(sp.pos)
		// Ensure we have at least idx+2 frames buffered for linear interpolation.
		for idx+1 >= sp.bufN && !sp.eof {
			if idx > 0 && idx < sp.bufN {
				rem := copy(sp.buf, sp.buf[idx:sp.bufN])
				sp.bufN = rem
				sp.pos -= float64(idx)
				idx = 0
			} else if idx >= sp.bufN {
				sp.bufN = 0
				sp.pos -= float64(idx)
				idx = 0
			}
			if sp.bufN >= len(sp.buf) {
				break
			}
			n, ok := sp.s.Stream(sp.buf[sp.bufN:])
			sp.bufN += n
			if !ok || n == 0 {
				sp.eof = true
				break
			}
		}

		if idx >= sp.bufN {
			break
		}
		frac := sp.pos - float64(idx)
		s0 := sp.buf[idx]
		s1 := s0
		if idx+1 < sp.bufN {
			s1 = sp.buf[idx+1]
		}
		samples[written][0] = s0[0] + (s1[0]-s0[0])*frac
		samples[written][1] = s0[1] + (s1[1]-s0[1])*frac
		written++
		sp.pos += ratio
	}

	if written == 0 {
		return 0, false
	}
	return written, true
}

// Err forwards the underlying streamer error.
func (sp *SpeedStreamer) Err() error {
	return sp.s.Err()
}

func clampSpeed(r float64) float64 {
	if r < MinSpeed {
		return MinSpeed
	}
	if r > MaxSpeed {
		return MaxSpeed
	}
	return r
}
