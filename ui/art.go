package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/dhowden/tag"
	"golang.org/x/sys/unix"

	"github.com/sumit/cliplay/theme"
)

// ArtProtocol selects how album art is rendered in the terminal.
type ArtProtocol int

const (
	ArtNone ArtProtocol = iota
	ArtHalfBlock
	ArtKitty
)

// DetectArtProtocol resolves the active album art protocol from config mode
// ("auto", "kitty", "blocks", "off") and terminal environment variables.
func DetectArtProtocol(mode string) ArtProtocol {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "off", "none", "false":
		return ArtNone
	case "kitty":
		return ArtKitty
	case "blocks", "halfblock":
		return ArtHalfBlock
	}

	term := strings.ToLower(os.Getenv("TERM"))
	if term == "dumb" || term == "linux" {
		return ArtNone
	}
	termProg := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	if os.Getenv("KITTY_WINDOW_ID") != "" ||
		strings.Contains(term, "kitty") ||
		os.Getenv("GHOSTTY_RESOURCES_DIR") != "" ||
		termProg == "ghostty" ||
		strings.Contains(term, "ghostty") ||
		os.Getenv("WEZTERM_EXECUTABLE") != "" ||
		termProg == "wezterm" {
		return ArtKitty
	}
	return ArtHalfBlock
}

// DetectCellAspect queries the terminal via TIOCGWINSZ for pixel dimensions and returns
// cellHeight / cellWidth (typically ~2.0). Falls back to 2.0 (1:2 ratio) if unavailable.
func DetectCellAspect() float64 {
	for _, f := range []*os.File{os.Stdout, os.Stdin} {
		if f == nil {
			continue
		}
		ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
		if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 || ws.Ypixel == 0 {
			continue
		}
		cellW := float64(ws.Xpixel) / float64(ws.Col)
		cellH := float64(ws.Ypixel) / float64(ws.Row)
		if cellW > 0 && cellH > 0 {
			aspect := cellH / cellW
			if aspect >= 1.2 && aspect <= 3.0 {
				return aspect
			}
		}
	}
	return 2.0
}

var coverFilenames = []string{
	"cover.jpg", "cover.jpeg", "cover.png",
	"folder.jpg", "folder.jpeg", "folder.png",
	"front.jpg", "front.jpeg", "front.png",
	"Cover.jpg", "Cover.png", "Folder.jpg",
}

// ExtractCoverArt reads embedded album artwork from trackPath (via ID3/FLAC/MP4 tags),
// falling back to common sibling cover image files in the track's directory.
func ExtractCoverArt(trackPath string) (image.Image, bool) {
	if trackPath == "" {
		return nil, false
	}
	if f, err := os.Open(trackPath); err == nil {
		m, err := tag.ReadFrom(f)
		_ = f.Close()
		if err == nil && m != nil {
			if pic := m.Picture(); pic != nil && len(pic.Data) > 0 {
				if img, _, err := image.Decode(bytes.NewReader(pic.Data)); err == nil {
					return img, true
				}
			}
		}
	}

	dir := filepath.Dir(trackPath)
	for _, name := range coverFilenames {
		p := filepath.Join(dir, name)
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		img, _, err := image.Decode(f)
		_ = f.Close()
		if err == nil {
			return img, true
		}
	}
	return nil, false
}

