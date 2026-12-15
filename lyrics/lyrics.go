package lyrics

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/dhowden/tag"
)

// Word represents a single timed word or syllable segment in an enhanced LRC line.
type Word struct {
	Time time.Duration
	Text string
}

// Line represents a single lyric line, optionally synced to a timestamp.
type Line struct {
	Time      time.Duration
	Text      string
	Words     []Word // optional enhanced LRC (<mm:ss.xx>) word timings
	GapBefore bool   // true if an empty line preceded this line in the source
}

// Sheet holds parsed lyrics for a track.
type Sheet struct {
	Source string // e.g. "embedded", ".lrc", or "LRCLIB"
	Synced bool
	Lines  []Line
}

var lrcTagRe = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
var lrcOffsetRe = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d+)\s*\]$`)
var elrcWordRe = regexp.MustCompile(`<(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?>`)
var elrcVoiceRe = regexp.MustCompile(`(?i)^(?:v\d+|bg)\s*:\s*`)
var multiSpaceRe = regexp.MustCompile(`\s{2,}`)

func parseLRCTimestamp(minStr, secStr, fracStr string) time.Duration {
	mins, _ := strconv.Atoi(minStr)
	secs, _ := strconv.Atoi(secStr)
	var ms int
	if fracStr != "" {
		switch len(fracStr) {
		case 1:
			ms, _ = strconv.Atoi(fracStr)
			ms *= 100
		case 2:
			ms, _ = strconv.Atoi(fracStr)
			ms *= 10
		default:
			ms, _ = strconv.Atoi(fracStr[:3])
		}
	}
	return time.Duration(mins)*time.Minute +
		time.Duration(secs)*time.Second +
		time.Duration(ms)*time.Millisecond
}

// parseEnhancedWords extracts <mm:ss.xx> word/syllable timings from rawBody.
// Returns nil if the line does not contain enhanced word timestamps.
func parseEnhancedWords(rawBody string, lineTS time.Duration) []Word {
	body := strings.TrimSpace(rawBody)
	body = elrcVoiceRe.ReplaceAllString(body, "")
	matches := elrcWordRe.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return nil
	}

	var words []Word
	appendSeg := func(ts time.Duration, rawSeg string) {
		seg := multiSpaceRe.ReplaceAllString(rawSeg, " ")
		if len(words) == 0 {
			seg = strings.TrimLeft(seg, " \t")
		}
		if seg == "" {
			return
		}
		words = append(words, Word{Time: ts, Text: seg})
	}

	// Text before the first <...> tag inherits the line's timestamp.
	if matches[0][0] > 0 {
		appendSeg(lineTS, body[:matches[0][0]])
	}

	for i, m := range matches {
		frac := ""
		if m[6] >= 0 && m[7] > m[6] {
			frac = body[m[6]:m[7]]
		}
		ts := parseLRCTimestamp(body[m[2]:m[3]], body[m[4]:m[5]], frac)
		segStart := m[1]
		segEnd := len(body)
		if i+1 < len(matches) {
			segEnd = matches[i+1][0]
		}
		appendSeg(ts, body[segStart:segEnd])
	}

	// Trim trailing whitespace on the last word.
	for len(words) > 0 {
		last := strings.TrimRight(words[len(words)-1].Text, " \t")
		if last == "" {
			words = words[:len(words)-1]
			continue
		}
		words[len(words)-1].Text = last
		break
	}
	if len(words) == 0 {
		return nil
	}
	return words
}

func cleanLyricText(s string) string {
	s = elrcWordRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	s = elrcVoiceRe.ReplaceAllString(s, "")
	s = multiSpaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// Lookup finds offline lyrics for trackPath in priority order:
// 1. Embedded synced tags (ID3v2 SYLT or LRC-formatted USLT/LYRICS)
// 2. Sidecar .lrc file next to the audio file (preferred over unsynced embedded tags if synced)
// 3. Embedded unsynced tags (USLT / LYRICS / UNSYNCEDLYRICS)
func Lookup(trackPath string) (Sheet, bool) {
	if trackPath == "" {
		return Sheet{}, false
	}

	var fallback Sheet
	hasFallback := false

	// 1. Embedded tags
	if sheet, ok := lookupEmbedded(trackPath); ok {
		if sheet.Synced {
			return sheet, true
		}
		fallback = sheet
		hasFallback = true
	}

	// 2. Sidecar .lrc file next to the audio file
	ext := filepath.Ext(trackPath)
	lrcPath := strings.TrimSuffix(trackPath, ext) + ".lrc"
	if data, err := os.ReadFile(lrcPath); err == nil {
		if sheet := Parse(string(data), ".lrc"); len(sheet.Lines) > 0 {
			if sheet.Synced || !hasFallback {
				return sheet, true
			}
		}
	}

	if hasFallback {
		return fallback, true
	}
	return Sheet{}, false
}

func lookupEmbedded(trackPath string) (Sheet, bool) {
	// Check ID3v2 SYLT synchronized lyrics frames first for MP3 files.
	if strings.EqualFold(filepath.Ext(trackPath), ".mp3") {
		if sheet, ok := extractID3SYLT(trackPath); ok {
			return sheet, true
		}
	}

	f, err := os.Open(trackPath)
	if err != nil {
		return Sheet{}, false
	}
	defer f.Close()

	m, err := tag.ReadFrom(f)
	if err != nil || m == nil {
		return Sheet{}, false
	}

	if raw := strings.TrimSpace(m.Lyrics()); raw != "" {
		if sheet := Parse(raw, "embedded"); len(sheet.Lines) > 0 {
			return sheet, true
		}
	}

	// Check raw tag map for FLAC/Vorbis/ID3 variants (LYRICS, UNSYNCEDLYRICS, USLT).
	rawMap := m.Raw()
	for _, key := range []string{"LYRICS", "UNSYNCEDLYRICS", "USLT", "lyrics", "unsyncedlyrics"} {
		if v, exists := rawMap[key]; exists {
			if s := extractRawTagString(v); s != "" {
				if sheet := Parse(s, "embedded"); len(sheet.Lines) > 0 {
					return sheet, true
				}
			}
		}
	}
	for k, v := range rawMap {
		lk := strings.ToLower(k)
		if lk == "lyrics" || lk == "unsyncedlyrics" || lk == "uslt" || strings.HasPrefix(lk, "lyrics:") {
			if s := extractRawTagString(v); s != "" {
				if sheet := Parse(s, "embedded"); len(sheet.Lines) > 0 {
					return sheet, true
				}
			}
		}
	}
	return Sheet{}, false
}

func extractRawTagString(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case *tag.Comm:
		if val != nil {
			return strings.TrimSpace(val.Text)
		}
	}
	return ""
}

// extractID3SYLT parses ID3v2.3/v2.4 SYLT (synchronized lyrics) binary frames in MP3 files.
func extractID3SYLT(path string) (Sheet, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Sheet{}, false
	}
	defer f.Close()

	var hdr [10]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return Sheet{}, false
	}
	if string(hdr[0:3]) != "ID3" {
		return Sheet{}, false
	}
	ver := hdr[3]
	if ver != 3 && ver != 4 {
		return Sheet{}, false
	}
	tagSize := int((uint32(hdr[6]&0x7f) << 21) |
		(uint32(hdr[7]&0x7f) << 14) |
		(uint32(hdr[8]&0x7f) << 7) |
		uint32(hdr[9]&0x7f))
	if tagSize <= 0 || tagSize > 4*1024*1024 {
		return Sheet{}, false
	}
	buf := make([]byte, tagSize)
	if _, err := io.ReadFull(f, buf); err != nil {
		return Sheet{}, false
	}

	pos := 0
	for pos+10 <= len(buf) {
		frameID := string(buf[pos : pos+4])
		if frameID[0] == 0 {
			break
		}
		var frameSize int
		if ver == 4 {
			frameSize = int((uint32(buf[pos+4]&0x7f) << 21) |
				(uint32(buf[pos+5]&0x7f) << 14) |
				(uint32(buf[pos+6]&0x7f) << 7) |
				uint32(buf[pos+7]&0x7f))
		} else {
			frameSize = int(binary.BigEndian.Uint32(buf[pos+4 : pos+8]))
		}
		pos += 10
		if frameSize <= 0 || pos+frameSize > len(buf) {
			break
		}
		if frameID == "SYLT" {
			if sheet, ok := parseSYLTFrame(buf[pos : pos+frameSize]); ok {
				return sheet, true
			}
		}
		pos += frameSize
	}
	return Sheet{}, false
}

func parseSYLTFrame(data []byte) (Sheet, bool) {
	// Format: encoding(1) + lang(3) + timestampFormat(1) + contentType(1) + desc(null-terminated) + entries
	if len(data) < 8 {
		return Sheet{}, false
	}
	enc := data[0]
	tsFormat := data[4] // 2 = milliseconds
	if tsFormat != 2 {
		return Sheet{}, false
	}
	wide := enc == 1 || enc == 2
	idx := 6
	// Skip content descriptor.
	idx = skipNullTerm(data, idx, wide)
	if idx < 0 || idx >= len(data) {
		return Sheet{}, false
	}

	var lines []Line
	for idx < len(data) {
		textEnd := findNullTerm(data, idx, wide)
		if textEnd < 0 {
			break
		}
		rawText := decodeID3Text(data[idx:textEnd], enc)
		idx = textEnd + 1
		if wide {
			idx++
		}
		if idx+4 > len(data) {
			break
		}
		ms := binary.BigEndian.Uint32(data[idx : idx+4])
		idx += 4
		text := cleanLyricText(strings.ReplaceAll(rawText, "\n", " "))
		if text != "" {
			lines = append(lines, Line{
				Time: time.Duration(ms) * time.Millisecond,
				Text: text,
			})
		}
	}
	if len(lines) == 0 {
		return Sheet{}, false
	}
	slices.SortStableFunc(lines, func(a, b Line) int {
		return cmp.Compare(a.Time, b.Time)
	})
	return Sheet{Source: "embedded SYLT", Synced: true, Lines: lines}, true
}

func findNullTerm(data []byte, start int, wide bool) int {
	if !wide {
		off := bytes.IndexByte(data[start:], 0)
		if off < 0 {
			return -1
		}
		return start + off
	}
	for i := start; i+1 < len(data); i += 2 {
		if data[i] == 0 && data[i+1] == 0 {
			return i
		}
	}
	return -1
}

func skipNullTerm(data []byte, start int, wide bool) int {
	end := findNullTerm(data, start, wide)
	if end < 0 {
		return -1
	}
	if wide {
		return end + 2
	}
	return end + 1
}

func decodeID3Text(b []byte, enc byte) string {
	switch enc {
	case 0, 3: // ISO-8859-1 or UTF-8
		return string(b)
	case 1, 2: // UTF-16 with BOM or UTF-16BE
		bigEndian := enc == 2
		if len(b) >= 2 && enc == 1 {
			if b[0] == 0xFE && b[1] == 0xFF {
				bigEndian = true
				b = b[2:]
			} else if b[0] == 0xFF && b[1] == 0xFE {
				bigEndian = false
				b = b[2:]
			}
		}
		u16 := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			if bigEndian {
				u16 = append(u16, binary.BigEndian.Uint16(b[i:i+2]))
			} else {
				u16 = append(u16, binary.LittleEndian.Uint16(b[i:i+2]))
			}
		}
		return string(utf16.Decode(u16))
	default:
		return string(b)
	}
}

// Parse parses LRC-formatted or plain-text lyrics into a Sheet, honoring [offset:±ms],
// enhanced word timings (<mm:ss.xx>), and source blank lines.
func Parse(raw, source string) Sheet {
	var synced []Line
	var plain []Line
	var offset time.Duration
	pendingBlank := false

	for _, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			if len(synced) > 0 || len(plain) > 0 {
				pendingBlank = true
			}
			continue
		}
		if om := lrcOffsetRe.FindStringSubmatch(line); len(om) == 2 {
			if ms, err := strconv.Atoi(om[1]); err == nil {
				offset = time.Duration(ms) * time.Millisecond
			}
			continue
		}
		matches := lrcTagRe.FindAllStringSubmatchIndex(line, -1)
		if len(matches) > 0 {
			body := lrcTagRe.ReplaceAllString(line, "")
			text := cleanLyricText(body)
			var firstTS time.Duration
			var baseWords []Word
			for idx, m := range matches {
				frac := ""
				if m[6] >= 0 && m[7] > m[6] {
					frac = line[m[6]:m[7]]
				}
				ts := parseLRCTimestamp(line[m[2]:m[3]], line[m[4]:m[5]], frac)
				if idx == 0 {
					firstTS = ts
					baseWords = parseEnhancedWords(body, ts)
				}
				var words []Word
				if len(baseWords) > 0 {
					shift := ts - firstTS
					words = make([]Word, len(baseWords))
					for wi, w := range baseWords {
						words[wi] = Word{Time: max(0, w.Time+shift), Text: w.Text}
					}
				}
				gap := pendingBlank && idx == 0
				synced = append(synced, Line{Time: ts, Text: text, Words: words, GapBefore: gap})
			}
			pendingBlank = false
			continue
		}
		// Skip LRC metadata tags like [ar:Artist], [ti:Title], [al:Album]
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && strings.Contains(line, ":") {
			continue
		}
		if text := cleanLyricText(line); text != "" {
			plain = append(plain, Line{Text: text, GapBefore: pendingBlank})
			pendingBlank = false
		}
	}

	if len(synced) > 0 {
		if offset != 0 {
			for i := range synced {
				synced[i].Time = max(0, synced[i].Time+offset)
				for j := range synced[i].Words {
					synced[i].Words[j].Time = max(0, synced[i].Words[j].Time+offset)
				}
			}
		}
		slices.SortStableFunc(synced, func(a, b Line) int {
			return cmp.Compare(a.Time, b.Time)
		})
		return Sheet{Source: source, Synced: true, Lines: synced}
	}
	return Sheet{Source: source, Synced: false, Lines: plain}
}

// ActiveIndex returns the index of the lyric line active at elapsed, or -1 if unsynced/before first line.
func (s Sheet) ActiveIndex(elapsed time.Duration) int {
	if !s.Synced || len(s.Lines) == 0 {
		return -1
	}
	active := -1
	for i, l := range s.Lines {
		if l.Time <= elapsed {
			active = i
		} else {
			break
		}
	}
	return active
}
