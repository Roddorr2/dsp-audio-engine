package domain

// PitchStatus classifies the outcome of a pitch detector.
type PitchStatus string

const (
	StatusSilence  PitchStatus = "silence"
	StatusUnvoiced PitchStatus = "unvoiced"
	StatusValid    PitchStatus = "valid"
)

// PitchEstimate contains the pitch detector result for one audio frame.
type PitchEstimate struct {
	Frequency  float64     `json:"frequency"`
	Confidence float64     `json:"confidence"`
	Magnitude  float64     `json:"magnitude"`
	Status     PitchStatus `json:"status"`
}

// PitchDetector estimates the fundamental frequency of a normalized audio frame.
type PitchDetector interface {
	Detect(samples []float32, sampleRate int) (PitchEstimate, error)
}