// trimUniformBorders removes uniform near-black or near-white letterbox borders
// up to 15% from each edge, preserving at least 32x32 pixels.
func trimUniformBorders(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 48 || h < 48 {
		return img
	}
	maxTrimX := w * 15 / 100
	maxTrimY := h * 15 / 100

	isUniformBorderLine := func(horizontal bool, pos int) bool {
		var sumL, sumL2 float64
		var n int
		if horizontal {
			step := max(1, w/32)
			for x := b.Min.X; x < b.Max.X; x += step {
				r, g, bl, _ := img.At(x, pos).RGBA()
				l := (0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8))
				sumL += l
				sumL2 += l * l
				n++
			}
		} else {
			step := max(1, h/32)
			for y := b.Min.Y; y < b.Max.Y; y += step {
				r, g, bl, _ := img.At(pos, y).RGBA()
				l := (0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8))
				sumL += l
				sumL2 += l * l
				n++
			}
		}
		if n == 0 {
			return false
		}
		mean := sumL / float64(n)
		variance := max(0, sumL2/float64(n)-mean*mean)
		stdDev := math.Sqrt(variance)
		return stdDev < 10.0 && (mean < 22.0 || mean > 233.0)
	}

	top := b.Min.Y
	for top-b.Min.Y < maxTrimY && isUniformBorderLine(true, top) {
		top++
	}
	bottom := b.Max.Y - 1
	for (b.Max.Y-1)-bottom < maxTrimY && isUniformBorderLine(true, bottom) {
		bottom--
	}
	left := b.Min.X
	for left-b.Min.X < maxTrimX && isUniformBorderLine(false, left) {
		left++
	}
	right := b.Max.X - 1
	for (b.Max.X-1)-right < maxTrimX && isUniformBorderLine(false, right) {
		right--
	}

	newW := right - left + 1
	newH := bottom - top + 1
	if newW < 32 || newH < 32 || (left == b.Min.X && top == b.Min.Y && right == b.Max.X-1 && bottom == b.Max.Y-1) {
		return img
	}
	cropped := image.NewRGBA(image.Rect(0, 0, newW, newH))
	for y := range newH {
		for x := range newW {
			cropped.Set(x, y, img.At(left+x, top+y))
		}
	}
	return cropped
}

// softenForTheme slightly lowers saturation and contrast so cover art blends with the TUI theme.
func softenForTheme(rgba *image.RGBA) {
	b := rgba.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := rgba.RGBAAt(x, y)
			r, g, bl := float64(c.R), float64(c.G), float64(c.B)
			luma := 0.299*r + 0.587*g + 0.114*bl
			// 12% desaturation toward luma.
			r = r + (luma-r)*0.12
			g = g + (luma-g)*0.12
			bl = bl + (luma-bl)*0.12
			// 8% contrast softening toward mid-tone.
			r = 128 + (r-128)*0.92
			g = 128 + (g-128)*0.92
			bl = 128 + (bl-128)*0.92
			rgba.SetRGBA(x, y, color.RGBA{
				R: clampU8(r),
				G: clampU8(g),
				B: clampU8(bl),
				A: c.A,
			})
		}
	}
}

// applyRoundedCorners applies an anti-aliased rounded-corner alpha mask to rgba.
// When blendBG is non-nil (for half-block rendering), transparent pixels blend into blendBG.
func applyRoundedCorners(rgba *image.RGBA, radius float64, blendBG *color.RGBA) {
	b := rgba.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	if radius <= 0.5 || w < 4 || h < 4 {
		return
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		fy := float64(y-b.Min.Y) + 0.5
		for x := b.Min.X; x < b.Max.X; x++ {
			fx := float64(x-b.Min.X) + 0.5
			var cx, cy float64
			inCorner := false
			switch {
			case fx < radius && fy < radius:
				cx, cy, inCorner = radius, radius, true
			case fx > w-radius && fy < radius:
				cx, cy, inCorner = w-radius, radius, true
			case fx < radius && fy > h-radius:
				cx, cy, inCorner = radius, h-radius, true
			case fx > w-radius && fy > h-radius:
				cx, cy, inCorner = w-radius, h-radius, true
			}
			if !inCorner {
				continue
			}
			dist := math.Hypot(fx-cx, fy-cy)
			if dist <= radius-0.5 {
				continue
			}
			alpha := max(0.0, min(1.0, radius+0.5-dist))
			c := rgba.RGBAAt(x, y)
			if blendBG != nil {
				rgba.SetRGBA(x, y, color.RGBA{
					R: clampU8(float64(c.R)*alpha + float64(blendBG.R)*(1-alpha)),
					G: clampU8(float64(c.G)*alpha + float64(blendBG.G)*(1-alpha)),
					B: clampU8(float64(c.B)*alpha + float64(blendBG.B)*(1-alpha)),
					A: 255,
				})
			} else {
				rgba.SetRGBA(x, y, color.RGBA{
					R: c.R,
					G: c.G,
					B: c.B,
					A: clampU8(float64(c.A) * alpha),
				})
			}
		}
	}
}

