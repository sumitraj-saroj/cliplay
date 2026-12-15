package ui

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// VisMode selects one of the curated visualizers cycled via the `v` key.
type VisMode int

const (
	VisClassicLED VisMode = iota
	VisMirror
	VisReflect
	VisWave
	VisBraille
	VisBars
	VisClassicPeak
	VisScope
	VisMatrix
	VisOmarchy
	VisCount
)

var visNames = [VisCount]string{
	VisClassicLED:  "ClassicLED",
	VisMirror:      "Mirror",
	VisReflect:     "Reflect",
	VisWave:        "Wave",
	VisBraille:     "Braille",
	VisBars:        "Bars",
	VisClassicPeak: "ClassicPeak",
	VisScope:       "Scope",
	VisMatrix:      "Matrix",
	VisOmarchy:     "Omarchy",
}

// ParseVisMode resolves a visualizer mode by name (case-insensitive).
func ParseVisMode(name string) VisMode {
	for i, n := range visNames {
		if strings.EqualFold(n, name) {
			return VisMode(i)
		}
	}
	return VisClassicLED
}

// VisualizerNames returns all mode names in cycle order.
func VisualizerNames() []string {
	out := make([]string, VisCount)
	copy(out, visNames[:])
	return out
}

// VisOptions configures bar geometry and rendering options.
type VisOptions struct {
	BarWidth    int  // columns per bar (default 2, range 1..6)
	BarGap      int  // gap columns between bars (default 0, range 0..4)
	BrailleBars bool // render bar modes using 2x4 braille dots
}

type visPaletteKey struct {
	accent    string
	peak      string
	bg        string
	muted     string
	brightFG  string
	selection string
	height    int
}

type visPalette struct {
	key          visPaletteKey
	rowStyles    []lipgloss.Style // vertical gradient from bottom (Accent) to top (Peak)
	mirrorStyles []lipgloss.Style // vertical gradient by distance from center
	reflStyles   []lipgloss.Style // dimmed vertical gradient for reflections
	peakStyle    lipgloss.Style
	baseStyle    lipgloss.Style
	horizonStyle lipgloss.Style
}

type visFrameKey struct {
	mode        VisMode
	width       int
	height      int
	barWidth    int
	barGap      int
	brailleBars bool
	accent      string
	peak        string
	bg          string
	paused      bool
}

// Visualizer holds smoothed spectrum state, auto-gain envelope, peak caps,
// reusable FFT/rendering buffers, and cached vertical gradient styles.
type Visualizer struct {
	Mode      VisMode
	opts      VisOptions
	analyzer  SpectrumAnalyzer
	smooth    []float64
	peaks     []float64
	peakVel   []float64
	peakHold  []int
	agcPeak   float64
	matrixY   []float64
	matrixSpd []float64
	frame     int

	palette    visPalette
	brailleBuf []rune
	lastKey    visFrameKey
	lastFrame  string
	hasCache   bool
}

// NewVisualizer creates a Visualizer starting in mode with default bar geometry (width 2, gap 0).
func NewVisualizer(mode VisMode) *Visualizer {
	return &Visualizer{
		Mode:    mode,
		opts:    VisOptions{BarWidth: 2, BarGap: 0},
		agcPeak: 0.65,
	}
}

// SetOptions updates bar width, gap, and braille bar preference.
func (v *Visualizer) SetOptions(opts VisOptions) {
	if opts.BarWidth < 1 {
		opts.BarWidth = 2
	} else if opts.BarWidth > 6 {
		opts.BarWidth = 6
	}
	if opts.BarGap < 0 {
		opts.BarGap = 0
	} else if opts.BarGap > 4 {
		opts.BarGap = 4
	}
	v.opts = opts
	v.hasCache = false
}

// Options returns the active visualizer geometry options.
func (v *Visualizer) Options() VisOptions {
	return v.opts
}

// Name returns the display name of the active visualizer.
func (v *Visualizer) Name() string {
	if v.Mode >= 0 && v.Mode < VisCount {
		return visNames[v.Mode]
	}
	return visNames[0]
}

// Next cycles to the next visualizer mode.
func (v *Visualizer) Next() string {
	v.Mode = (v.Mode + 1) % VisCount
	v.hasCache = false
	return v.Name()
}

// Prev cycles to the previous visualizer mode.
func (v *Visualizer) Prev() string {
	v.Mode = (v.Mode - 1 + VisCount) % VisCount
	v.hasCache = false
	return v.Name()
}

