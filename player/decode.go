package player

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/flac"
	"github.com/gopxl/beep/v2/mp3"
	"github.com/gopxl/beep/v2/vorbis"
	"github.com/gopxl/beep/v2/wav"
)

const outputSampleRate beep.SampleRate = 44100

// decodeFile opens path with a pure-Go decoder when possible (MP3, FLAC, OGG, WAV)
// and falls back to ffmpeg for M4A/AAC/Opus/WMA or any unsupported container.
func decodeFile(path string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".mp3", ".flac", ".ogg", ".wav":
		f, err := os.Open(path)
		if err != nil {
			return nil, beep.Format{}, 0, fmt.Errorf("open %s: %w", path, err)
		}
		var (
			s      beep.StreamSeekCloser
			format beep.Format
		)
		switch ext {
		case ".mp3":
			s, format, err = mp3.Decode(f)
		case ".flac":
			s, format, err = flac.Decode(f)
		case ".ogg":
			s, format, err = vorbis.Decode(f)
		case ".wav":
			s, format, err = wav.Decode(f)
		}
		if err != nil {
			_ = f.Close()
			// Fall back to ffmpeg if pure-Go decoding fails on a quirky file.
			return decodeFFmpeg(path)
		}
		dur := format.SampleRate.D(s.Len())
		return s, format, dur, nil
	default:
		return decodeFFmpeg(path)
	}
}

// ffmpegStream decodes arbitrary audio formats to 44.1kHz stereo s16le via ffmpeg.
type ffmpegStream struct {
	path      string
	totalLens int
	pos       int

	mu   sync.Mutex
	cmd  *exec.Cmd
	pipe io.ReadCloser
	raw  []byte
	err  error
}

func decodeFFmpeg(path string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, beep.Format{}, 0, fmt.Errorf("ffmpeg not found on PATH for %s", filepath.Ext(path))
	}
	dur := probeDuration(path)
	totalFrames := outputSampleRate.N(dur)

	fs := &ffmpegStream{
		path:      path,
		totalLens: totalFrames,
	}
	if err := fs.startAt(0); err != nil {
		return nil, beep.Format{}, 0, err
	}
	format := beep.Format{
		SampleRate:  outputSampleRate,
		NumChannels: 2,
		Precision:   2,
	}
	return fs, format, dur, nil
}

func (f *ffmpegStream) startAt(frame int) error {
	f.stopProcess()
	args := []string{"-v", "error"}
	if frame > 0 {
		secs := float64(frame) / float64(outputSampleRate)
		args = append(args, "-ss", fmt.Sprintf("%.3f", secs))
	}
	args = append(args,
		"-i", f.path,
		"-vn",
		"-f", "s16le",
		"-acodec", "pcm_s16le",
		"-ac", "2",
		"-ar", strconv.Itoa(int(outputSampleRate)),
		"pipe:1",
	)
	cmd := exec.Command("ffmpeg", args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("ffmpeg stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ffmpeg: %w", err)
	}
	f.cmd = cmd
	f.pipe = pipe
	f.pos = frame
	return nil
}

func (f *ffmpegStream) stopProcess() {
	if f.pipe != nil {
		_ = f.pipe.Close()
		f.pipe = nil
	}
	if f.cmd != nil {
		if f.cmd.Process != nil {
			_ = f.cmd.Process.Kill()
		}
		_ = f.cmd.Wait()
		f.cmd = nil
	}
}

func (f *ffmpegStream) Stream(samples [][2]float64) (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pipe == nil {
		return 0, false
	}
	need := len(samples) * 4
	if cap(f.raw) < need {
		f.raw = make([]byte, need)
	}
	buf := f.raw[:need]
	nRead, err := io.ReadFull(f.pipe, buf)
	frames := nRead / 4
	for i := range frames {
		l := int16(binary.LittleEndian.Uint16(buf[i*4 : i*4+2]))
		r := int16(binary.LittleEndian.Uint16(buf[i*4+2 : i*4+4]))
		samples[i][0] = float64(l) / 32768.0
		samples[i][1] = float64(r) / 32768.0
	}
	f.pos += frames
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		f.err = err
	}
	if frames == 0 {
		f.stopProcess()
		return 0, false
	}
	return frames, true
}

func (f *ffmpegStream) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *ffmpegStream) Len() int {
	return f.totalLens
}

func (f *ffmpegStream) Position() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pos
}

func (f *ffmpegStream) Seek(p int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p < 0 {
		p = 0
	}
	if f.totalLens > 0 && p > f.totalLens {
		p = f.totalLens
	}
	return f.startAt(p)
}

func (f *ffmpegStream) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopProcess()
	return nil
}

func probeDuration(path string) time.Duration {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(
		ctx,
		"ffprobe", "-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output()
	if err != nil {
		return 0
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || secs <= 0 {
		return 0
	}
	return time.Duration(secs * float64(time.Second))
}
