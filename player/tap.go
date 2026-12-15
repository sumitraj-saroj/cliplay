package player

import (
	"sync"

	"github.com/gopxl/beep/v2"
)

// Tap wraps a beep.Streamer and copies stereo frames into a lock-protected ring buffer
// so visualizers can read recent audio samples without blocking playback.
type Tap struct {
	s    beep.Streamer
	mu   sync.Mutex
	buf  [][2]float64
	pos  int
	size int
}

// NewTap creates a Tap with a ring buffer of bufSize stereo frames.
func NewTap(s beep.Streamer, bufSize int) *Tap {
	if bufSize <= 0 {
		bufSize = 4096
	}
	return &Tap{
		s:    s,
		buf:  make([][2]float64, bufSize),
		size: bufSize,
	}
}

// Stream passes audio through and records frames into the ring buffer.
func (t *Tap) Stream(samples [][2]float64) (int, bool) {
	n, ok := t.s.Stream(samples)
	if n == 0 {
		return n, ok
	}
	t.mu.Lock()
	src := samples[:n]
	if len(src) >= t.size {
		src = src[len(src)-t.size:]
		copy(t.buf, src)
		t.pos = 0
	} else {
		first := copy(t.buf[t.pos:], src)
		if first < len(src) {
			copy(t.buf, src[first:])
			t.pos = len(src) - first
		} else {
			t.pos = (t.pos + first) % t.size
		}
	}
	t.mu.Unlock()
	return n, ok
}

// Err forwards the wrapped streamer's error.
func (t *Tap) Err() error {
	return t.s.Err()
}

// CopyStereo copies the most recent len(dst) stereo frames into dst (oldest to newest).
func (t *Tap) CopyStereo(dst [][2]float64) int {
	if len(dst) == 0 || t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	want := min(len(dst), t.size)
	start := (t.pos - want + t.size) % t.size
	first := copy(dst, t.buf[start:min(start+want, t.size)])
	if first < want {
		copy(dst[first:], t.buf[:want-first])
	}
	return want
}

// Clear zeroes the ring buffer (e.g. when paused or stopped).
func (t *Tap) Clear() {
	if t == nil {
		return
	}
	t.mu.Lock()
	clear(t.buf)
	t.pos = 0
	t.mu.Unlock()
}