// Render renders the active visualizer at width x height characters.
// When playing is false, it renders the stopped/idle state.
func (v *Visualizer) Render(stereo [][2]float64, sampleRate, width, height int, playing bool, s Styles) string {
	return v.RenderState(stereo, sampleRate, width, height, playing, false, s)
}

// RenderState renders the active visualizer with explicit playing and paused states.
// When paused, FFT and smoothing are suspended and the frozen frame is cached.
// When stopped and decayed to zero, the idle frame is cached to minimize CPU usage.
func (v *Visualizer) RenderState(stereo [][2]float64, sampleRate, width, height int, playing, paused bool, s Styles) string {
	if width < 8 || height < 2 {
		return ""
	}

	fk := visFrameKey{
		mode:        v.Mode,
		width:       width,
		height:      height,
		barWidth:    v.opts.BarWidth,
		barGap:      v.opts.BarGap,
		brailleBars: v.opts.BrailleBars,
		accent:      s.Theme.Accent,
		peak:        s.Theme.Peak,
		bg:          s.Theme.BG,
		paused:      paused,
	}

	// When paused: freeze visualizer completely (no FFT, no smoothing decay, zero allocs on cache hit).
	if paused && !playing {
		if v.hasCache && v.lastKey == fk {
			return v.lastFrame
		}
		v.ensurePalette(s, height)
		out := v.renderCurrentMode(stereo, width, height, false, s)
		v.lastKey = fk
		v.lastFrame = out
		v.hasCache = true
		return out
	}

	// When stopped and already decayed to silence: return cached idle frame with zero FFT work.
	if !playing && v.isQuiet() && v.hasCache && v.lastKey == fk {
		return v.lastFrame
	}

	v.ensurePalette(s, height)

	if playing {
		v.frame++
		numBands := v.targetBands(width)
		bands := v.analyzer.Compute(stereo, sampleRate, numBands)
		v.applyAutoGain(bands)
		v.updateSmooth(bands)
		v.hasCache = false
		out := v.renderCurrentMode(stereo, width, height, true, s)
		v.lastKey = fk
		v.lastFrame = out
		return out
	}

	// Stopped but still decaying from previous playback: decay smoothly without running FFT.
	v.decayToZero()
	out := v.renderCurrentMode(stereo, width, height, false, s)
	if v.isQuiet() {
		v.lastKey = fk
		v.lastFrame = out
		v.hasCache = true
	}
	return out
}

func (v *Visualizer) targetBands(width int) int {
	stride := max(1, v.opts.BarWidth+v.opts.BarGap)
	bars := max(8, (width+v.opts.BarGap)/stride)
	return max(24, min(64, bars))
}

func (v *Visualizer) isQuiet() bool {
	for i := range v.smooth {
		if v.smooth[i] > 0.004 || v.peaks[i] > 0.004 {
			return false
		}
	}
	return true
}

func (v *Visualizer) applyAutoGain(bands []float64) {
	const (
		noiseFloor = 0.08 // below this, attenuate softly instead of boosting noise
		minPeak    = 0.28 // prevents excessive gain on quiet passages
		maxGain    = 2.40
		targetHead = 0.92
	)
	var frameMax float64
	for _, b := range bands {
		if b > frameMax {
			frameMax = b
		}
	}
	if frameMax < noiseFloor {
		// Soft gate on quiet passages so background noise never pumps.
		attenuation := frameMax / noiseFloor
		v.agcPeak = max(minPeak, v.agcPeak*0.998)
		for i := range bands {
			bands[i] *= attenuation
		}
		return
	}
	if frameMax > v.agcPeak {
		v.agcPeak = 0.28*frameMax + 0.72*v.agcPeak
	} else {
		// Slow-moving running max decays over ~3–4 seconds at 30 FPS.
		v.agcPeak = max(minPeak, v.agcPeak*0.993)
	}
	gain := min(maxGain, targetHead/max(minPeak, v.agcPeak))
	for i := range bands {
		val := bands[i] * gain
		if val > 1.0 {
			val = 1.0
		}
		bands[i] = val
	}
}

