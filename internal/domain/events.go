package domain

import (
	"math"
	"strconv"
)

type NoteEvent struct {
	StartTime  float64 `json:"start_time"`
	Duration   float64 `json:"duration"`
	Frequency  float64 `json:"frequency"`
	NoteName   string  `json:"note_name"`
	MIDIKey    int     `json:"midi_key"`
	Magnitude  float64 `json:"magnitude"`
	Confidence float64 `json:"confidence"`
}

func FreqTomMIDINote(freq float64) (string, int) {
	if freq < 20.0 || math.IsNaN(freq) || math.IsInf(freq, 0) {
		return "N/A", 0
	}

	midiFloat := 69.0 + 12.0*math.Log2(freq/440.0)
	midiKey := int(math.Round(midiFloat))
	if midiKey < 0 || midiKey > 127 {
		return "N/A", 0
	}

	notes := []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	noteName := notes[(midiKey%12+12)%12]
	octave := (midiKey / 12) - 1

	return noteName + strconv.Itoa(octave), midiKey
}
