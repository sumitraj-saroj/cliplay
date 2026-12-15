package ui

import (
	"math"
	"math/cmplx"
	"sync"
)

const fftSize = 2048

var (
	fftInitOnce sync.Once
	hannWindow  [fftSize]float64
	bitRevTable [fftSize]int
	twiddleStep [12]complex128 // log2(2048) = 11 stages
)

func initFFTTables() {
	fftInitOnce.Do(func() {
		for i := range fftSize {
			hannWindow[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(fftSize-1)))
		}
		for i := range fftSize {
			j := 0
			x := i
			for bit := fftSize >> 1; bit > 0; bit >>= 1 {
				if x&1 != 0 {
					j |= bit
				}
				x >>= 1
			}
			bitRevTable[i] = j
		}
		for stage, size := 1, 2; size <= fftSize; stage, size = stage+1, size<<1 {
			twiddleStep[stage] = cmplx.Rect(1, -2*math.Pi/float64(size))
		}
	})
}

// fft computes an in-place radix-2 Cooley-Tukey FFT on a fixed fftSize slice
// using precomputed bit-reversal indices and stage twiddle factors.
func fft(a []complex128) {
	initFFTTables()
	n := len(a)
	if n != fftSize {
		fftGeneric(a)
		return
	}
	for i := range fftSize {
		j := bitRevTable[i]
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for stage, size := 1, 2; size <= fftSize; stage, size = stage+1, size<<1 {
		half := size >> 1
		wStep := twiddleStep[stage]
		for i := 0; i < fftSize; i += size {
			w := complex(1, 0)
			for j := range half {
				u := a[i+j]
				v := a[i+j+half] * w
				a[i+j] = u + v
				a[i+j+half] = u - v
				w *= wStep
			}
		}
	}
}

func fftGeneric(a []complex128) {
	n := len(a)
	if n <= 1 {
		return
	}
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		angle := -2 * math.Pi / float64(size)
		wStep := cmplx.Rect(1, angle)
		for i := 0; i < n; i += size {
			w := complex(1, 0)
			for j := range half {
				u := a[i+j]
				v := a[i+j+half] * w
				a[i+j] = u + v
				a[i+j+half] = u - v
				w *= wStep
			}
		}
	}
}

// SpectrumAnalyzer reuses scratch buffers across frames to compute log-spaced
// spectrum bands with zero per-frame heap allocations.
type SpectrumAnalyzer struct {
	fftBuf   [fftSize]complex128
	mags     [fftSize / 2]float64
	bands    []float64
	smoothed []float64
}

