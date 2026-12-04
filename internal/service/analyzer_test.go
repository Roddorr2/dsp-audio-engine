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

	tests := []struct {
		name   string
		mutate func(*AnalysisConfig)
		want   error
	}{
		{"window size 0", func(c *AnalysisConfig) { c.WindowSize = 0 }, ErrInvalidWindowSize},
		{"window size 2", func(c *AnalysisConfig) { c.WindowSize = 2 }, ErrInvalidWindowSize},
		{"window non power of two", func(c *AnalysisConfig) { c.WindowSize = 1000 }, ErrInvalidWindowSize},
		{"hop size 0", func(c *AnalysisConfig) { c.HopSize = 0 }, ErrInvalidHopSize},
		{"hop > window", func(c *AnalysisConfig) { c.HopSize = c.WindowSize + 1 }, ErrInvalidHopSize},
		{"min >= max freq", func(c *AnalysisConfig) { c.MinFreq, c.MaxFreq = 1000, 500 }, ErrInvalidFrequencyRange},
		{"negative min freq", func(c *AnalysisConfig) { c.MinFreq = -10 }, ErrInvalidFrequencyRange},
		{"NaN max freq", func(c *AnalysisConfig) { c.MaxFreq = math.NaN() }, ErrInvalidFrequencyRange},
		{"invalid method", func(c *AnalysisConfig) { c.Method = "yin" }, ErrInvalidMethod},
		{"invalid window", func(c *AnalysisConfig) { c.Window = "bartlett" }, ErrInvalidWindow},
		{"HPS harmonics < 2", func(c *AnalysisConfig) { c.Method = MethodHPS; c.Harmonics = 1 }, ErrInvalidHarmonics},
		{"negative min magnitude", func(c *AnalysisConfig) { c.MinMagnitude = -0.1 }, ErrInvalidThreshold},
		{"NaN min magnitude", func(c *AnalysisConfig) { c.MinMagnitude = math.NaN() }, ErrInvalidThreshold},
		{"confidence > 1", func(c *AnalysisConfig) { c.MinConfidence = 1.5 }, ErrInvalidThreshold},
		{"negative min note frames", func(c *AnalysisConfig) { c.MinNoteFrames = -1 }, ErrInvalidTemporalFilter},
		{"negative max gap frames", func(c *AnalysisConfig) { c.MaxGapFrames = -1 }, ErrInvalidTemporalFilter},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultAnalysisConfig()
			tc.mutate(&cfg)
			if err := cfg.Validate(); !errors.Is(err, tc.want) {
				t.Fatalf("Validate() error = %v, want %v", err, tc.want)
			}
		})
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
	cases := []struct {
		name string
		buf  *domain.AudioBuffer
		want error
	}{
		{"nil buffer", nil, ErrInvalidBuffer},
		{"non-positive sample rate", &domain.AudioBuffer{SampleRate: 0, Channels: 1}, ErrInvalidBuffer},
		{"non-positive channels", &domain.AudioBuffer{SampleRate: 8192, Channels: 0}, ErrInvalidBuffer},
		{"incomplete channel frame", &domain.AudioBuffer{SampleRate: 8192, Channels: 2, Samples: []float32{0, 1, 2}}, ErrInvalidBuffer},
		{"NaN sample", &domain.AudioBuffer{SampleRate: 8192, Channels: 1, Samples: []float32{float32(math.NaN())}}, ErrInvalidBuffer},
		{"maxFreq >= Nyquist", &domain.AudioBuffer{SampleRate: 4000, Channels: 1, Samples: make([]float32, 1024)}, ErrInvalidFrequencyRange},
	}
	svc := NewAudioService()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.AnalyzeStream(tc.buf, config); !errors.Is(err, tc.want) {
				t.Fatalf("AnalyzeStream() error = %v, want %v", err, tc.want)
			}
		})
	}
}

