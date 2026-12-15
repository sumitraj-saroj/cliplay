package library

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"time"
)

// probeTrackDuration reads lightweight audio headers (FLAC, WAV, MP3) to determine
// track duration in microseconds without decoding audio samples.
func probeTrackDuration(path, format string) time.Duration {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	switch format {
	case "FLAC":
		return probeFLACDuration(f)
	case "WAV":
		return probeWAVDuration(f)
	case "MP3":
		return probeMP3Duration(f)
	default:
		return 0
	}
}

func probeFLACDuration(r io.Reader) time.Duration {
	var hdr [42]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0
	}
	if string(hdr[0:4]) != "fLaC" {
		return 0
	}
	// First metadata block must be STREAMINFO (type 0).
	if hdr[4]&0x7f != 0 {
		return 0
	}
	// STREAMINFO starts at byte 8; bytes 18..25 hold 20-bit sampleRate, 3-bit channels, 5-bit bps, 36-bit totalSamples.
	b := hdr[18:26]
	sampleRate := (uint32(b[0]) << 12) | (uint32(b[1]) << 4) | (uint32(b[2]) >> 4)
	totalSamples := (uint64(b[3]&0x0f) << 32) |
		(uint64(b[4]) << 24) |
		(uint64(b[5]) << 16) |
		(uint64(b[6]) << 8) |
		uint64(b[7])
	if sampleRate == 0 || totalSamples == 0 {
		return 0
	}
	return time.Duration(float64(totalSamples) / float64(sampleRate) * float64(time.Second))
}

func probeWAVDuration(r io.ReadSeeker) time.Duration {
	var riff [12]byte
	if _, err := io.ReadFull(r, riff[:]); err != nil {
		return 0
	}
	if string(riff[0:4]) != "RIFF" || string(riff[8:12]) != "WAVE" {
		return 0
	}
	var byteRate uint32
	var dataSize uint32
	var chunkHdr [8]byte
	for range 32 {
		if _, err := io.ReadFull(r, chunkHdr[:]); err != nil {
			break
		}
		id := string(chunkHdr[0:4])
		size := binary.LittleEndian.Uint32(chunkHdr[4:8])
		switch id {
		case "fmt ":
			var fmtBuf [16]byte
			if size >= 16 {
				if _, err := io.ReadFull(r, fmtBuf[:]); err != nil {
					return 0
				}
				byteRate = binary.LittleEndian.Uint32(fmtBuf[8:12])
				if rem := int64(size) - 16; rem > 0 {
					_, _ = r.Seek(rem, io.SeekCurrent)
				}
			} else {
				_, _ = r.Seek(int64(size), io.SeekCurrent)
			}
		case "data":
			dataSize = size
			if byteRate > 0 {
				return time.Duration(float64(dataSize) / float64(byteRate) * float64(time.Second))
			}
			_, _ = r.Seek(int64(size), io.SeekCurrent)
		default:
			skip := int64(size)
			if skip%2 == 1 {
				skip++
			}
			if _, err := r.Seek(skip, io.SeekCurrent); err != nil {
				return 0
			}
		}
	}
	if byteRate > 0 && dataSize > 0 {
		return time.Duration(float64(dataSize) / float64(byteRate) * float64(time.Second))
	}
	return 0
}

var (
	mp3BitratesV1L3 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mp3BitratesV2L3 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mp3SampleRates  = [4][4]int{
		0: {11025, 12000, 8000, 0},  // MPEG 2.5
		2: {22050, 24000, 16000, 0}, // MPEG 2
		3: {44100, 48000, 32000, 0}, // MPEG 1
	}
)

func probeMP3Duration(f *os.File) time.Duration {
	st, err := f.Stat()
	if err != nil || st.Size() < 128 {
		return 0
	}
	fileSize := st.Size()

	// Skip ID3v2 header if present.
	var id3 [10]byte
	if _, err := io.ReadFull(f, id3[:]); err != nil {
		return 0
	}
	var startOffset int64
	if string(id3[0:3]) == "ID3" {
		size := (int64(id3[6]&0x7f) << 21) |
			(int64(id3[7]&0x7f) << 14) |
			(int64(id3[8]&0x7f) << 7) |
			int64(id3[9]&0x7f)
		startOffset = 10 + size
		if id3[5]&0x10 != 0 {
			startOffset += 10 // footer present
		}
	}
	if startOffset >= fileSize {
		return 0
	}
	if _, err := f.Seek(startOffset, io.SeekStart); err != nil {
		return 0
	}

	buf := make([]byte, 16384)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]

	for i := 0; i+4 < len(buf); i++ {
		if buf[i] != 0xff || (buf[i+1]&0xe0) != 0xe0 {
			continue
		}
		ver := (buf[i+1] >> 3) & 0x03
		layer := (buf[i+1] >> 1) & 0x03
		brIdx := (buf[i+2] >> 4) & 0x0f
		srIdx := (buf[i+2] >> 2) & 0x03
		if ver == 1 || layer != 1 || brIdx == 0 || brIdx == 15 || srIdx == 3 {
			continue
		}
		sr := mp3SampleRates[ver][srIdx]
		if sr == 0 {
			continue
		}
		var brKbps int
		var samplesPerFrame int
		if ver == 3 { // MPEG 1 Layer III
			brKbps = mp3BitratesV1L3[brIdx]
			samplesPerFrame = 1152
		} else { // MPEG 2 / 2.5 Layer III
			brKbps = mp3BitratesV2L3[brIdx]
			samplesPerFrame = 576
		}
		if brKbps == 0 {
			continue
		}

		// Check for Xing/Info VBR header inside this frame.
		mono := ((buf[i+3] >> 6) & 0x03) == 3
		var xingOff int
		if ver == 3 {
			if mono {
				xingOff = i + 4 + 17
			} else {
				xingOff = i + 4 + 32
			}
		} else {
			if mono {
				xingOff = i + 4 + 9
			} else {
				xingOff = i + 4 + 17
			}
		}
		if xingOff+12 <= len(buf) {
			tag := buf[xingOff : xingOff+4]
			if bytes.Equal(tag, []byte("Xing")) || bytes.Equal(tag, []byte("Info")) {
				flags := binary.BigEndian.Uint32(buf[xingOff+4 : xingOff+8])
				if flags&0x01 != 0 {
					frames := binary.BigEndian.Uint32(buf[xingOff+8 : xingOff+12])
					if frames > 0 {
						secs := float64(frames) * float64(samplesPerFrame) / float64(sr)
						return time.Duration(secs * float64(time.Second))
					}
				}
			}
		}

		// CBR fallback: estimate from audio payload bytes / bitrate.
		audioBytes := fileSize - (startOffset + int64(i))
		if audioBytes <= 0 {
			return 0
		}
		secs := float64(audioBytes*8) / float64(brKbps*1000)
		return time.Duration(secs * float64(time.Second))
	}
	return 0
}
