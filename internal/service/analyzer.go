// Package service orchestrates STFT framing, pitch detection, configuration
// validation (RF-11), and temporal note stabilization (RF-06, RF-10).
package service

import (
	"errors"
	"fmt"
	"math"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
)

var (
	// ErrInvalidWindowSize indicates a window size below 4 or not a power of two.
	ErrInvalidWindowSize = errors.New("invalid analysis window size")
	// ErrInvalidHopSize indicates a non-positive hop size or a hop size greater than WindowSize.
	ErrInvalidHopSize = errors.New("invalid analysis hop size")
	// ErrInvalidFrequencyRange indicates inconsistent, non-positive, non-finite, or aliasing frequency bounds.
	ErrInvalidFrequencyRange = errors.New("invalid analysis frequency range")
	// ErrInvalidMethod indicates an unsupported pitch detection method.
	ErrInvalidMethod = errors.New("invalid pitch detection method")
	// ErrInvalidWindow indicates an unsupported windowing function.
	ErrInvalidWindow = errors.New("invalid window function")
	// ErrInvalidHarmonics indicates an unsupported harmonic count for HPS.
	ErrInvalidHarmonics = errors.New("invalid HPS harmonic count")
	// ErrInvalidThreshold indicates an invalid magnitude or confidence threshold.
	ErrInvalidThreshold = errors.New("invalid analysis threshold")
	// ErrInvalidTemporalFilter indicates negative temporal stabilization parameters.
	ErrInvalidTemporalFilter = errors.New("invalid temporal stabilization configuration")
	// ErrInvalidBuffer indicates a nil, malformed, or non-finite audio buffer.
	ErrInvalidBuffer = errors.New("invalid audio buffer")
)

// AnalysisMethod selects the PitchDetector implementation used by AudioService.
type AnalysisMethod string

const (
	// MethodHPS selects Harmonic Product Spectrum pitch detection.
	MethodHPS AnalysisMethod = "hps"
	// MethodPeak selects spectral peak detection with parabolic interpolation.
	MethodPeak AnalysisMethod = "peak"
)

// AnalysisConfig defines validated STFT, detector, and temporal stabilization parameters (RF-11).
type AnalysisConfig struct {
	WindowSize    int            `json:"window_size"`
	HopSize       int            `json:"hop_size"`
	MinFreq       float64        `json:"min_freq"`
	MaxFreq       float64        `json:"max_freq"`
	Method        AnalysisMethod `json:"method"`
	Window        dsp.WindowType `json:"window"`
	Harmonics     int            `json:"harmonics"`
	MinMagnitude  float64        `json:"min_magnitude"`
	MinConfidence float64        `json:"min_confidence"`
	// MinNoteFrames is the minimum number of valid frames required to emit a
	// stabilized NoteEvent (RF-10). A value of 0 is treated as 1 (disabled).
	MinNoteFrames int `json:"min_note_frames"`
	// MaxGapFrames is the maximum number of consecutive transient glitch/drop
	// frames tolerated within an active note of the same MIDI key without
	// splitting it (RF-10). Real silence gaps exceeding MaxGapFrames split notes
	// without extending note duration into silence.
	MaxGapFrames int `json:"max_gap_frames"`
}

// FrameEstimate associates one STFT window's exact start timestamp t_k = (k*H)/fs
// with the PitchDetector estimate for that block (US-08 / STFT-02).
type FrameEstimate struct {
	Timestamp float64              `json:"timestamp"`
	Estimate  domain.PitchEstimate `json:"estimate"`
}

// DefaultAnalysisConfig returns a validated baseline AnalysisConfig.
func DefaultAnalysisConfig() AnalysisConfig {
	return AnalysisConfig{
		WindowSize:    4096,
		HopSize:       2048,
		MinFreq:       65,
		MaxFreq:       2000,
		Method:        MethodHPS,
		Window:        dsp.WindowHann,
		Harmonics:     4,
		MinMagnitude:  0.01,
		MinConfidence: 0.1,
		MinNoteFrames: 2,
		MaxGapFrames:  1,
	}
}

