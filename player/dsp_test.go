package player

import (
	"math"
	"testing"
)

type finiteSine struct {
	freq  float64
	sr    float64
	pos   int
	total int
}

func (f *finiteSine) Stream(samples [][2]float64) (int, bool) {
	rem := f.total - f.pos
	if rem <= 0 {
		return 0, false
	}
	n := min(len(samples), rem)
	for i := range n {
		v := 0.5 * math.Sin(2*math.Pi*f.freq*float64(f.pos)/f.sr)
		samples[i] = [2]float64{v, v}
		f.pos++
	}
	return n, true
}

func (f *finiteSine) Err() error { return nil }

func TestEQBoostsTargetFrequency(t *testing.T) {
	sr := 44100.0
	srcFlat := &finiteSine{freq: 1000, sr: sr, total: 4096}
	srcBoost := &finiteSine{freq: 1000, sr: sr, total: 4096}

	var bands [EQBandCount]float64
	bands[5] = 6.0 // 1000 Hz +6 dB
	eq := NewEQStreamer(srcBoost, outputSampleRate, true, bands)

	bufFlat := make([][2]float64, 4096)
	bufBoost := make([][2]float64, 4096)
	srcFlat.Stream(bufFlat)
	eq.Stream(bufBoost)

	rms := func(b [][2]float64) float64 {
		var sum float64
		for _, s := range b[1024:] {
			sum += s[0] * s[0]
		}
		return math.Sqrt(sum / float64(len(b)-1024))
	}
	if rms(bufBoost) <= rms(bufFlat)*1.4 {
		t.Fatalf("expected 1kHz boost: flat=%f boost=%f", rms(bufFlat), rms(bufBoost))
	}
}

func TestSpeedStreamerHalvesLengthAt2x(t *testing.T) {
	src := &finiteSine{freq: 440, sr: 44100, total: 4000}
	sp := NewSpeedStreamer(src, 2.0)

	buf := make([][2]float64, 512)
	total := 0
	for {
		n, ok := sp.Stream(buf)
		total += n
		if !ok {
			break
		}
	}
	if total < 1900 || total > 2100 {
		t.Fatalf("expected ~2000 frames at 2.0x speed, got %d", total)
	}
}

func TestReplayGainParseAndScale(t *testing.T) {
	db, ok := parseDBString("-6.02 dB")
	if !ok || math.Abs(db+6.02) > 0.01 {
		t.Fatalf("parseDBString failed: db=%v ok=%v", db, ok)
	}
	src := &finiteSine{freq: 440, sr: 44100, total: 512}
	g := NewGainStreamer(src, -6.02)
	buf := make([][2]float64, 512)
	g.Stream(buf)
	for _, s := range buf {
		if math.Abs(s[0]) > 0.27 {
			t.Fatalf("expected ~0.25 peak after -6dB, got %f", s[0])
		}
	}
}

func TestGaplessSeamlessHandoff(t *testing.T) {
	s1 := &finiteSine{freq: 440, sr: 44100, total: 300}
	s2 := &finiteSine{freq: 880, sr: 44100, total: 300}

	advanced := false
	gap := newGaplessStreamer(s1, func(pt *preloadedTrack) {
		advanced = true
	})
	gap.SetNext(&preloadedTrack{path: "/next.mp3", chain: s2})

	buf := make([][2]float64, 512)
	total := 0
	for {
		n, ok := gap.Stream(buf)
		total += n
		if !ok {
			break
		}
	}
	if !advanced {
		t.Fatalf("expected gapless advance callback")
	}
	if total != 600 {
		t.Fatalf("expected seamless 600 total frames, got %d", total)
	}
}