func clampU8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// ExtractDominantColor computes a vibrant dominant color from img using a 12-bucket
// hue histogram weighted by saturation, ignoring near-black/near-white/gray pixels.
func ExtractDominantColor(img image.Image) (color.RGBA, bool) {
	if img == nil {
		return color.RGBA{}, false
	}
	small := resizeArea(img, 32, 32)
	var (
		weights [12]float64
		sumR    [12]float64
		sumG    [12]float64
		sumB    [12]float64
	)
	for y := range 32 {
		for x := range 32 {
			c := small.RGBAAt(x, y)
			rf, gf, bf := float64(c.R)/255.0, float64(c.G)/255.0, float64(c.B)/255.0
			luma := 0.299*rf + 0.587*gf + 0.114*bf
			if luma < 0.12 || luma > 0.90 {
				continue
			}
			mx := max(rf, max(gf, bf))
			mn := min(rf, min(gf, bf))
			delta := mx - mn
			if mx == 0 {
				continue
			}
			sat := delta / mx
			if sat < 0.18 {
				continue
			}
			var hue float64
			switch mx {
			case rf:
				hue = math.Mod((gf-bf)/delta, 6)
			case gf:
				hue = (bf-rf)/delta + 2
			default:
				hue = (rf-gf)/delta + 4
			}
			hue *= 60
			if hue < 0 {
				hue += 360
			}
			bucket := int(hue/30.0) % 12
			w := sat * sat * (0.5 + 0.5*math.Sin(luma*math.Pi))
			weights[bucket] += w
			sumR[bucket] += float64(c.R) * w
			sumG[bucket] += float64(c.G) * w
			sumB[bucket] += float64(c.B) * w
		}
	}

	best := -1
	bestW := 0.0
	for i, w := range weights {
		if w > bestW {
			bestW = w
			best = i
		}
	}
	if best < 0 || bestW < 0.5 {
		return color.RGBA{}, false
	}
	return color.RGBA{
		R: clampU8(sumR[best] / bestW),
		G: clampU8(sumG[best] / bestW),
		B: clampU8(sumB[best] / bestW),
		A: 255,
	}, true
}

// BlendCoverAccent blends a cover's dominant color with the active theme's Accent
// and enforces readable contrast against Theme.BG.
func BlendCoverAccent(dom color.RGBA, th theme.Theme) color.Color {
	cDom := rgb{float64(dom.R), float64(dom.G), float64(dom.B)}
	cTheme := parseHexRGB(th.Accent)
	cBright := parseHexRGB(th.BrightFG)
	cFG := parseHexRGB(th.FG)

	blended := mixRGB(cTheme, cDom, 0.55)
	luma := (0.299*blended.r + 0.587*blended.g + 0.114*blended.b) / 255.0

	if th.Mode == "light" {
		if luma > 0.55 {
			blended = mixRGB(blended, cFG, 0.45)
		}
	} else {
		if luma < 0.34 {
			blended = mixRGB(blended, cBright, 0.38)
		}
	}
	return rgbToColor(blended)
}

// resizeArea downsamples img to dstW x dstH using box-area averaging for crisp thumbnails.
func resizeArea(img image.Image, dstW, dstH int) *image.RGBA {
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	srcB := img.Bounds()
	srcW := srcB.Dx()
	srcH := srcB.Dy()
	if srcW <= 0 || srcH <= 0 {
		return dst
	}

	for y := range dstH {
		sy0 := srcB.Min.Y + y*srcH/dstH
		sy1 := srcB.Min.Y + (y+1)*srcH/dstH
		if sy1 <= sy0 {
			sy1 = min(srcB.Max.Y, sy0+1)
		}
		for x := range dstW {
			sx0 := srcB.Min.X + x*srcW/dstW
			sx1 := srcB.Min.X + (x+1)*srcW/dstW
			if sx1 <= sx0 {
				sx1 = min(srcB.Max.X, sx0+1)
			}
			var rSum, gSum, bSum, count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					r, g, b, _ := img.At(sx, sy).RGBA()
					rSum += uint64(r >> 8)
					gSum += uint64(g >> 8)
					bSum += uint64(b >> 8)
					count++
				}
			}
			if count == 0 {
				count = 1
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(rSum / count),
				G: uint8(gSum / count),
				B: uint8(bSum / count),
				A: 255,
			})
		}
	}
	return dst
}

// RenderHalfBlock renders img into cols x rows terminal cells using upper half-blocks (▀)
// with 24-bit RGB foreground (top pixel) and background (bottom pixel).
func RenderHalfBlock(img image.Image, cols, rows int) string {
	return renderHalfBlockStyled(img, cols, rows, false, "")
}

