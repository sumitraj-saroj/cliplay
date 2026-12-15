package player

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/effects"
	"github.com/gopxl/beep/v2/speaker"
)

// State represents the player's playback state.
type State int

const (
	StateStopped State = iota
	StatePlaying
	StatePaused
)

func (s State) String() string {
	switch s {
	case StatePlaying:
		return "playing"
	case StatePaused:
		return "paused"
	default:
		return "stopped"
	}
}

// GaplessEvent is emitted when the audio engine seamlessly transitions to a preloaded track.
type GaplessEvent struct {
	Path     string
	Duration time.Duration
}

// Player manages local audio decoding, DSP (speed, ReplayGain, 10-band EQ),
// gapless preloading, seeking, volume, and visualizer tap.
//
// Lock ordering invariant: speaker.Lock() is ALWAYS acquired before p.mu,
// never while p.mu is held. This matches beep's audio callback goroutine
// (which holds speaker.Lock() when invoking Stream/onAdvance/Callback) and
// eliminates AB-BA deadlocks.
type Player struct {
	speakerReady atomic.Bool
	speakerMu    sync.Mutex // serializes one-time speaker.Init

	mu       sync.Mutex
	state    State
	volumeDB float64
	muted    bool

	// Persistent DSP settings across tracks
	eqEnabled  bool
	eqBands    [EQBandCount]float64
	speed      float64
	rgMode     ReplayGainMode
	curTrackRG float64
	curPath    string

	stream     beep.StreamSeekCloser
	format     beep.Format
	duration   time.Duration
	gapless    *gaplessStreamer
	speedNode  *SpeedStreamer
	gainNode   *GainStreamer
	eqNode     *EQStreamer
	ctrl       *beep.Ctrl
	vol        *effects.Volume
	tap        *Tap
	doneCh     chan struct{}
	gaplessCh  chan GaplessEvent
	trackID    uint64
	preloadGen uint64
}

// New creates a new Player with initial volume in dB.
func New(volumeDB float64) *Player {
	return &Player{
		volumeDB:  clampVolume(volumeDB),
		speed:     1.0,
		rgMode:    ReplayGainTrack,
		doneCh:    make(chan struct{}, 1),
		gaplessCh: make(chan GaplessEvent, 4),
	}
}

// DoneChan signals whenever the current track reaches natural EOF without a gapless successor.
func (p *Player) DoneChan() <-chan struct{} {
	return p.doneCh
}

// GaplessChan signals whenever playback seamlessly advances into a preloaded track.
func (p *Player) GaplessChan() <-chan GaplessEvent {
	return p.gaplessCh
}

func (p *Player) ensureSpeaker() error {
	if p.speakerReady.Load() {
		return nil
	}
	p.speakerMu.Lock()
	defer p.speakerMu.Unlock()
	if p.speakerReady.Load() {
		return nil
	}
	bufSize := outputSampleRate.N(time.Second / 20) // 50ms buffer
	if err := speaker.Init(outputSampleRate, bufSize); err != nil {
		return fmt.Errorf("init audio output: %w", err)
	}
	p.speakerReady.Store(true)
	return nil
}

// Play opens and starts playing path from the beginning.
func (p *Player) Play(path string) (time.Duration, error) {
	s, format, dur, err := decodeFile(path)
	if err != nil {
		return 0, err
	}

	if err := p.ensureSpeaker(); err != nil {
		_ = s.Close()
		return 0, err
	}

	p.mu.Lock()
	rgMode := p.rgMode
	p.mu.Unlock()

	rgDB, _ := ReadReplayGainDB(path, rgMode)

	// Clear any active speaker stream BEFORE acquiring p.mu (lock ordering).
	speaker.Clear()

	p.mu.Lock()
	p.cleanupLocked()

	p.trackID++
	p.preloadGen++
	myID := p.trackID

	var baseChain beep.Streamer = s
	if format.SampleRate != outputSampleRate {
		baseChain = beep.Resample(3, format.SampleRate, outputSampleRate, baseChain)
	}

	gap := newGaplessStreamer(baseChain, func(pt *preloadedTrack) {
		// Called on the audio thread while speaker.Lock() is held.
		p.mu.Lock()
		oldStream := p.stream
		p.stream = pt.stream
		p.format = pt.format
		p.duration = pt.duration
		p.curPath = pt.path
		p.curTrackRG = pt.gainDB
		gn := p.gainNode
		p.mu.Unlock()

		if gn != nil {
			gn.SetGainDB(pt.gainDB)
		}
		if oldStream != nil {
			go func() { _ = oldStream.Close() }()
		}
		select {
		case p.gaplessCh <- GaplessEvent{Path: pt.path, Duration: pt.duration}:
		default:
		}
	})

	speedNode := NewSpeedStreamer(gap, p.speed)
	gainNode := NewGainStreamer(speedNode, rgDB)
	eqNode := NewEQStreamer(gainNode, outputSampleRate, p.eqEnabled, p.eqBands)
	tap := NewTap(eqNode, 4096)
	vol := &effects.Volume{
		Streamer: tap,
		Base:     2,
		Volume:   p.volumeDB / 6.0,
		Silent:   p.muted || p.volumeDB <= -30,
	}
	ctrl := &beep.Ctrl{
		Streamer: vol,
		Paused:   false,
	}

	p.stream = s
	p.format = format
	p.duration = dur
	p.curPath = path
	p.curTrackRG = rgDB
	p.gapless = gap
	p.speedNode = speedNode
	p.gainNode = gainNode
	p.eqNode = eqNode
	p.ctrl = ctrl
	p.vol = vol
	p.tap = tap
	p.state = StatePlaying
	p.mu.Unlock()

	seq := beep.Seq(ctrl, beep.Callback(func() {
		p.mu.Lock()
		stillSame := p.trackID == myID
		if stillSame {
			p.state = StateStopped
		}
		p.mu.Unlock()
		if stillSame {
			select {
			case p.doneCh <- struct{}{}:
			default:
			}
		}
	}))

	speaker.Play(seq)
	return dur, nil
}