// Validate checks all configuration invariants preventively before analysis begins (RF-11 / US-07).
func (c AnalysisConfig) Validate() error {
	if c.WindowSize < 4 || c.WindowSize&(c.WindowSize-1) != 0 {
		return fmt.Errorf("%w: must be a power of two of at least 4", ErrInvalidWindowSize)
	}
	if c.HopSize <= 0 || c.HopSize > c.WindowSize {
		return fmt.Errorf("%w: must be positive and no greater than the window size", ErrInvalidHopSize)
	}
	if !finite(c.MinFreq) || !finite(c.MaxFreq) || c.MinFreq <= 0 || c.MaxFreq <= c.MinFreq {
		return fmt.Errorf("%w: max frequency must be finite and greater than min frequency", ErrInvalidFrequencyRange)
	}
	if c.Method != MethodHPS && c.Method != MethodPeak {
		return fmt.Errorf("%w: unsupported pitch detection method %q", ErrInvalidMethod, c.Method)
	}
	if c.Window != dsp.WindowHann && c.Window != dsp.WindowHamming && c.Window != dsp.WindowBlackman {
		return fmt.Errorf("%w: unsupported window type %q", ErrInvalidWindow, c.Window)
	}
	if c.Method == MethodHPS && c.Harmonics < 2 {
		return fmt.Errorf("%w: HPS requires at least two harmonics", ErrInvalidHarmonics)
	}
	if !finite(c.MinMagnitude) || c.MinMagnitude < 0 {
		return fmt.Errorf("%w: minimum magnitude must be finite and non-negative", ErrInvalidThreshold)
	}
	if !finite(c.MinConfidence) || c.MinConfidence < 0 || c.MinConfidence > 1 {
		return fmt.Errorf("%w: minimum confidence must be between 0 and 1", ErrInvalidThreshold)
	}
	if c.MinNoteFrames < 0 {
		return fmt.Errorf("%w: minimum note frames must be non-negative", ErrInvalidTemporalFilter)
	}
	if c.MaxGapFrames < 0 {
		return fmt.Errorf("%w: maximum gap frames must be non-negative", ErrInvalidTemporalFilter)
	}
	return nil
}

// AudioService executes STFT analysis and monophonic note transcription.
type AudioService struct{}

// NewAudioService creates a stateless AudioService.
func NewAudioService() *AudioService {
	return &AudioService{}
}

// AnalyzeFrames runs STFT over buf using only complete windows of size
// config.WindowSize advancing by config.HopSize samples, returning per-window
// PitchEstimates stamped at exact timestamps t_k = (k * H) / sampleRate (RF-06 / US-08).
// Incomplete trailing samples shorter than config.WindowSize are omitted.
func (s *AudioService) AnalyzeFrames(buf *domain.AudioBuffer, config AnalysisConfig) ([]FrameEstimate, error) {
	mono, detector, err := prepareAnalysis(buf, config)
	if err != nil {
		return nil, err
	}
	if len(mono) < config.WindowSize {
		return []FrameEstimate{}, nil
	}

	frameCount := (len(mono)-config.WindowSize)/config.HopSize + 1
	frames := make([]FrameEstimate, 0, frameCount)
	fs := float64(buf.SampleRate)
	for frameIdx := 0; frameIdx < frameCount; frameIdx++ {
		start := frameIdx * config.HopSize
		estimate, err := detector.Detect(mono[start:start+config.WindowSize], buf.SampleRate)
		if err != nil {
			return nil, err
		}
		frames = append(frames, FrameEstimate{
			Timestamp: float64(frameIdx*config.HopSize) / fs,
			Estimate:  estimate,
		})
	}
	return frames, nil
}