// STFT-01, STFT-02, STFT-03 / US-08 Scenario 2
func TestAnalyzeFramesTimestampsAndTailHandling(t *testing.T) {
	const sampleRate = 44100
	cfg := DefaultAnalysisConfig()
	cfg.WindowSize = 4096
	cfg.HopSize = 2048
	cfg.Method = MethodPeak

	svc := NewAudioService()

	// Shorter than WindowSize -> 0 frames.
	shortBuf := &domain.AudioBuffer{SampleRate: sampleRate, Channels: 1, Samples: make([]float32, 2048)}
	frames, err := svc.AnalyzeFrames(shortBuf, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 0 {
		t.Fatalf("short buffer frames = %d, want 0", len(frames))
	}

	// Exactly WindowSize -> 1 frame at t=0.
	exactBuf := &domain.AudioBuffer{SampleRate: sampleRate, Channels: 1, Samples: make([]float32, 4096)}
	frames, err = svc.AnalyzeFrames(exactBuf, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].Timestamp != 0 {
		t.Fatalf("exact buffer frames = %+v, want 1 frame at t=0", frames)
	}

	// 4 complete frames plus an incomplete 500-sample tail -> exactly 4 frames with t_k = (k*H)/44100.
	multiBuf := &domain.AudioBuffer{
		SampleRate: sampleRate,
		Channels:   1,
		Samples:    make([]float32, 4096+3*2048+500),
	}
	frames, err = svc.AnalyzeFrames(multiBuf, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 {
		t.Fatalf("len(frames) = %d, want 4", len(frames))
	}
	for k, frame := range frames {
		wantTS := float64(k*2048) / float64(sampleRate)
		if math.Abs(frame.Timestamp-wantTS) > 1e-12 {
			t.Fatalf("frame[%d].Timestamp = %.12f, want %.12f", k, frame.Timestamp, wantTS)
		}
	}
}

// RF-10 / STFT-06 / NOTE-03 / NOTE-08
func TestAnalyzeStreamTemporalStabilizationAndTransitions(t *testing.T) {
	const sampleRate = 8192
	svc := NewAudioService()

	t.Run("suppresses brief spurious burst below MinNoteFrames", func(t *testing.T) {
		// 1-window burst of A4 surrounded by silence with HopSize == WindowSize (1 frame only).
		samples := make([]float32, sampleRate)
		for i := 2048; i < 3072; i++ {
			samples[i] = float32(math.Sin(2 * math.Pi * 440 * float64(i) / sampleRate))
		}
		cfg := testConfig()
		cfg.WindowSize = 1024
		cfg.HopSize = 1024
		cfg.MinNoteFrames = 2
		cfg.MaxGapFrames = 0

		events, err := svc.AnalyzeStream(&domain.AudioBuffer{SampleRate: sampleRate, Channels: 1, Samples: samples}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 0 {
			t.Fatalf("expected isolated single-frame burst to be suppressed, got %+v", events)
		}
	})

	t.Run("bridges single-frame glitch inside sustained note", func(t *testing.T) {
		// 1s of A4 (8 frames at WindowSize=1024, HopSize=1024) with frame 3 replaced by silence/glitch.
		samples := make([]float32, sampleRate)
		for i := range samples {
			if i >= 3072 && i < 4096 {
				// Single-frame spurious pitch glitch (C5)
				samples[i] = float32(math.Sin(2 * math.Pi * 523.25 * float64(i) / sampleRate))
				continue
			}
			samples[i] = float32(math.Sin(2 * math.Pi * 440 * float64(i) / sampleRate))
		}
		cfg := testConfig()
		cfg.WindowSize = 1024
		cfg.HopSize = 1024
		cfg.MinNoteFrames = 2
		cfg.MaxGapFrames = 1

		events, err := svc.AnalyzeStream(&domain.AudioBuffer{SampleRate: sampleRate, Channels: 1, Samples: samples}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 1 || events[0].NoteName != "A4" {
			t.Fatalf("expected 1 stabilized A4 event bridging 1-frame glitch, got %+v", events)
		}
	})

	t.Run("separates A4 -> C5 -> A4 without merging non-contiguous A4 segments", func(t *testing.T) {
		// Three 0.5s segments: A4 (440 Hz), C5 (523.25 Hz), A4 (440 Hz).
		segLen := sampleRate / 2
		samples := make([]float32, segLen*3)
		freqs := []float64{440.0, 523.251131, 440.0}
		for sIdx, f := range freqs {
			for i := 0; i < segLen; i++ {
				samples[sIdx*segLen+i] = float32(math.Sin(2 * math.Pi * f * float64(i) / sampleRate))
			}
		}
		cfg := testConfig()
		cfg.MinNoteFrames = 2
		cfg.MaxGapFrames = 1

		events, err := svc.AnalyzeStream(&domain.AudioBuffer{SampleRate: sampleRate, Channels: 1, Samples: samples}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 3 || events[0].NoteName != "A4" || events[1].NoteName != "C5" || events[2].NoteName != "A4" {
			t.Fatalf("expected [A4, C5, A4], got %+v", events)
		}
	})

	t.Run("filters blocks below noise floor MinMagnitude and downmixes stereo", func(t *testing.T) {
		quiet := make([]float32, sampleRate*2) // stereo
		for i := 0; i < sampleRate; i++ {
			v := float32(0.0001 * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
			quiet[i*2] = v
			quiet[i*2+1] = v
		}
		cfg := testConfig()
		cfg.MinMagnitude = 5.0
		events, err := svc.AnalyzeStream(&domain.AudioBuffer{SampleRate: sampleRate, Channels: 2, Samples: quiet}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 0 {
			t.Fatalf("expected quiet audio below noise floor to produce 0 events, got %+v", events)
		}
	})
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
