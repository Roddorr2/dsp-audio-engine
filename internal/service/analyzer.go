package service

import (
	"errors"
	"fmt"
	"math"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
)

var (
	ErrInvalidWindowSize     = errors.New("invalid analysis window size")
	ErrInvalidHopSize        = errors.New("invalid analysis hop size")
	ErrInvalidFrequencyRange = errors.New("invalid analysis frequency range")
	ErrInvalidBuffer         = errors.New("invalid audio buffer")
)

type AnalysisMethod string

const (
	MethodHPS  AnalysisMethod = "hps"
	MethodPeak AnalysisMethod = "peak"
)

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
}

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
	}
}

func (c AnalysisConfig) Validate() error {
	if c.WindowSize < 2 || c.WindowSize&(c.WindowSize-1) != 0 {
		return fmt.Errorf("%w: must be a power of two greater than one", ErrInvalidWindowSize)
	}
	if c.HopSize <= 0 || c.HopSize > c.WindowSize {
		return fmt.Errorf("%w: must be positive and no greater than the window size", ErrInvalidHopSize)
	}
	if !finite(c.MinFreq) || !finite(c.MaxFreq) || c.MinFreq <= 0 || c.MaxFreq <= c.MinFreq {
		return fmt.Errorf("%w: max frequency must be finite and greater than min frequency", ErrInvalidFrequencyRange)
	}
	if c.Method != MethodHPS && c.Method != MethodPeak {
		return fmt.Errorf("unsupported pitch detection method %q", c.Method)
	}
	if c.Window != dsp.WindowHann && c.Window != dsp.WindowHamming && c.Window != dsp.WindowBlackman {
		return fmt.Errorf("unsupported window type %q", c.Window)
	}
	if c.Method == MethodHPS && c.Harmonics < 2 {
		return errors.New("HPS requires at least two harmonics")
	}
	if !finite(c.MinMagnitude) || c.MinMagnitude < 0 {
		return errors.New("minimum magnitude must be finite and non-negative")
	}
	if !finite(c.MinConfidence) || c.MinConfidence < 0 || c.MinConfidence > 1 {
		return errors.New("minimum confidence must be between 0 and 1")
	}
	return nil
}

type AudioService struct{}

func NewAudioService() *AudioService {
	return &AudioService{}
}

func (s *AudioService) AnalyzeStream(buf *domain.AudioBuffer, config AnalysisConfig) ([]domain.NoteEvent, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if buf == nil || buf.SampleRate <= 0 || buf.Channels <= 0 {
		return nil, fmt.Errorf("%w: sample rate and channel count must be positive", ErrInvalidBuffer)
	}
	if config.MaxFreq >= float64(buf.SampleRate)/2 {
		return nil, fmt.Errorf("%w: maximum frequency must be below the audio Nyquist frequency", ErrInvalidFrequencyRange)
	}

	mono, err := toMono(buf)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidBuffer, err)
	}
	for _, sample := range mono {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
			return nil, fmt.Errorf("%w: samples must be finite", ErrInvalidBuffer)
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

	type activeNote struct {
		event domain.NoteEvent
		count int
	}
	notes := make([]activeNote, 0)
	duration := float64(len(mono)) / float64(buf.SampleRate)

	for start := 0; start+config.WindowSize <= len(mono); start += config.HopSize {
		estimate, err := detector.Detect(mono[start:start+config.WindowSize], buf.SampleRate)
		if err != nil {
			return nil, err
		}
		if estimate.Status != domain.StatusValid ||
			estimate.Magnitude < config.MinMagnitude ||
			estimate.Frequency < config.MinFreq ||
			estimate.Frequency > config.MaxFreq {
			continue
		}

		noteName, midiKey := domain.FreqTomMIDINote(estimate.Frequency)
		if noteName == "N/A" {
			continue
		}
		startTime := float64(start) / float64(buf.SampleRate)
		endTime := min(duration, float64(start+config.WindowSize)/float64(buf.SampleRate))
		if len(notes) > 0 {
			last := &notes[len(notes)-1]
			if last.event.MIDIKey == midiKey && startTime <= last.event.StartTime+last.event.Duration {
				last.event.Frequency = (last.event.Frequency*float64(last.count) + estimate.Frequency) / float64(last.count+1)
				last.event.Magnitude = max(last.event.Magnitude, estimate.Magnitude)
				last.event.Confidence = (last.event.Confidence*float64(last.count) + estimate.Confidence) / float64(last.count+1)
				last.count++
				last.event.Duration = endTime - last.event.StartTime
				continue
			}
		}
		notes = append(notes, activeNote{
			event: domain.NoteEvent{
				StartTime:  startTime,
				Duration:   endTime - startTime,
				Frequency:  estimate.Frequency,
				NoteName:   noteName,
				MIDIKey:    midiKey,
				Magnitude:  estimate.Magnitude,
				Confidence: estimate.Confidence,
			},
			count: 1,
		})
	}

	events := make([]domain.NoteEvent, len(notes))
	for i := range notes {
		events[i] = notes[i].event
	}
	return events, nil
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