// Compute fills and returns a slice of numBands perceptually balanced frequency
// magnitudes normalized to [0, 1]. Uses a 2048-point Hann-windowed FFT, log-spaced
// bins (55 Hz–16 kHz), ~+3.4 dB/octave pink-noise tilt compensation, and a
// RMS/peak hybrid for wide high-frequency bins so treble remains lively.
func (sa *SpectrumAnalyzer) Compute(stereo [][2]float64, sampleRate, numBands int) []float64 {
	if numBands <= 0 {
		return nil
	}
	if cap(sa.bands) < numBands {
		sa.bands = make([]float64, numBands)
		sa.smoothed = make([]float64, numBands)
	} else {
		sa.bands = sa.bands[:numBands]
		sa.smoothed = sa.smoothed[:numBands]
	}
	if len(stereo) == 0 {
		clear(sa.bands)
		return sa.bands
	}
	if sampleRate <= 0 {
		sampleRate = 44100
	}

	initFFTTables()
	start := max(0, len(stereo)-fftSize)
	count := len(stereo) - start
	offset := fftSize - count
	for i := range offset {
		sa.fftBuf[i] = 0
	}
	if count == fftSize {
		for i := range fftSize {
			s := stereo[start+i]
			mono := 0.5 * (s[0] + s[1])
			sa.fftBuf[i] = complex(mono*hannWindow[i], 0)
		}
	} else {
		denom := float64(max(1, count-1))
		for i := range count {
			s := stereo[start+i]
			mono := 0.5 * (s[0] + s[1])
			win := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/denom))
			sa.fftBuf[offset+i] = complex(mono*win, 0)
		}
	}

	fft(sa.fftBuf[:])

	const half = fftSize / 2
	scale := 2.0 / float64(max(1, count))
	sa.mags[0] = 0
	for k := 1; k < half; k++ {
		c := sa.fftBuf[k]
		re, im := real(c), imag(c)
		sa.mags[k] = math.Hypot(re, im) * scale
	}

	const minFreq = 55.0
	maxFreq := min(16000.0, float64(sampleRate)*0.45)
	freqRatio := maxFreq / minFreq
	binHz := float64(sampleRate) / float64(fftSize)

	for b := range numBands {
		t0 := float64(b) / float64(numBands)
		t1 := float64(b+1) / float64(numBands)
		f0 := minFreq * math.Pow(freqRatio, t0)
		f1 := minFreq * math.Pow(freqRatio, t1)
		fCenter := math.Sqrt(f0 * f1)

		loF := f0 / binHz
		hiF := f1 / binHz

		var energy float64
		if hiF-loF < 1.2 {
			// Narrow low-frequency band: linearly interpolate between adjacent FFT bins
			// so adjacent bass bars form a smooth curve instead of a flat plateau.
			pos := fCenter / binHz
			i0 := max(1, min(half-2, int(math.Floor(pos))))
			frac := pos - float64(i0)
			energy = sa.mags[i0]*(1-frac) + sa.mags[i0+1]*frac
		} else {
			lo := max(1, int(math.Floor(loF)))
			hi := min(half-1, max(lo, int(math.Ceil(hiF))))
			var sumSq, peak float64
			for k := lo; k <= hi; k++ {
				m := sa.mags[k]
				sumSq += m * m
				if m > peak {
					peak = m
				}
			}
			rms := math.Sqrt(sumSq / float64(hi-lo+1))
			// Blend RMS with band peak so treble transients (hi-hats, cymbals, snares)
			// remain crisp and visible rather than averaged flat across wide high bins.
			energy = 0.70*rms + 0.30*peak
		}

		// Pink-noise tilt (+3.4 dB/octave compensation) so mids & highs stay expressive.
		octaves := math.Log2(fCenter / minFreq)
		tiltDB := octaves * 3.4

		db := 20*math.Log10(energy+1e-9) + tiltDB
		// Dynamic range: -56 dB noise floor to -8 dB ceiling.
		norm := (db + 56.0) / 48.0
		if norm < 0 {
			norm = 0
		} else if norm > 1 {
			norm = 1
		}
		// Gentle power curve for punchy contrast between quiet floor and beats.
		sa.bands[b] = math.Pow(norm, 1.12)
	}

	// Light spatial smoothing [0.16, 0.68, 0.16] for a fluid contour.
	if numBands >= 3 {
		sa.smoothed[0] = 0.80*sa.bands[0] + 0.20*sa.bands[1]
		sa.smoothed[numBands-1] = 0.80*sa.bands[numBands-1] + 0.20*sa.bands[numBands-2]
		for i := 1; i < numBands-1; i++ {
			sa.smoothed[i] = 0.16*sa.bands[i-1] + 0.68*sa.bands[i] + 0.16*sa.bands[i+1]
		}
		return sa.smoothed
	}
	return sa.bands
}

// ComputeBands converts stereo time-domain samples into numBands perceptually
// balanced frequency magnitudes normalized to [0, 1].
func ComputeBands(stereo [][2]float64, sampleRate, numBands int) []float64 {
	var sa SpectrumAnalyzer
	out := sa.Compute(stereo, sampleRate, numBands)
	cp := make([]float64, len(out))
	copy(cp, out)
	return cp
}