func renderHalfBlockStyled(img image.Image, cols, rows int, effects bool, bgHex string) string {
	if img == nil || cols < 1 || rows < 1 {
		return ""
	}
	src := img
	if effects {
		src = trimUniformBorders(src)
	}
	scaled := resizeArea(src, cols, rows*2)
	if effects {
		softenForTheme(scaled)
		bgRGB := parseHexRGB(bgHex)
		bg := color.RGBA{R: clampU8(bgRGB.r), G: clampU8(bgRGB.g), B: clampU8(bgRGB.b), A: 255}
		radius := max(1.2, float64(min(cols, rows*2))*0.10)
		applyRoundedCorners(scaled, radius, &bg)
	}
	lines := make([]string, rows)
	var b strings.Builder
	for r := range rows {
		b.Reset()
		topY := r * 2
		botY := topY + 1
		for c := range cols {
			tc := scaled.RGBAAt(c, topY)
			bc := scaled.RGBAAt(c, botY)
			st := lipgloss.NewStyle().
				Foreground(lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", tc.R, tc.G, tc.B))).
				Background(lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", bc.R, bc.G, bc.B)))
			b.WriteString(st.Render("▀"))
		}
		lines[r] = b.String()
	}
	return strings.Join(lines, "\n")
}

// Kitty Unicode placeholder diacritics for row/column indices 0..31.
var kittyDiacritics = [32]rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
}

const kittyPlaceholder rune = 0x10EEEE

// BuildKittyArt encodes img as a PNG transmitted via Kitty graphics protocol (with U=1
// Unicode placeholders) and returns (transmitEscapeSeq, placeholderGrid).
func BuildKittyArt(img image.Image, imageID uint32, cols, rows int) (string, string) {
	pngBytes := encodeKittyPNG(img, cols, rows, false)
	if len(pngBytes) == 0 {
		return "", ""
	}
	return buildKittyFromPNG(pngBytes, imageID, cols, rows)
}

func encodeKittyPNG(img image.Image, cols, rows int, effects bool) []byte {
	if img == nil || cols < 1 || rows < 1 {
		return nil
	}
	src := img
	if effects {
		src = trimUniformBorders(src)
	}
	pxW := max(32, min(320, cols*16))
	pxH := max(32, min(320, rows*32))
	scaled := resizeArea(src, pxW, pxH)
	if effects {
		softenForTheme(scaled)
		radius := max(4.0, float64(min(pxW, pxH))*0.07)
		applyRoundedCorners(scaled, radius, nil)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, scaled); err != nil {
		return nil
	}
	return pngBuf.Bytes()
}

func buildKittyFromPNG(pngBytes []byte, imageID uint32, cols, rows int) (string, string) {
	cols = min(cols, len(kittyDiacritics))
	rows = min(rows, len(kittyDiacritics))
	encoded := base64.StdEncoding.EncodeToString(pngBytes)

	const chunkSize = 4096
	var tx strings.Builder
	for i := 0; i < len(encoded); i += chunkSize {
		end := min(len(encoded), i+chunkSize)
		more := 0
		if end < len(encoded) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&tx, "\x1b_Ga=T,U=1,f=100,i=%d,c=%d,r=%d,q=2,m=%d;%s\x1b\\",
				imageID, cols, rows, more, encoded[i:end])
		} else {
			fmt.Fprintf(&tx, "\x1b_Gm=%d;%s\x1b\\", more, encoded[i:end])
		}
	}

	idColor := lipgloss.Color(fmt.Sprintf("#%02x%02x%02x",
		(imageID>>16)&0xff, (imageID>>8)&0xff, imageID&0xff))
	st := lipgloss.NewStyle().Foreground(idColor)

	lines := make([]string, rows)
	var line strings.Builder
	for r := range rows {
		line.Reset()
		rowDia := kittyDiacritics[r]
		for c := range cols {
			line.WriteRune(kittyPlaceholder)
			line.WriteRune(rowDia)
			line.WriteRune(kittyDiacritics[c])
		}
		lines[r] = st.Render(line.String())
	}
	return tx.String(), strings.Join(lines, "\n")
}

// KittyDeleteSeq returns the Kitty graphics APC sequence to delete imageID.
func KittyDeleteSeq(imageID uint32) string {
	if imageID == 0 {
		return ""
	}
	return fmt.Sprintf("\x1b_Ga=d,d=i,i=%d,q=2\x1b\\", imageID)
}

