package player

import (
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
)

// preloadedTrack holds a decoded next track ready for zero-gap handoff.
type preloadedTrack struct {
	path     string
	stream   beep.StreamSeekCloser
	chain    beep.Streamer // resampled to outputSampleRate
	format   beep.Format
	duration time.Duration
	gainDB   float64
}

func (pt *preloadedTrack) close() {
	if pt != nil && pt.stream != nil {
		_ = pt.stream.Close()
		pt.stream = nil
	}
}

// gaplessStreamer seamlessly switches from current to next on the exact frame
// current hits EOF, invoking onAdvance so the player and UI update metadata.
type gaplessStreamer struct {
	mu        sync.Mutex
	cur       beep.Streamer
	next      *preloadedTrack
	onAdvance func(pt *preloadedTrack)
}

func newGaplessStreamer(cur beep.Streamer, onAdvance func(pt *preloadedTrack)) *gaplessStreamer {
	return &gaplessStreamer{
		cur:       cur,
		onAdvance: onAdvance,
	}
}

func (g *gaplessStreamer) SetNext(pt *preloadedTrack) {
	g.mu.Lock()
	if g.next != nil {
		g.next.close()
	}
	g.next = pt
	g.mu.Unlock()
}

func (g *gaplessStreamer) ClearNext() {
	g.mu.Lock()
	if g.next != nil {
		g.next.close()
		g.next = nil
	}
	g.mu.Unlock()
}

func (g *gaplessStreamer) Stream(samples [][2]float64) (int, bool) {
	g.mu.Lock()
	cur := g.cur
	g.mu.Unlock()

	if cur == nil {
		return 0, false
	}
	n, ok := cur.Stream(samples)
	if ok && n > 0 {
		return n, true
	}

	// Current stream reached EOF — attempt zero-gap handoff to preloaded next track.
	g.mu.Lock()
	pt := g.next
	g.next = nil
	if pt != nil {
		g.cur = pt.chain
	}
	cb := g.onAdvance
	g.mu.Unlock()

	if pt == nil {
		return n, false
	}

	if cb != nil {
		cb(pt)
	}

	// Fill any remaining frames in this audio callback buffer from the new track!
	if n < len(samples) {
		n2, ok2 := pt.chain.Stream(samples[n:])
		return n + n2, ok2 || n > 0
	}
	return n, true
}

func (g *gaplessStreamer) Err() error {
	g.mu.Lock()
	cur := g.cur
	g.mu.Unlock()
	if cur != nil {
		return cur.Err()
	}
	return nil
}