// PreloadNext decodes nextPath asynchronously so EOF transitions seamlessly.
// Passing an empty path clears any staged preload.
func (p *Player) PreloadNext(nextPath string) {
	p.mu.Lock()
	p.preloadGen++
	gen := p.preloadGen
	gap := p.gapless
	rgMode := p.rgMode
	if nextPath == "" {
		if gap != nil {
			gap.ClearNext()
		}
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	if gap == nil {
		return
	}

	go func() {
		s, format, dur, err := decodeFile(nextPath)
		if err != nil {
			return
		}
		rgDB, _ := ReadReplayGainDB(nextPath, rgMode)
		var chain beep.Streamer = s
		if format.SampleRate != outputSampleRate {
			chain = beep.Resample(3, format.SampleRate, outputSampleRate, chain)
		}
		pt := &preloadedTrack{
			path:     nextPath,
			stream:   s,
			chain:    chain,
			format:   format,
			duration: dur,
			gainDB:   rgDB,
		}

		// Attach while holding p.mu so Stop/Play cannot race with SetNext.
		p.mu.Lock()
		stale := p.preloadGen != gen || p.gapless != gap || p.state == StateStopped
		if !stale {
			gap.SetNext(pt)
		}
		p.mu.Unlock()
		if stale {
			pt.close()
		}
	}()
}

// SetEQ updates the 10-band EQ enabled state and band gains in dB.
func (p *Player) SetEQ(enabled bool, bands [EQBandCount]float64) {
	var clamped [EQBandCount]float64
	for i := range EQBandCount {
		clamped[i] = clampEQ(bands[i])
	}
	p.mu.Lock()
	p.eqEnabled = enabled
	p.eqBands = clamped
	node := p.eqNode
	p.mu.Unlock()
	if node != nil {
		node.SetEnabled(enabled)
		node.SetBands(clamped)
	}
}

// EQState returns (enabled, bands).
func (p *Player) EQState() (bool, [EQBandCount]float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.eqEnabled, p.eqBands
}

// SetSpeed sets playback speed in [0.5, 2.0].
func (p *Player) SetSpeed(ratio float64) float64 {
	p.mu.Lock()
	p.speed = clampSpeed(ratio)
	out := p.speed
	node := p.speedNode
	p.mu.Unlock()
	if node != nil {
		node.SetRatio(out)
	}
	return out
}

// AdjustSpeed adds delta to the current playback speed.
func (p *Player) AdjustSpeed(delta float64) float64 {
	p.mu.Lock()
	cur := p.speed
	p.mu.Unlock()
	return p.SetSpeed(cur + delta)
}

// Speed returns the current playback speed ratio.
func (p *Player) Speed() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.speed
}

// SetReplayGainMode sets "off", "track", or "album" and re-applies to the active track.
func (p *Player) SetReplayGainMode(mode ReplayGainMode) {
	p.mu.Lock()
	p.rgMode = mode
	curPath := p.curPath
	gn := p.gainNode
	p.mu.Unlock()

	db, _ := ReadReplayGainDB(curPath, mode)
	p.mu.Lock()
	p.curTrackRG = db
	p.mu.Unlock()
	if gn != nil {
		gn.SetGainDB(db)
	}
}