// AnalyzeStream executes streaming STFT pitch detection and temporal note
// stabilization over buf in O(1) auxiliary heap memory per window (RF-06, RF-10, RNF-02).
// Incomplete trailing samples shorter than config.WindowSize are not processed.
func (s *AudioService) AnalyzeStream(buf *domain.AudioBuffer, config AnalysisConfig) ([]domain.NoteEvent, error) {
	mono, detector, err := prepareAnalysis(buf, config)
	if err != nil {
		return nil, err
	}
	if len(mono) < config.WindowSize {
		return []domain.NoteEvent{}, nil
	}

	minFrames := config.MinNoteFrames
	if minFrames == 0 {
		minFrames = 1
	}
	maxGap := config.MaxGapFrames

	type noteSegment struct {
		event     domain.NoteEvent
		count     int
		gapFrames int
		valid     bool
	}

	events := make([]domain.NoteEvent, 0)
	flush := func(seg *noteSegment) {
		if seg.valid && seg.count >= minFrames {
			events = append(events, seg.event)
		}
		*seg = noteSegment{}
	}
	extend := func(seg *noteSegment, est domain.PitchEstimate, endTime float64) {
		seg.event.Frequency = (seg.event.Frequency*float64(seg.count) + est.Frequency) / float64(seg.count+1)
		seg.event.Magnitude = max(seg.event.Magnitude, est.Magnitude)
		seg.event.Confidence = (seg.event.Confidence*float64(seg.count) + est.Confidence) / float64(seg.count+1)
		seg.count++
		seg.gapFrames = 0
		seg.event.Duration = endTime - seg.event.StartTime
	}
	newSegment := func(noteName string, midiKey int, est domain.PitchEstimate, startTime, endTime float64) noteSegment {
		return noteSegment{
			event: domain.NoteEvent{
				StartTime:  startTime,
				Duration:   endTime - startTime,
				Frequency:  est.Frequency,
				NoteName:   noteName,
				MIDIKey:    midiKey,
				Magnitude:  est.Magnitude,
				Confidence: est.Confidence,
			},
			count: 1,
			valid: true,
		}
	}

	var active, pending noteSegment
	fs := float64(buf.SampleRate)
	duration := float64(len(mono)) / fs
	frameCount := (len(mono)-config.WindowSize)/config.HopSize + 1

	for frameIdx := 0; frameIdx < frameCount; frameIdx++ {
		start := frameIdx * config.HopSize
		estimate, err := detector.Detect(mono[start:start+config.WindowSize], buf.SampleRate)
		if err != nil {
			return nil, err
		}

		isCandidate := estimate.Status == domain.StatusValid &&
			estimate.Magnitude >= config.MinMagnitude &&
			estimate.Frequency >= config.MinFreq &&
			estimate.Frequency <= config.MaxFreq

		var noteName string
		var midiKey int
		if isCandidate {
			noteName, midiKey = domain.FreqTomMIDINote(estimate.Frequency)
			if noteName == "N/A" {
				isCandidate = false
			}
		}

		if !isCandidate {
			pending = noteSegment{}
			if active.valid {
				active.gapFrames++
				if active.gapFrames > maxGap {
					flush(&active)
				}
			}
			continue
		}

		startTime := float64(start) / fs
		endTime := min(duration, float64(start+config.WindowSize)/fs)

		if !active.valid {
			active = newSegment(noteName, midiKey, estimate, startTime, endTime)
			continue
		}

		if active.event.MIDIKey == midiKey {
			// Returning to the active note within MaxGapFrames bridges transient
			// single-frame glitches without fragmenting the sustained note.
			pending = noteSegment{}
			extend(&active, estimate, endTime)
			continue
		}

		// Candidate pitch differs from active note: accumulate in pending until
		// it satisfies temporal confirmation (MinNoteFrames) or active expires.
		if pending.valid && pending.event.MIDIKey == midiKey {
			extend(&pending, estimate, endTime)
		} else {
			pending = newSegment(noteName, midiKey, estimate, startTime, endTime)
		}
		active.gapFrames++
		if pending.count >= minFrames || active.gapFrames > maxGap {
			flush(&active)
			active = pending
			pending = noteSegment{}
		}
	}

	flush(&active)
	flush(&pending)
	return events, nil
}

func prepareAnalysis(buf *domain.AudioBuffer, config AnalysisConfig) ([]float32, domain.PitchDetector, error) {
	if err := config.Validate(); err != nil {
		return nil, nil, err
	}
	if buf == nil || buf.SampleRate <= 0 || buf.Channels <= 0 {
		return nil, nil, fmt.Errorf("%w: sample rate and channel count must be positive", ErrInvalidBuffer)
	}
	if config.MaxFreq >= float64(buf.SampleRate)/2 {
		return nil, nil, fmt.Errorf("%w: maximum frequency must be below the audio Nyquist frequency", ErrInvalidFrequencyRange)
	}

	mono, err := toMono(buf)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidBuffer, err)
	}
	for _, sample := range mono {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
			return nil, nil, fmt.Errorf("%w: samples must be finite", ErrInvalidBuffer)
		}
	}

	var detector domain.PitchDetector
	switch config.Method {
	case MethodHPS:
		detector = dsp.HPSDetector{
			Window: config.Window, MinFreq: config.MinFreq, MaxFreq: config.MaxFreq,
			Harmonics: config.Harmonics, MinConfidence: config.MinConfidence,
		}
	case MethodPeak:
		detector = dsp.PeakDetector{
			Window: config.Window, MinFreq: config.MinFreq, MaxFreq: config.MaxFreq,
			MinConfidence: config.MinConfidence,
		}
	}
	return mono, detector, nil
}

func toMono(buf *domain.AudioBuffer) ([]float32, error) {
	if len(buf.Samples)%buf.Channels != 0 {
		return nil, errors.New("audio samples do not contain complete channel frames")
	}
	if buf.Channels == 1 {
		return buf.Samples, nil
	}
	mono := make([]float32, len(buf.Samples)/buf.Channels)
	for frame := range mono {
		var sum float64
		for channel := 0; channel < buf.Channels; channel++ {
			sum += float64(buf.Samples[frame*buf.Channels+channel])
		}
		mono[frame] = float32(sum / float64(buf.Channels))
	}
	return mono, nil
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
