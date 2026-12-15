package player

import "testing"

type fakeStreamer struct {
	val float64
}

func (f *fakeStreamer) Stream(samples [][2]float64) (int, bool) {
	for i := range samples {
		f.val += 1.0
		samples[i] = [2]float64{f.val, -f.val}
	}
	return len(samples), true
}

func (f *fakeStreamer) Err() error { return nil }

func TestTapRingBufferOrder(t *testing.T) {
	tap := NewTap(&fakeStreamer{}, 8)
	buf := make([][2]float64, 5)
	tap.Stream(buf) // writes 1..5
	tap.Stream(buf) // writes 6..10 (ring holds 3..10)

	got := make([][2]float64, 4)
	n := tap.CopyStereo(got)
	if n != 4 {
		t.Fatalf("expected 4 frames, got %d", n)
	}
	want := []float64{7, 8, 9, 10}
	for i, w := range want {
		if got[i][0] != w || got[i][1] != -w {
			t.Fatalf("frame %d: got %v, want [%v, %v]", i, got[i], w, -w)
		}
	}
}
