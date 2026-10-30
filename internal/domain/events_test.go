package domain

import (
	"math"
	"testing"
)

func TestFreqTomMIDINote(t *testing.T) {
	tests := []struct {
		frequency float64
		name      string
		midi      int
	}{
		{frequency: 440, name: "A4", midi: 69},
		{frequency: 261.625565, name: "C4", midi: 60},
		{frequency: 20, name: "D#0", midi: 15},
		{frequency: 19, name: "N/A", midi: 0},
		{frequency: math.NaN(), name: "N/A", midi: 0},
		{frequency: math.Inf(1), name: "N/A", midi: 0},
		{frequency: 1e30, name: "N/A", midi: 0},
	}
	for _, tt := range tests {
		name, midi := FreqTomMIDINote(tt.frequency)
		if name != tt.name || midi != tt.midi {
			t.Errorf("FreqTomMIDINote(%v) = (%q, %d), want (%q, %d)",
				tt.frequency, name, midi, tt.name, tt.midi)
		}
	}
}

func TestAudioBufferDuration(t *testing.T) {
	tests := []struct {
		name     string
		buffer   *AudioBuffer
		duration float64
	}{
		{name: "mono", buffer: &AudioBuffer{SampleRate: 4, Channels: 1, Samples: make([]float32, 8)}, duration: 2},
		{name: "stereo", buffer: &AudioBuffer{SampleRate: 4, Channels: 2, Samples: make([]float32, 16)}, duration: 2},
		{name: "zero sample rate", buffer: &AudioBuffer{Channels: 1}, duration: 0},
		{name: "negative channels", buffer: &AudioBuffer{SampleRate: 4, Channels: -1}, duration: 0},
		{name: "nil buffer", buffer: nil, duration: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.buffer.Duration(); got != tt.duration {
				t.Fatalf("Duration() = %v, want %v", got, tt.duration)
			}
		})
	}
}