func (v *Visualizer) updateSmooth(bands []float64) {
	n := len(bands)
	if len(v.smooth) != n {
		v.smooth = make([]float64, n)
		v.peaks = make([]float64, n)
		v.peakVel = make([]float64, n)
		v.peakHold = make([]int, n)
	}
	for i, b := range bands {
		// Fast attack (~0.72) and slow release (~0.16).
		if b > v.smooth[i] {
			v.smooth[i] = 0.72*b + 0.28*v.smooth[i]
		} else {
			v.smooth[i] = 0.16*b + 0.84*v.smooth[i]
			if v.smooth[i] < 0.004 {
				v.smooth[i] = 0
			}
		}
		// Peak cap: hold briefly, then fall with gravity-style acceleration.
		if v.smooth[i] >= v.peaks[i] {
			v.peaks[i] = v.smooth[i]
			v.peakHold[i] = 9
			v.peakVel[i] = 0.005
		} else if v.peakHold[i] > 0 {
			v.peakHold[i]--
		} else {
			v.peakVel[i] = min(0.06, v.peakVel[i]+0.0045)
			v.peaks[i] = max(0, v.peaks[i]-v.peakVel[i])
		}
	}
}

func (v *Visualizer) decayToZero() {
	for i := range v.smooth {
		v.smooth[i] *= 0.84
		if v.smooth[i] < 0.004 {
			v.smooth[i] = 0
		}
		if v.peakHold[i] > 0 {
			v.peakHold[i]--
		} else {
			v.peakVel[i] = min(0.06, v.peakVel[i]+0.0045)
			v.peaks[i] = max(0, v.peaks[i]-v.peakVel[i])
		}
	}
}

func (v *Visualizer) bandAt(col, cols int) (val, peak float64) {
	n := len(v.smooth)
	if n == 0 || cols <= 0 {
		return 0, 0
	}
	if cols == 1 {
		return v.smooth[0], v.peaks[0]
	}
	pos := float64(col) * float64(n-1) / float64(cols-1)
	i0 := int(math.Floor(pos))
	i1 := min(n-1, i0+1)
	frac := pos - float64(i0)
	val = v.smooth[i0]*(1-frac) + v.smooth[i1]*frac
	peak = v.peaks[i0]*(1-frac) + v.peaks[i1]*frac
	return val, peak
}

func (v *Visualizer) barGeometry(width int) (bars, barW, gap, padLeft int) {
	barW = max(1, v.opts.BarWidth)
	gap = max(0, v.opts.BarGap)
	stride := barW + gap
	bars = max(4, (width+gap)/stride)
	usedW := bars*barW + (bars-1)*gap
	padLeft = max(0, (width-usedW)/2)
	return bars, barW, gap, padLeft
}

// rgb represents an 8-bit sRGB color for smooth 24-bit vertical gradient interpolation.
type rgb struct {
	r, g, b float64
}

func parseHexRGB(hex string) rgb {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return rgb{128, 128, 128}
	}
	rv, _ := strconv.ParseUint(hex[0:2], 16, 8)
	gv, _ := strconv.ParseUint(hex[2:4], 16, 8)
	bv, _ := strconv.ParseUint(hex[4:6], 16, 8)
	return rgb{float64(rv), float64(gv), float64(bv)}
}

func mixRGB(a, b rgb, t float64) rgb {
	t = max(0, min(1, t))
	return rgb{
		r: a.r + (b.r-a.r)*t,
		g: a.g + (b.g-a.g)*t,
		b: a.b + (b.b-a.b)*t,
	}
}

func rgbToColor(c rgb) color.Color {
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x",
		uint8(math.Round(max(0, min(255, c.r)))),
		uint8(math.Round(max(0, min(255, c.g)))),
		uint8(math.Round(max(0, min(255, c.b)))),
	))
}