// RenderArtPlaceholder draws a dim rounded box with a centered music glyph so
// the Now Playing layout never shifts when a track has no embedded/folder cover.
func RenderArtPlaceholder(cols, rows int, glyph string, s Styles) string {
	if cols < 4 || rows < 3 {
		return ""
	}
	innerW := cols - 2
	innerH := rows - 2
	if glyph == "" {
		glyph = "♫"
	}
	content := lipgloss.Place(innerW, innerH, lipgloss.Center, lipgloss.Center, s.Subtle.Render(glyph))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Dim).
		Width(cols).
		Render(content)
}

func artCacheDir() string {
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "cliplay", "art")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cache", "cliplay", "art")
}

type memArtEntry struct {
	pngBytes []byte // for Kitty
	blocks   string // for HalfBlock
}

// ArtCache caches decoded cover art, preprocessed thumbnails (in-memory + disk),
// dominant cover color, and Kitty placement IDs to eliminate per-frame work and ghosting.
type ArtCache struct {
	protocol   ArtProtocol
	effects    bool
	cellAspect float64
	cacheDir   string

	trackPath string
	fileSig   string
	img       image.Image
	imgAspect float64
	hasImg    bool
	domColor  color.RGBA
	hasDom    bool

	cols           int
	rows           int
	bgHex          string
	rendered       string
	kittyID        uint32
	nextID         uint32
	pendingCleanup string

	memCache map[string]memArtEntry
}

// NewArtCache creates an ArtCache using the protocol resolved from mode and art effects toggle.
func NewArtCache(mode string, effects bool) *ArtCache {
	return &ArtCache{
		protocol:   DetectArtProtocol(mode),
		effects:    effects,
		cellAspect: DetectCellAspect(),
		cacheDir:   artCacheDir(),
		nextID:     1,
		memCache:   make(map[string]memArtEntry),
	}
}

// Protocol returns the active resolved ArtProtocol.
func (a *ArtCache) Protocol() ArtProtocol {
	return a.protocol
}

// CellAspect returns the detected terminal cellHeight/cellWidth ratio.
func (a *ArtCache) CellAspect() float64 {
	if a == nil || a.cellAspect <= 0 {
		return 2.0
	}
	return a.cellAspect
}

// RefreshCellAspect re-queries TIOCGWINSZ (e.g. on terminal resize).
func (a *ArtCache) RefreshCellAspect() {
	if a != nil {
		a.cellAspect = DetectCellAspect()
	}
}

// ImageAspect returns the loaded cover's width/height ratio (1.0 when square or absent).
func (a *ArtCache) ImageAspect() float64 {
	if a == nil || !a.hasImg || a.imgAspect <= 0 {
		return 1.0
	}
	return a.imgAspect
}

// DominantColor returns the extracted dominant RGB color from the active cover, if any.
func (a *ArtCache) DominantColor() (color.RGBA, bool) {
	if a == nil || !a.hasDom {
		return color.RGBA{}, false
	}
	return a.domColor, true
}

// LoadTrack loads cover art for trackPath, queuing any Kitty delete sequence
// for the previous track's placement.
func (a *ArtCache) LoadTrack(trackPath string) string {
	if trackPath == a.trackPath {
		return ""
	}
	cleanup := a.Cleanup()
	if cleanup != "" {
		a.pendingCleanup += cleanup
	}
	a.trackPath = trackPath
	a.fileSig = fileSignature(trackPath)
	a.cols = 0
	a.rows = 0
	a.rendered = ""
	a.hasDom = false
	if a.protocol == ArtNone || trackPath == "" {
		a.img = nil
		a.hasImg = false
		a.imgAspect = 1.0
		return cleanup
	}
	img, ok := ExtractCoverArt(trackPath)
	a.img = img
	a.hasImg = ok
	if ok && img != nil {
		trimmed := img
		if a.effects {
			trimmed = trimUniformBorders(img)
		}
		b := trimmed.Bounds()
		if b.Dy() > 0 {
			a.imgAspect = max(0.65, min(1.5, float64(b.Dx())/float64(b.Dy())))
		} else {
			a.imgAspect = 1.0
		}
		a.domColor, a.hasDom = ExtractDominantColor(trimmed)
	} else {
		a.imgAspect = 1.0
	}
	return cleanup
}

// HasArt reports whether the currently loaded track has cover art ready to display.
func (a *ArtCache) HasArt() bool {
	return a != nil && a.protocol != ArtNone && a.hasImg
}

