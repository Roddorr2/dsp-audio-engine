// Package domain defines the core audio, pitch, and musical event models.
package domain

import (
	"math"
	"strconv"
)

// NoteEvent represents a contiguous musical note segment extracted from audio.
type NoteEvent struct {
	StartTime  float64 `json:"start_time"`
	Duration   float64 `json:"duration"`
	Frequency  float64 `json:"frequency"`
	NoteName   string  `json:"note_name"`
	MIDIKey    int     `json:"midi_key"`
	Magnitude  float64 `json:"magnitude"`
	Confidence float64 `json:"confidence"`
}

var midiNoteNames = func() [128]string {
	notes := [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	var table [128]string
	for midiKey := 0; midiKey < 128; midiKey++ {
		table[midiKey] = notes[midiKey%12] + strconv.Itoa((midiKey/12)-1)
	}
	return table
}()

// FreqTomMIDINote maps a valid fundamental frequency (>= 20 Hz) to its standard
// equal-tempered note name (A4 = 440 Hz) and MIDI note number in [0, 127].
// Returns ("N/A", 0) for out-of-range or non-finite frequencies.
//
// Complexity: O(1) time and O(1) space (zero heap allocations).
func FreqTomMIDINote(freq float64) (string, int) {
	if freq < 20.0 || math.IsNaN(freq) || math.IsInf(freq, 0) {
		return "N/A", 0
	}

	midiFloat := 69.0 + 12.0*math.Log2(freq/440.0)
	midiKey := int(math.Round(midiFloat))
	if midiKey < 0 || midiKey > 127 {
		return "N/A", 0
	}

	return midiNoteNames[midiKey], midiKey
}