func (v *Visualizer) ensurePalette(s Styles, height int) {
	key := visPaletteKey{
		accent:    s.Theme.Accent,
		peak:      s.Theme.Peak,
		bg:        s.Theme.BG,
		muted:     s.Theme.Muted,
		brightFG:  s.Theme.BrightFG,
		selection: s.Theme.Selection,
		height:    height,
	}
	if v.palette.key == key && len(v.palette.rowStyles) == height {
		return
	}

	cAccent := parseHexRGB(s.Theme.Accent)
	cPeak := parseHexRGB(s.Theme.Peak)
	cBG := parseHexRGB(s.Theme.BG)
	cBright := parseHexRGB(s.Theme.BrightFG)

	rowStyles := make([]lipgloss.Style, height)
	mirrorStyles := make([]lipgloss.Style, height)
	reflStyles := make([]lipgloss.Style, height)
	mid := float64(height) / 2.0

	for r := range height {
		// Vertical gradient strictly by height: Accent (bottom) -> Peak (top).
		elev := float64(height-1-r) / float64(max(1, height-1))
		c := mixRGB(cAccent, cPeak, elev)
		rowStyles[r] = lipgloss.NewStyle().Foreground(rgbToColor(c))

		// Mirror gradient by vertical distance from center horizon.
		dist := math.Abs(float64(r)+0.5-mid) / max(1.0, mid)
		mc := mixRGB(cAccent, cPeak, dist)
		mirrorStyles[r] = lipgloss.NewStyle().Foreground(rgbToColor(mc))

		// Dimmed reflection gradient fading smoothly into theme background.
		dimRatio := 0.36 * (1.0 - 0.55*float64(r)/float64(max(1, height-1)))
		rc := mixRGB(cBG, cAccent, dimRatio)
		reflStyles[r] = lipgloss.NewStyle().Foreground(rgbToColor(rc))
	}

	v.palette = visPalette{
		key:          key,
		rowStyles:    rowStyles,
		mirrorStyles: mirrorStyles,
		reflStyles:   reflStyles,
		peakStyle:    lipgloss.NewStyle().Foreground(rgbToColor(mixRGB(cPeak, cBright, 0.30))),
		baseStyle:    lipgloss.NewStyle().Foreground(s.Selection),
		horizonStyle: lipgloss.NewStyle().Foreground(s.Selection),
	}
}

func (v *Visualizer) renderCurrentMode(stereo [][2]float64, width, height int, playing bool, s Styles) string {
	switch v.Mode {
	case VisClassicLED:
		if v.opts.BrailleBars {
			return v.renderBrailleBars(width, height, true)
		}
		return v.renderClassicLED(width, height)
	case VisMirror:
		return v.renderMirror(width, height)
	case VisReflect:
		return v.renderReflect(width, height)
	case VisWave:
		return v.renderWave(stereo, width, height, playing)
	case VisBraille:
		return v.renderBrailleBars(width, height, true)
	case VisBars:
		return v.renderBars(width, height)
	case VisClassicPeak:
		return v.renderClassicPeak(width, height)
	case VisScope:
		return v.renderScope(stereo, width, height, playing)
	case VisMatrix:
		return v.renderMatrix(width, height, playing, s)
	case VisOmarchy:
		return v.renderOmarchy(width, height, playing, s)
	default:
		return v.renderClassicLED(width, height)
	}
}

var eighthBlocks = [9]rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// flushRun renders a contiguous run of same-colored bar runes with one style call.
func flushRun(out, run *strings.Builder, st lipgloss.Style) {
	if run.Len() > 0 {
		out.WriteString(st.Render(run.String()))
		run.Reset()
	}
}

