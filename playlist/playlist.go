package playlist

import (
	"math/rand/v2"
	"path/filepath"
	"strings"
	"time"
)

// Track represents a single local audio track.
type Track struct {
	Path     string
	Title    string
	Artist   string
	Album    string
	Station  string
	Format   string
	Duration time.Duration
	TrackNum int
}

// DisplayTitle returns the track title or filename stem if untagged.
func (t Track) DisplayTitle() string {
	if t.Title != "" {
		return t.Title
	}
	base := filepath.Base(t.Path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// DisplayLine returns "Artist - Title" or just Title if Artist is empty.
func (t Track) DisplayLine() string {
	title := t.DisplayTitle()
	if t.Artist != "" {
		return t.Artist + " - " + title
	}
	return title
}

// RepeatMode controls end-of-track / end-of-queue behavior.
type RepeatMode int

const (
	RepeatOff RepeatMode = iota
	RepeatAll
	RepeatOne
)

func (r RepeatMode) String() string {
	switch r {
	case RepeatAll:
		return "all"
	case RepeatOne:
		return "one"
	default:
		return "off"
	}
}

// ParseRepeat parses "off", "all", or "one".
func ParseRepeat(s string) RepeatMode {
	switch strings.ToLower(s) {
	case "all":
		return RepeatAll
	case "one":
		return RepeatOne
	default:
		return RepeatOff
	}
}

// Queue manages playback order, shuffle, repeat, and play-next overrides.
type Queue struct {
	tracks   []Track
	index    int // -1 when empty
	shuffle  bool
	order    []int // shuffled index order
	orderPos int
	repeat   RepeatMode
	playNext []int // indices queued to play next
}

// NewQueue creates a Queue initialized with tracks.
func NewQueue(tracks []Track) *Queue {
	q := &Queue{index: -1}
	q.SetTracks(tracks)
	return q
}

// SetTracks replaces the queue contents and resets the cursor.
func (q *Queue) SetTracks(tracks []Track) {
	q.tracks = make([]Track, len(tracks))
	copy(q.tracks, tracks)
	q.playNext = nil
	if len(q.tracks) == 0 {
		q.index = -1
		q.order = nil
		q.orderPos = 0
		return
	}
	q.index = 0
	if q.shuffle {
		q.rebuildShuffle(0)
	}
}

// Tracks returns the underlying track slice.
func (q *Queue) Tracks() []Track {
	return q.tracks
}

// Len returns the number of tracks in the queue.
func (q *Queue) Len() int {
	return len(q.tracks)
}

// Index returns the active track index, or -1 if empty.
func (q *Queue) Index() int {
	return q.index
}

// Current returns the currently selected track, if any.
func (q *Queue) Current() (Track, bool) {
	if q.index < 0 || q.index >= len(q.tracks) {
		return Track{}, false
	}
	return q.tracks[q.index], true
}

// Select jumps to track idx.
func (q *Queue) Select(idx int) (Track, bool) {
	if idx < 0 || idx >= len(q.tracks) {
		return Track{}, false
	}
	q.index = idx
	if q.shuffle {
		q.syncOrderPos(idx)
	}
	return q.tracks[idx], true
}

// EnqueueNext schedules track idx to play immediately after the current track.
func (q *Queue) EnqueueNext(idx int) {
	if idx < 0 || idx >= len(q.tracks) {
		return
	}
	q.playNext = append(q.playNext, idx)
}

// Shuffle reports whether shuffle is enabled.
func (q *Queue) Shuffle() bool {
	return q.shuffle
}

// SetShuffle enables or disables shuffle mode.
func (q *Queue) SetShuffle(on bool) {
	if q.shuffle == on {
		return
	}
	q.shuffle = on
	if on && len(q.tracks) > 0 {
		q.rebuildShuffle(max(0, q.index))
	} else {
		q.order = nil
		q.orderPos = 0
	}
}

// ToggleShuffle flips shuffle mode and returns the new state.
func (q *Queue) ToggleShuffle() bool {
	q.SetShuffle(!q.shuffle)
	return q.shuffle
}

// Repeat returns the current RepeatMode.
func (q *Queue) Repeat() RepeatMode {
	return q.repeat
}

// SetRepeat sets the repeat mode.
func (q *Queue) SetRepeat(mode RepeatMode) {
	q.repeat = mode
}

// CycleRepeat cycles Off -> All -> One -> Off.
func (q *Queue) CycleRepeat() RepeatMode {
	q.repeat = (q.repeat + 1) % 3
	return q.repeat
}

// Next advances to the next track. When auto is true (track ended naturally),
// RepeatOne replays the current track.
func (q *Queue) Next(auto bool) (Track, bool) {
	if len(q.tracks) == 0 {
		return Track{}, false
	}
	if auto && q.repeat == RepeatOne && q.index >= 0 {
		return q.tracks[q.index], true
	}
	if len(q.playNext) > 0 {
		idx := q.playNext[0]
		q.playNext = q.playNext[1:]
		if idx >= 0 && idx < len(q.tracks) {
			return q.Select(idx)
		}
	}
	if q.shuffle {
		if len(q.order) != len(q.tracks) {
			q.rebuildShuffle(max(0, q.index))
		}
		if q.orderPos+1 < len(q.order) {
			q.orderPos++
			q.index = q.order[q.orderPos]
			return q.tracks[q.index], true
		}
		if q.repeat == RepeatAll {
			q.rebuildShuffle(-1)
			q.orderPos = 0
			q.index = q.order[0]
			return q.tracks[q.index], true
		}
		return Track{}, false
	}
	if q.index+1 < len(q.tracks) {
		q.index++
		return q.tracks[q.index], true
	}
	if q.repeat == RepeatAll {
		q.index = 0
		return q.tracks[0], true
	}
	return Track{}, false
}

// PeekNext returns the track that Next(true) would advance to, without mutating state.
func (q *Queue) PeekNext() (Track, bool) {
	if len(q.tracks) == 0 {
		return Track{}, false
	}
	if q.repeat == RepeatOne && q.index >= 0 {
		return q.tracks[q.index], true
	}
	if len(q.playNext) > 0 {
		idx := q.playNext[0]
		if idx >= 0 && idx < len(q.tracks) {
			return q.tracks[idx], true
		}
	}
	if q.shuffle {
		if len(q.order) == len(q.tracks) && q.orderPos+1 < len(q.order) {
			return q.tracks[q.order[q.orderPos+1]], true
		}
		return Track{}, false
	}
	if q.index+1 < len(q.tracks) {
		return q.tracks[q.index+1], true
	}
	if q.repeat == RepeatAll {
		return q.tracks[0], true
	}
	return Track{}, false
}

// Prev moves to the previous track.
func (q *Queue) Prev() (Track, bool) {
	if len(q.tracks) == 0 {
		return Track{}, false
	}
	if q.shuffle {
		if len(q.order) != len(q.tracks) {
			q.rebuildShuffle(max(0, q.index))
		}
		if q.orderPos > 0 {
			q.orderPos--
			q.index = q.order[q.orderPos]
			return q.tracks[q.index], true
		}
		if q.repeat == RepeatAll {
			q.orderPos = len(q.order) - 1
			q.index = q.order[q.orderPos]
			return q.tracks[q.index], true
		}
		return q.tracks[q.index], true
	}
	if q.index > 0 {
		q.index--
		return q.tracks[q.index], true
	}
	if q.repeat == RepeatAll {
		q.index = len(q.tracks) - 1
		return q.tracks[q.index], true
	}
	return q.tracks[0], true
}

func (q *Queue) rebuildShuffle(pinFirst int) {
	n := len(q.tracks)
	q.order = make([]int, 0, n)
	if pinFirst >= 0 && pinFirst < n {
		q.order = append(q.order, pinFirst)
	}
	rest := make([]int, 0, n)
	for i := range n {
		if i == pinFirst {
			continue
		}
		rest = append(rest, i)
	}
	rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	q.order = append(q.order, rest...)
	q.orderPos = 0
}

func (q *Queue) syncOrderPos(idx int) {
	for i, v := range q.order {
		if v == idx {
			q.orderPos = i
			return
		}
	}
	q.rebuildShuffle(idx)
}
