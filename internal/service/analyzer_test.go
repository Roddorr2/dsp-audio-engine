package service

import (
	"errors"
	"math"
	"testing"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
)

func TestAnalysisConfigValidation(t *testing.T) {
	config := DefaultAnalysisConfig()
	if err := config.Validate(); err != nil {
		t.Fatalf("default configuration is invalid: %v", err)
	}
	config.MinFreq, config.MaxFreq = 1000, 500
	if err := config.Validate(); !errors.Is(err, ErrInvalidFrequencyRange) {
		t.Fatalf("invalid frequency range error = %v, want %v", err, ErrInvalidFrequencyRange)
	}
}

func TestAnalyzeStreamGroupsSustainedNote(t *testing.T) {
	const sampleRate = 8192
	buffer := sineBuffer(sampleRate, 1, 440)
	config := testConfig()
	events, err := NewAudioService().AnalyzeStream(buffer, config)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want one sustained note: %+v", len(events), events)
	}
	if events[0].NoteName != "A4" || events[0].MIDIKey != 69 {
		t.Fatalf("unexpected note: %+v", events[0])
	}
	if math.Abs(events[0].StartTime) > 1e-9 || math.Abs(events[0].Duration-1) > 1e-9 {
		t.Fatalf("unexpected note timing: %+v", events[0])
	}
}

func TestAnalyzeStreamSplitsNotesAroundSilence(t *testing.T) {
	const sampleRate = 8192
	buffer := &domain.AudioBuffer{SampleRate: sampleRate, Channels: 1}
	for i := 0; i < sampleRate*13/10; i++ {
		seconds := float64(i) / sampleRate
		if seconds < 0.5 || seconds >= 0.8 {
			buffer.Samples = append(buffer.Samples, float32(math.Sin(2*math.Pi*440*seconds)))
		} else {
			buffer.Samples = append(buffer.Samples, 0)
		}
	}
	events, err := NewAudioService().AnalyzeStream(buffer, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want two notes separated by silence: %+v", len(events), events)
	}
}

func TestAnalyzeStreamRejectsInvalidBuffer(t *testing.T) {
	config := testConfig()
	_, err := NewAudioService().AnalyzeStream(&domain.AudioBuffer{
		SampleRate: 8192,
		Channels:   2,
		Samples:    []float32{0, 1, 2},
	}, config)
	if err == nil {
		t.Fatal("incomplete channel frame was accepted")
	}
}

func testConfig() AnalysisConfig {
	return AnalysisConfig{
		WindowSize:    1024,
		HopSize:       256,
		MinFreq:       65,
		MaxFreq:       2000,
		Method:        MethodPeak,
		Window:        dsp.WindowHann,
		Harmonics:     4,
		MinMagnitude:  0.01,
		MinConfidence: 0.1,
	}
}

func sineBuffer(sampleRate, durationSeconds int, frequency float64) *domain.AudioBuffer {
	samples := make([]float32, sampleRate*durationSeconds)
	for i := range samples {
		samples[i] = float32(math.Sin(2 * math.Pi * frequency * float64(i) / float64(sampleRate)))
	}
	return &domain.AudioBuffer{SampleRate: sampleRate, Channels: 1, Samples: samples}
}