// 1. ClassicLED: Configurable-width bars (default 2 cols, 0 gap) with 1/8th-block
// tops, strictly vertical theme gradient, and gravity peak-hold caps.
func (v *Visualizer) renderClassicLED(width, height int) string {
	cols, barW, gap, padLeft := v.barGeometry(width)
	gapStr := strings.Repeat(" ", gap)
	padStr := strings.Repeat(" ", padLeft)
	peakGlyph := strings.Repeat("▁", barW)
	baseGlyph := strings.Repeat("▁", barW)
	emptyGlyph := strings.Repeat(" ", barW)

	rows := make([]string, height)
	var b, run strings.Builder
	b.Grow(width * 2)
	run.Grow(width)

	for r := range height {
		b.Reset()
		run.Reset()
		fromBottom := height - 1 - r
		rowSt := v.palette.rowStyles[r]

		if padLeft > 0 {
			b.WriteString(padStr)
		}
		for c := range cols {
			if c > 0 && gap > 0 {
				flushRun(&b, &run, rowSt)
				b.WriteString(gapStr)
			}
			val, pk := v.bandAt(c, cols)
			h := val * float64(height)
			fill := h - float64(fromBottom)
			pkRow := int(math.Floor(pk * float64(height-1)))

			switch {
			case fill >= 1.0:
				for range barW {
					run.WriteRune('█')
				}
			case fill > 0.04:
				idx := max(1, min(8, int(math.Round(fill*8))))
				ch := eighthBlocks[idx]
				for range barW {
					run.WriteRune(ch)
				}
			case pk > 0.08 && pkRow == fromBottom && fromBottom > 0:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.peakStyle.Render(peakGlyph))
			case fromBottom == 0:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.baseStyle.Render(baseGlyph))
			default:
				flushRun(&b, &run, rowSt)
				b.WriteString(emptyGlyph)
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// 2. Mirror: Symmetric bars growing up and down from the center horizon,
// respecting configured bar width and gap, colored by vertical distance from center.
func (v *Visualizer) renderMirror(width, height int) string {
	cols, barW, gap, padLeft := v.barGeometry(width)
	gapStr := strings.Repeat(" ", gap)
	padStr := strings.Repeat(" ", padLeft)
	emptyGlyph := strings.Repeat(" ", barW)
	horizonGlyph := strings.Repeat("─", barW)

	mid := float64(height) / 2.0
	midRow := height / 2

	rows := make([]string, height)
	var b, run strings.Builder
	b.Grow(width * 2)
	run.Grow(width)

	for r := range height {
		b.Reset()
		run.Reset()
		rowSt := v.palette.mirrorStyles[r]
		isBottom := float64(r)+0.5 > mid

		if padLeft > 0 {
			b.WriteString(padStr)
		}
		for c := range cols {
			if c > 0 && gap > 0 {
				flushRun(&b, &run, rowSt)
				b.WriteString(gapStr)
			}
			val, _ := v.bandAt(c, cols)
			span := val * mid
			cellDist := math.Abs(float64(r) + 0.5 - mid)
			fill := span - cellDist + 0.5

			switch {
			case fill >= 1.0:
				for range barW {
					run.WriteRune('█')
				}
			case fill > 0.04:
				var ch rune
				if isBottom {
					// Downward-growing bar tip without background fill artifacts.
					switch {
					case fill >= 0.72:
						ch = '█'
					case fill >= 0.35:
						ch = '▀'
					default:
						ch = '▔'
					}
				} else {
					idx := max(1, min(8, int(math.Round(fill*8))))
					ch = eighthBlocks[idx]
				}
				for range barW {
					run.WriteRune(ch)
				}
			case r == midRow:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.horizonStyle.Render(horizonGlyph))
			default:
				flushRun(&b, &run, rowSt)
				b.WriteString(emptyGlyph)
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// 3. Reflect: Classic vertical-gradient bars in the upper stage with a shorter,
// dimmed reflection underneath.
func (v *Visualizer) renderReflect(width, height int) string {
	if height < 3 {
		return v.renderClassicLED(width, height)
	}
	reflH := max(1, height/3)
	topH := height - reflH

	cols, barW, gap, padLeft := v.barGeometry(width)
	gapStr := strings.Repeat(" ", gap)
	padStr := strings.Repeat(" ", padLeft)
	emptyGlyph := strings.Repeat(" ", barW)
	baseGlyph := strings.Repeat("▁", barW)
	peakGlyph := strings.Repeat("▁", barW)

	rows := make([]string, height)
	var b, run strings.Builder
	b.Grow(width * 2)
	run.Grow(width)

	// Upper main bars.
	for r := range topH {
		b.Reset()
		run.Reset()
		fromBottom := topH - 1 - r
		// Map row r in [0..topH-1] across the full vertical palette.
		palIdx := r * (height - 1) / max(1, topH-1)
		rowSt := v.palette.rowStyles[palIdx]

		if padLeft > 0 {
			b.WriteString(padStr)
		}
		for c := range cols {
			if c > 0 && gap > 0 {
				flushRun(&b, &run, rowSt)
				b.WriteString(gapStr)
			}
			val, pk := v.bandAt(c, cols)
			h := val * float64(topH)
			fill := h - float64(fromBottom)
			pkRow := int(math.Floor(pk * float64(topH-1)))

			switch {
			case fill >= 1.0:
				for range barW {
					run.WriteRune('█')
				}
			case fill > 0.04:
				idx := max(1, min(8, int(math.Round(fill*8))))
				ch := eighthBlocks[idx]
				for range barW {
					run.WriteRune(ch)
				}
			case pk > 0.08 && pkRow == fromBottom && fromBottom > 0:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.peakStyle.Render(peakGlyph))
			case fromBottom == 0:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.baseStyle.Render(baseGlyph))
			default:
				flushRun(&b, &run, rowSt)
				b.WriteString(emptyGlyph)
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}

	// Lower dimmed reflection.
	for rr := range reflH {
		r := topH + rr
		b.Reset()
		run.Reset()
		palIdx := rr * (height - 1) / max(1, reflH-1)
		rowSt := v.palette.reflStyles[palIdx]

		if padLeft > 0 {
			b.WriteString(padStr)
		}
		for c := range cols {
			if c > 0 && gap > 0 {
				flushRun(&b, &run, rowSt)
				b.WriteString(gapStr)
			}
			val, _ := v.bandAt(c, cols)
			h := val * float64(reflH) * 0.85
			fill := h - float64(rr)

			switch {
			case fill >= 0.75:
				for range barW {
					run.WriteRune('█')
				}
			case fill >= 0.35:
				for range barW {
					run.WriteRune('▀')
				}
			case fill > 0.08:
				for range barW {
					run.WriteRune('▔')
				}
			default:
				flushRun(&b, &run, rowSt)
				b.WriteString(emptyGlyph)
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// brailleGrid draws high-resolution 2x4 dots per terminal character cell.
type brailleGrid struct {
	w, h  int
	cells []rune
}

func (v *Visualizer) getBrailleGrid(w, h int) brailleGrid {
	need := w * h
	if cap(v.brailleBuf) < need {
		v.brailleBuf = make([]rune, need)
	} else {
		v.brailleBuf = v.brailleBuf[:need]
		clear(v.brailleBuf)
	}
	return brailleGrid{w: w, h: h, cells: v.brailleBuf}
}

var brailleBits = [4][2]rune{
	{0x01, 0x08},
	{0x02, 0x10},
	{0x04, 0x20},
	{0x40, 0x80},
}

func (g *brailleGrid) set(px, py int) {
	if px < 0 || py < 0 || px >= g.w*2 || py >= g.h*4 {
		return
	}
	cx, cy := px/2, py/4
	g.cells[cy*g.w+cx] |= brailleBits[py%4][px%2]
}

func (g *brailleGrid) renderRowStyles(styles []lipgloss.Style) string {
	rows := make([]string, g.h)
	var b, run strings.Builder
	b.Grow(g.w * 2)
	run.Grow(g.w)
	for y := range g.h {
		b.Reset()
		run.Reset()
		st := styles[min(y, len(styles)-1)]
		base := y * g.w
		for x := range g.w {
			bits := g.cells[base+x]
			if bits == 0 {
				flushRun(&b, &run, st)
				b.WriteByte(' ')
			} else {
				run.WriteRune(0x2800 | bits)
			}
		}
		flushRun(&b, &run, st)
		rows[y] = b.String()
	}
	return strings.Join(rows, "\n")
}

func (g *brailleGrid) renderUniform(st lipgloss.Style) string {
	rows := make([]string, g.h)
	var b strings.Builder
	b.Grow(g.w)
	for y := range g.h {
		b.Reset()
		base := y * g.w
		for x := range g.w {
			bits := g.cells[base+x]
			if bits == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(0x2800 | bits)
			}
		}
		rows[y] = st.Render(b.String())
	}
	return strings.Join(rows, "\n")
}

// 4. Wave: Braille oscilloscope waveform line (2x4 dots/cell) with rising
// zero-crossing trigger stabilization and vertical amplitude gradient.
func (v *Visualizer) renderWave(stereo [][2]float64, width, height int, playing bool) string {
	g := v.getBrailleGrid(width, height)
	pxW := width * 2
	pxH := height * 4
	midY := pxH / 2

	if !playing || len(stereo) == 0 {
		for x := range pxW {
			g.set(x, midY)
		}
		return g.renderUniform(v.palette.horizonStyle)
	}

	// Find a rising zero-crossing in the first half of the buffer to stabilize the waveform.
	startIdx := 0
	searchLimit := len(stereo) / 2
	for i := 1; i < searchLimit; i++ {
		prev := 0.5 * (stereo[i-1][0] + stereo[i-1][1])
		cur := 0.5 * (stereo[i][0] + stereo[i][1])
		if prev <= 0 && cur > 0 {
			startIdx = i
			break
		}
	}
	avail := len(stereo) - startIdx
	span := min(avail, max(pxW, 512))

	prevY := midY
	for x := range pxW {
		idx := startIdx + (x * span / pxW)
		if idx >= len(stereo) {
			idx = len(stereo) - 1
		}
		mono := 0.5 * (stereo[idx][0] + stereo[idx][1])
		y := midY - int(math.Round(mono*float64(midY-1)*1.6))
		y = max(0, min(pxH-1, y))
		if x == 0 {
			g.set(x, y)
		} else {
			y0, y1 := prevY, y
			if y0 > y1 {
				y0, y1 = y1, y0
			}
			for yy := y0; yy <= y1; yy++ {
				g.set(x, yy)
			}
		}
		prevY = y
	}
	return g.renderRowStyles(v.palette.mirrorStyles)
}

// 5. Braille: High-resolution 2x4 braille dot spectrum bars respecting bar width/gap.
func (v *Visualizer) renderBrailleBars(width, height int, showPeaks bool) string {
	g := v.getBrailleGrid(width, height)
	pxH := height * 4
	cols, barW, gap, padLeft := v.barGeometry(width)
	stride := barW + gap

	for c := range cols {
		val, pk := v.bandAt(c, cols)
		barPx := int(math.Round(val * float64(pxH)))
		xStart := (padLeft + c*stride) * 2
		xEnd := xStart + barW*2
		for py := pxH - barPx; py < pxH; py++ {
			for px := xStart; px < xEnd; px++ {
				g.set(px, py)
			}
		}
		if showPeaks && pk > 0.06 {
			pkY := max(0, min(pxH-1, pxH-1-int(math.Round(pk*float64(pxH-1)))))
			for px := xStart; px < xEnd; px++ {
				g.set(px, pkY)
			}
		} else if barPx == 0 {
			// Subtle baseline dot on bottom sub-row.
			for px := xStart; px < xEnd; px++ {
				g.set(px, pxH-1)
			}
		}
	}
	return g.renderRowStyles(v.palette.rowStyles)
}

// 6. Bars: Full-bleed 1-column eighth-block spectrum wave with vertical gradient.
func (v *Visualizer) renderBars(width, height int) string {
	rows := make([]string, height)
	var b, run strings.Builder
	b.Grow(width * 2)
	run.Grow(width)

	for r := range height {
		b.Reset()
		run.Reset()
		fromBottom := height - 1 - r
		rowSt := v.palette.rowStyles[r]

		for c := range width {
			val, _ := v.bandAt(c, width)
			h := val * float64(height)
			fill := h - float64(fromBottom)
			switch {
			case fill >= 1.0:
				run.WriteRune('█')
			case fill > 0.03:
				idx := max(1, min(8, int(math.Round(fill*8))))
				run.WriteRune(eighthBlocks[idx])
			case fromBottom == 0:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.baseStyle.Render("▁"))
			default:
				flushRun(&b, &run, rowSt)
				b.WriteByte(' ')
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// 7. ClassicPeak: Thin hairline needles with floating peak dots and vertical gradient.
func (v *Visualizer) renderClassicPeak(width, height int) string {
	cols := max(8, (width+1)/2)
	usedW := cols*2 - 1
	padLeft := max(0, (width-usedW)/2)
	padStr := strings.Repeat(" ", padLeft)

	rows := make([]string, height)
	var b, run strings.Builder
	b.Grow(width * 2)
	run.Grow(width)

	for r := range height {
		b.Reset()
		run.Reset()
		fromBottom := height - 1 - r
		level := float64(fromBottom) / float64(max(1, height-1))
		rowSt := v.palette.rowStyles[r]

		if padLeft > 0 {
			b.WriteString(padStr)
		}
		for c := range cols {
			if c > 0 {
				flushRun(&b, &run, rowSt)
				b.WriteByte(' ')
			}
			val, pk := v.bandAt(c, cols)
			pkRow := int(math.Round(pk * float64(height-1)))
			switch {
			case pk > 0.06 && pkRow == fromBottom:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.peakStyle.Render("•"))
			case val >= level && val > 0.03:
				run.WriteRune('│')
			case fromBottom == 0:
				flushRun(&b, &run, rowSt)
				b.WriteString(v.palette.baseStyle.Render("·"))
			default:
				flushRun(&b, &run, rowSt)
				b.WriteByte(' ')
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// 8. Scope: Braille Lissajous XY stereo oscilloscope with vertical gradient.
func (v *Visualizer) renderScope(stereo [][2]float64, width, height int, playing bool) string {
	g := v.getBrailleGrid(width, height)
	pxW := width * 2
	pxH := height * 4
	cx, cy := pxW/2, pxH/2

	if !playing || len(stereo) == 0 {
		g.set(cx, cy)
		return g.renderUniform(v.palette.horizonStyle)
	}

	radiusX := float64(min(pxW/2-2, pxH))
	radiusY := float64(pxH/2 - 1)
	step := max(1, len(stereo)/512)
	for i := 0; i < len(stereo); i += step {
		l, r := stereo[i][0], stereo[i][1]
		x := int(math.Round(float64(cx) + (l-r)*0.8*radiusX))
		y := int(math.Round(float64(cy) - (l+r)*0.8*radiusY))
		g.set(x, y)
	}
	return g.renderRowStyles(v.palette.mirrorStyles)
}

// 9. Matrix: Audio-reactive falling rain characters (single-cell glyphs for exact width).
func (v *Visualizer) renderMatrix(width, height int, playing bool, s Styles) string {
	glyphs := []rune("0123456789ABCDEFabcdef.:*+=")
	if len(v.matrixY) != width {
		v.matrixY = make([]float64, width)
		v.matrixSpd = make([]float64, width)
		for i := range width {
			v.matrixY[i] = float64((i*7 + 3) % max(1, height*2))
			v.matrixSpd[i] = 0.25 + float64((i*13)%10)*0.05
		}
	}
	if playing {
		var avgEnergy float64
		for _, val := range v.smooth {
			avgEnergy += val
		}
		if len(v.smooth) > 0 {
			avgEnergy /= float64(len(v.smooth))
		}
		for c := range width {
			val, _ := v.bandAt(c, width)
			speed := v.matrixSpd[c] * (0.3 + avgEnergy*1.8 + val*1.2)
			v.matrixY[c] += speed
			if int(v.matrixY[c]) > height+4 {
				v.matrixY[c] = -float64((c*5 + v.frame) % 4)
			}
		}
	}

	headSt := lipgloss.NewStyle().Foreground(s.BrightFG).Bold(true)
	trailSt := lipgloss.NewStyle().Foreground(s.Accent)
	dimSt := lipgloss.NewStyle().Foreground(s.Muted)

	rows := make([]string, height)
	var b strings.Builder
	for r := range height {
		b.Reset()
		for c := range width {
			head := int(v.matrixY[c])
			d := head - r
			g := glyphs[(c*17+r*31+v.frame/3)%len(glyphs)]
			switch {
			case d == 0:
				b.WriteString(headSt.Render(string(g)))
			case d > 0 && d <= 2:
				b.WriteString(trailSt.Render(string(g)))
			case d > 2 && d <= 4:
				b.WriteString(dimSt.Render(string(g)))
			default:
				b.WriteByte(' ')
			}
		}
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// 10. Omarchy: Refined dithered field with centered Omarchy/cliplay emblem and vertical gradient.
func (v *Visualizer) renderOmarchy(width, height int, playing bool, s Styles) string {
	shades := []rune{' ', '·', '░', '▒', '▓', '█'}
	var bass float64
	nBass := min(6, len(v.smooth))
	for i := range nBass {
		bass += v.smooth[i]
	}
	if nBass > 0 {
		bass /= float64(nBass)
	}

	badge := " ◆ OMARCHY · CLIPLAY ◆ "
	badgeLen := len([]rune(badge))
	if badgeLen > width-2 {
		badge = " CLIPLAY "
		badgeLen = len([]rune(badge))
	}
	midR := height / 2
	badgeStart := max(0, (width-badgeLen)/2)
	badgeEnd := badgeStart + badgeLen

	badgeSt := lipgloss.NewStyle().Foreground(s.BG).Background(s.Accent).Bold(true)
	if bass > 0.68 {
		badgeSt = lipgloss.NewStyle().Foreground(s.BG).Background(s.Peak).Bold(true)
	}

	rows := make([]string, height)
	var b, run strings.Builder
	for r := range height {
		b.Reset()
		run.Reset()
		rowSt := v.palette.rowStyles[r]
		for c := range width {
			if r == midR && c >= badgeStart && c < badgeEnd {
				if c == badgeStart {
					flushRun(&b, &run, rowSt)
					b.WriteString(badgeSt.Render(badge))
				}
				continue
			}
			val, _ := v.bandAt(c, width)
			dx := float64(c-width/2) / float64(max(1, width/2))
			dy := float64(r-midR) / float64(max(1, height/2))
			dist := math.Sqrt(dx*dx + dy*dy)
			wave := 0.5 + 0.5*math.Sin(dist*7.0-float64(v.frame)*0.20)
			energy := val*0.72 + bass*0.42*wave
			if !playing {
				energy = 0.14 * wave
			}
			dither := float64(((c&1)<<1)|(r&1)) * 0.08
			idx := int(math.Floor((energy + dither) * float64(len(shades)-1)))
			idx = max(0, min(len(shades)-1, idx))
			if idx == 0 {
				flushRun(&b, &run, rowSt)
				b.WriteByte(' ')
			} else {
				run.WriteRune(shades[idx])
			}
		}
		flushRun(&b, &run, rowSt)
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}
