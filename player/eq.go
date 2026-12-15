package player

import (
	"math"
	"sync"

	"github.com/gopxl/beep/v2"
)

// EQBandCount is the number of bands in the Winamp-style graphic EQ.
const EQBandCount = 10

// EQFreqs lists the 10 center frequencies in Hz.
var EQFreqs = [EQBandCount]float64{
	31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000,
}

// EQBandLabels lists short display labels for each band.
var EQBandLabels = [EQBandCount]string{
	"31", "62", "125", "250", "500", "1k", "2k", "4k", "8k", "16k",
}

// EQPreset defines a named 10-band gain curve in dB.
type EQPreset struct {
	Name  string
	Bands [EQBandCount]float64
}

// EQPresets lists the built-in equalizer presets.
var EQPresets = []EQPreset{
	{Name: "Flat", Bands: [EQBandCount]float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
	{Name: "Bass Boost", Bands: [EQBandCount]float64{6, 5, 4, 2, 0, 0, 0, 0, 0, 0}},
	{Name: "Vocal / Book", Bands: [EQBandCount]float64{-2, -1, 0, 2, 4, 4, 3, 1, 0, -1}},
	{Name: "Lo-Fi", Bands: [EQBandCount]float64{3, 2, 1, 0, -1, -2, -3, -4, -5, -6}},
	{Name: "Electronic", Bands: [EQBandCount]float64{5, 4, 1, 0, -1, 1, 2, 3, 4, 4}},
	{Name: "Rock", Bands: [EQBandCount]float64{4, 3, 1, -1, -1, 0, 2, 3, 4, 3}},
	{Name: "Jazz", Bands: [EQBandCount]float64{2, 1, 0, 1, 2, 2, 1, 1, 2, 2}},
	{Name: "Classical", Bands: [EQBandCount]float64{0, 0, 0, 0, 0, 0, -1, -1, 1, 2}},
	{Name: "Treble Boost", Bands: [EQBandCount]float64{0, 0, 0, 0, 0, 1, 2, 4, 5, 6}},
	{Name: "Late Night", Bands: [EQBandCount]float64{-3, -2, 0, 2, 3, 2, 1, 0, -1, -2}},
}

// biquad holds Direct Form II Transposed coefficients and stereo delay state.
type biquad struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1L, z2L   float64
	z1R, z2R   float64
	active     bool
}

func computePeaking(freq, sampleRate, gainDB, q float64) (b0, b1, b2, a1, a2 float64, active bool) {
	if math.Abs(gainDB) < 0.05 || freq >= sampleRate*0.48 {
		return 1, 0, 0, 0, 0, false
	}
	a := math.Pow(10, gainDB/40.0)
	w0 := 2 * math.Pi * freq / sampleRate
	cosW0 := math.Cos(w0)
	alpha := math.Sin(w0) / (2 * q)

	b0Raw := 1 + alpha*a
	b1Raw := -2 * cosW0
	b2Raw := 1 - alpha*a
	a0Raw := 1 + alpha/a
	a1Raw := -2 * cosW0
	a2Raw := 1 - alpha/a

	return b0Raw / a0Raw, b1Raw / a0Raw, b2Raw / a0Raw, a1Raw / a0Raw, a2Raw / a0Raw, true
}

// EQStreamer applies a 10-band parametric biquad equalizer to a stereo stream.
type EQStreamer struct {
	s          beep.Streamer
	sampleRate float64

	mu      sync.Mutex
	enabled bool
	bands   [EQBandCount]float64
	filters [EQBandCount]biquad
}

// NewEQStreamer creates a 10-band EQ wrapping s at sampleRate.
func NewEQStreamer(s beep.Streamer, sampleRate beep.SampleRate, enabled bool, bands [EQBandCount]float64) *EQStreamer {
	eq := &EQStreamer{
		s:          s,
		sampleRate: float64(sampleRate),
		enabled:    enabled,
	}
	eq.SetBands(bands)
	return eq
}

// SetEnabled turns EQ processing on or off.
func (e *EQStreamer) SetEnabled(on bool) {
	e.mu.Lock()
	e.enabled = on
	e.mu.Unlock()
}

// SetBands updates all 10 band gains in dB (clamped to [-12, +12]).
func (e *EQStreamer) SetBands(bands [EQBandCount]float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range EQBandCount {
		g := clampEQ(bands[i])
		e.bands[i] = g
		b0, b1, b2, a1, a2, active := computePeaking(EQFreqs[i], e.sampleRate, g, 1.41)
		e.filters[i].b0 = b0
		e.filters[i].b1 = b1
		e.filters[i].b2 = b2
		e.filters[i].a1 = a1
		e.filters[i].a2 = a2
		e.filters[i].active = active
	}
}

// SetBand updates a single band gain in dB.
func (e *EQStreamer) SetBand(idx int, gainDB float64) {
	if idx < 0 || idx >= EQBandCount {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	g := clampEQ(gainDB)
	e.bands[idx] = g
	b0, b1, b2, a1, a2, active := computePeaking(EQFreqs[idx], e.sampleRate, g, 1.41)
	e.filters[idx].b0 = b0
	e.filters[idx].b1 = b1
	e.filters[idx].b2 = b2
	e.filters[idx].a1 = a1
	e.filters[idx].a2 = a2
	e.filters[idx].active = active
}

// Stream filters audio in place with soft clipping protection.
func (e *EQStreamer) Stream(samples [][2]float64) (int, bool) {
	n, ok := e.s.Stream(samples)
	if n == 0 {
		return n, ok
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.enabled {
		return n, ok
	}

	anyActive := false
	for i := range EQBandCount {
		if e.filters[i].active {
			anyActive = true
			break
		}
	}
	if !anyActive {
		return n, ok
	}

	for i := range n {
		l := samples[i][0]
		r := samples[i][1]
		for b := range EQBandCount {
			f := &e.filters[b]
			if !f.active {
				continue
			}
			yL := f.b0*l + f.z1L
			f.z1L = f.b1*l - f.a1*yL + f.z2L
			f.z2L = f.b2*l - f.a2*yL
			l = yL

			yR := f.b0*r + f.z1R
			f.z1R = f.b1*r - f.a1*yR + f.z2R
			f.z2R = f.b2*r - f.a2*yR
			r = yR
		}
		// Soft clamp to prevent harsh digital clipping on heavy boost.
		samples[i][0] = softClip(l)
		samples[i][1] = softClip(r)
	}
	return n, ok
}

// Err forwards the underlying streamer error.
func (e *EQStreamer) Err() error {
	return e.s.Err()
}

func clampEQ(db float64) float64 {
	if db < -12 {
		return -12
	}
	if db > 12 {
		return 12
	}
	return db
}

// softClip smoothly limits peaks above ±0.9 using a C1-continuous tanh knee.
func softClip(x float64) float64 {
	const knee = 0.9
	if x > knee {
		return knee + (1.0-knee)*math.Tanh((x-knee)/(1.0-knee))
	}
	if x < -knee {
		return -knee + (1.0-knee)*math.Tanh((x+knee)/(1.0-knee))
	}
	return x
}