// ReplayGainMode returns the active ReplayGain mode.
func (p *Player) ReplayGainMode() ReplayGainMode {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rgMode
}

// TogglePause switches between playing and paused.
func (p *Player) TogglePause() State {
	if !p.speakerReady.Load() {
		return p.State()
	}
	speaker.Lock()
	defer speaker.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctrl == nil || p.state == StateStopped {
		return p.state
	}
	p.ctrl.Paused = !p.ctrl.Paused
	if p.ctrl.Paused {
		p.state = StatePaused
		if p.tap != nil {
			p.tap.Clear()
		}
	} else {
		p.state = StatePlaying
	}
	return p.state
}

// Stop halts playback and releases the active decoder and any staged preload.
func (p *Player) Stop() {
	if p.speakerReady.Load() {
		speaker.Clear()
	}
	p.mu.Lock()
	p.cleanupLocked()
	p.mu.Unlock()
}

func (p *Player) cleanupLocked() {
	p.preloadGen++
	if p.gapless != nil {
		p.gapless.ClearNext()
		p.gapless = nil
	}
	if p.stream != nil {
		_ = p.stream.Close()
		p.stream = nil
	}
	if p.tap != nil {
		p.tap.Clear()
		p.tap = nil
	}
	p.speedNode = nil
	p.gainNode = nil
	p.eqNode = nil
	p.ctrl = nil
	p.vol = nil
	p.duration = 0
	p.curPath = ""
	p.curTrackRG = 0
	p.state = StateStopped
}

// Seek moves playback by delta relative to the current position.
func (p *Player) Seek(delta time.Duration) error {
	if !p.speakerReady.Load() {
		return nil
	}
	speaker.Lock()
	defer speaker.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stream == nil || p.format.SampleRate <= 0 {
		return nil
	}
	curPos := p.stream.Position()
	target := curPos + p.format.SampleRate.N(delta)
	if target < 0 {
		target = 0
	}
	if length := p.stream.Len(); length > 0 && target >= length {
		target = max(0, length-1)
	}
	return p.stream.Seek(target)
}

// SetVolumeDB sets the volume in dB (-30 to +6).
func (p *Player) SetVolumeDB(db float64) float64 {
	if p.speakerReady.Load() {
		speaker.Lock()
		defer speaker.Unlock()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volumeDB = clampVolume(db)
	if p.vol != nil {
		p.vol.Volume = p.volumeDB / 6.0
		p.vol.Silent = p.muted || p.volumeDB <= -30
	}
	return p.volumeDB
}

// AdjustVolumeDB adds deltaDB to the current volume.
func (p *Player) AdjustVolumeDB(deltaDB float64) float64 {
	p.mu.Lock()
	cur := p.volumeDB
	p.mu.Unlock()
	return p.SetVolumeDB(cur + deltaDB)
}

// ToggleMute flips mute state and returns the new state.
func (p *Player) ToggleMute() bool {
	if p.speakerReady.Load() {
		speaker.Lock()
		defer speaker.Unlock()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.muted = !p.muted
	if p.vol != nil {
		p.vol.Silent = p.muted || p.volumeDB <= -30
	}
	return p.muted
}

// VolumeDB returns the current volume in dB.
func (p *Player) VolumeDB() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volumeDB
}

// Muted reports whether output is muted.
func (p *Player) Muted() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.muted
}

// State returns the current playback state.
func (p *Player) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Progress returns (elapsed, totalDuration).
func (p *Player) Progress() (time.Duration, time.Duration) {
	if !p.speakerReady.Load() {
		return 0, 0
	}
	speaker.Lock()
	defer speaker.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stream == nil || p.format.SampleRate <= 0 {
		return 0, 0
	}
	pos := p.stream.Position()
	return p.format.SampleRate.D(pos), p.duration
}

// SampleRate returns the active stream's sample rate (or 44100 if idle).
func (p *Player) SampleRate() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.format.SampleRate > 0 {
		return int(p.format.SampleRate)
	}
	return int(outputSampleRate)
}

// CopyStereo copies the most recent stereo samples from the visualizer tap.
func (p *Player) CopyStereo(dst [][2]float64) int {
	p.mu.Lock()
	tap := p.tap
	playing := p.state == StatePlaying
	p.mu.Unlock()
	if !playing || tap == nil {
		clear(dst)
		return 0
	}
	return tap.CopyStereo(dst)
}

// Close shuts down playback and releases resources.
func (p *Player) Close() {
	p.Stop()
}

func clampVolume(db float64) float64 {
	if db < -30 {
		return -30
	}
	if db > 6 {
		return 6
	}
	return db
}