// InvalidatePlacement forces re-transmission on the next Render call (e.g. after returning from an overlay).
func (a *ArtCache) InvalidatePlacement() string {
	if a == nil {
		return ""
	}
	seq := a.Cleanup()
	if seq != "" {
		a.pendingCleanup += seq
	}
	a.cols = 0
	a.rows = 0
	a.rendered = ""
	return seq
}

// DrainCleanup returns and clears any queued Kitty delete escape sequences.
func (a *ArtCache) DrainCleanup() string {
	if a == nil || a.pendingCleanup == "" {
		return ""
	}
	seq := a.pendingCleanup
	a.pendingCleanup = ""
	return seq
}

// Render returns the cached cols x rows art view and an optional one-time Kitty
// transmit escape sequence (non-empty only when Kitty protocol needs to upload).
func (a *ArtCache) Render(cols, rows int, bgHex string) (view string, transmitSeq string) {
	if !a.HasArt() || cols < 2 || rows < 2 {
		return "", ""
	}
	if a.cols == cols && a.rows == rows && a.bgHex == bgHex && a.rendered != "" {
		return a.rendered, ""
	}
	a.cols = cols
	a.rows = rows
	a.bgHex = bgHex

	cacheKey := a.makeCacheKey(cols, rows, bgHex)
	if len(a.memCache) > 32 {
		clear(a.memCache)
	}

	switch a.protocol {
	case ArtKitty:
		prefix := a.Cleanup()
		var pngBytes []byte
		if entry, ok := a.memCache[cacheKey]; ok && len(entry.pngBytes) > 0 {
			pngBytes = entry.pngBytes
		} else if diskBytes, ok := a.readDiskCache(cacheKey + ".png"); ok {
			pngBytes = diskBytes
			a.memCache[cacheKey] = memArtEntry{pngBytes: pngBytes}
		} else {
			pngBytes = encodeKittyPNG(a.img, cols, rows, a.effects)
			if len(pngBytes) > 0 {
				a.memCache[cacheKey] = memArtEntry{pngBytes: pngBytes}
				a.writeDiskCache(cacheKey+".png", pngBytes)
			}
		}
		if len(pngBytes) == 0 {
			return "", prefix
		}
		a.kittyID = a.nextID
		a.nextID++
		if a.nextID > 0x00ffff {
			a.nextID = 1
		}
		tx, grid := buildKittyFromPNG(pngBytes, a.kittyID, cols, rows)
		a.rendered = grid
		return grid, prefix + tx

	case ArtHalfBlock:
		if entry, ok := a.memCache[cacheKey]; ok && entry.blocks != "" {
			a.rendered = entry.blocks
			return a.rendered, ""
		}
		if diskBytes, ok := a.readDiskCache(cacheKey + ".txt"); ok {
			a.rendered = string(diskBytes)
			a.memCache[cacheKey] = memArtEntry{blocks: a.rendered}
			return a.rendered, ""
		}
		a.rendered = renderHalfBlockStyled(a.img, cols, rows, a.effects, bgHex)
		a.memCache[cacheKey] = memArtEntry{blocks: a.rendered}
		a.writeDiskCache(cacheKey+".txt", []byte(a.rendered))
		return a.rendered, ""
	default:
		return "", ""
	}
}

// Cleanup returns any Kitty delete sequence needed to clear the current image placement.
func (a *ArtCache) Cleanup() string {
	if a != nil && a.protocol == ArtKitty && a.kittyID != 0 {
		seq := KittyDeleteSeq(a.kittyID)
		a.kittyID = 0
		return seq
	}
	return ""
}

func fileSignature(path string) string {
	if path == "" {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil {
		return path
	}
	return fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
}

func (a *ArtCache) makeCacheKey(cols, rows int, bgHex string) string {
	raw := fmt.Sprintf("v2|%s|%d|%d|%d|%t|%s", a.fileSig, cols, rows, a.protocol, a.effects, bgHex)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:12])
}

func (a *ArtCache) readDiskCache(name string) ([]byte, bool) {
	if a.cacheDir == "" {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(a.cacheDir, name))
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func (a *ArtCache) writeDiskCache(name string, data []byte) {
	if a.cacheDir == "" || len(data) == 0 {
		return
	}
	_ = os.MkdirAll(a.cacheDir, 0o755)
	_ = os.WriteFile(filepath.Join(a.cacheDir, name), data, 0o644)
}
