package dsp

import (
	"errors"
	"math"
	"math/cmplx"
	"sync"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

var (
	// ErrInvalidPitchConfig indicates inconsistent or out-of-range pitch detector settings.
	ErrInvalidPitchConfig = errors.New("invalid pitch detector configuration")
	// ErrInvalidPitchFrame indicates a frame that is shorter than four samples or not a power of two.
	ErrInvalidPitchFrame = errors.New("pitch detector requires a power-of-two frame of at least four samples")
	// ErrInvalidPitchInput indicates a NaN or infinite sample value in the input frame.
	ErrInvalidPitchInput = errors.New("pitch detector input contains a non-finite sample")
)

const defaultSilenceThreshold = 1e-6

// pitchWorkspace holds reusable per-frame scratch buffers managed via sync.Pool
// so repeated STFT pitch estimations perform O(1) steady-state heap allocations (RNF-02).
type pitchWorkspace struct {
	spectrum   []complex128
	magnitudes []float64
	scores     []float64
	marked     []bool
}

var workspacePool = sync.Pool{
	New: func() any {
		return &pitchWorkspace{}
	},
}

func acquireWorkspace(n int) *pitchWorkspace {
	ws := workspacePool.Get().(*pitchWorkspace)
	halfN := n / 2
	if cap(ws.spectrum) < n {
		ws.spectrum = make([]complex128, n)
	} else {
		ws.spectrum = ws.spectrum[:n]
	}
	if cap(ws.magnitudes) < halfN {
		ws.magnitudes = make([]float64, halfN)
	} else {
		ws.magnitudes = ws.magnitudes[:halfN]
	}
	if cap(ws.scores) < halfN {
		ws.scores = make([]float64, halfN)
	} else {
		ws.scores = ws.scores[:halfN]
	}
	if cap(ws.marked) < halfN {
		ws.marked = make([]bool, halfN)
	} else {
		ws.marked = ws.marked[:halfN]
	}
	return ws
}

func releaseWorkspace(ws *pitchWorkspace) {
	workspacePool.Put(ws)
}

// HPSDetector estimates fundamental frequency using the Harmonic Product
// Spectrum (HPS) with parabolic log-score refinement (RF-07 / US-05).
type HPSDetector struct {
	Window           WindowType
	MinFreq          float64
	MaxFreq          float64
	Harmonics        int
	MinConfidence    float64
	SilenceThreshold float64
}

// PeakDetector estimates fundamental frequency via spectral peak picking with
// log-magnitude parabolic inter-bin interpolation (RF-07 / US-06).
type PeakDetector struct {
	Window           WindowType
	MinFreq          float64
	MaxFreq          float64
	MinConfidence    float64
	SilenceThreshold float64
}

var (
	_ domain.PitchDetector = HPSDetector{}
	_ domain.PitchDetector = PeakDetector{}
)

// Detect estimates the fundamental frequency of a normalized audio frame using HPS.
//
// Complexity: O(N log N) time and O(1) steady-state heap allocations via sync.Pool,
// where N = len(samples).
func (d HPSDetector) Detect(samples []float32, sampleRate int) (domain.PitchEstimate, error) {
	if d.Harmonics < 2 {
		return domain.PitchEstimate{}, ErrInvalidPitchConfig
	}
	return detectPitch(samples, sampleRate, d.Window, d.MinFreq, d.MaxFreq,
		d.MinConfidence, d.SilenceThreshold, d.Harmonics)
}

// Detect estimates the fundamental frequency of a normalized audio frame using
// peak detection with parabolic interpolation.
//
// Complexity: O(N log N) time and O(1) steady-state heap allocations via sync.Pool,
// where N = len(samples).
func (d PeakDetector) Detect(samples []float32, sampleRate int) (domain.PitchEstimate, error) {
	return detectPitch(samples, sampleRate, d.Window, d.MinFreq, d.MaxFreq,
		d.MinConfidence, d.SilenceThreshold, 1)
}

func detectPitch(samples []float32, sampleRate int, window WindowType, minFreq, maxFreq, minConfidence, silenceThreshold float64, harmonics int) (domain.PitchEstimate, error) {
	if sampleRate <= 0 || !finite(minFreq) || !finite(maxFreq) ||
		minFreq <= 0 || maxFreq <= minFreq || maxFreq >= float64(sampleRate)/2 ||
		!finite(minConfidence) || minConfidence < 0 || minConfidence > 1 ||
		!finite(silenceThreshold) || silenceThreshold < 0 {
		return domain.PitchEstimate{}, ErrInvalidPitchConfig
	}
	n := len(samples)
	if n < 4 || n&(n-1) != 0 {
		return domain.PitchEstimate{}, ErrInvalidPitchFrame
	}

	var sumSquares float64
	for _, sample := range samples {
		value := float64(sample)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return domain.PitchEstimate{}, ErrInvalidPitchInput
		}
		sumSquares += value * value
	}
	rms := math.Sqrt(sumSquares / float64(n))
	if silenceThreshold == 0 {
		silenceThreshold = defaultSilenceThreshold
	}
	if rms <= silenceThreshold {
		return domain.PitchEstimate{Status: domain.StatusSilence}, nil
	}

	ws := acquireWorkspace(n)
	defer releaseWorkspace(ws)

	if err := ApplyWindowInto(ws.spectrum, samples, window); err != nil {
		return domain.PitchEstimate{}, err
	}
	if err := FFT(ws.spectrum); err != nil {
		return domain.PitchEstimate{}, err
	}

	maxMagnitude, totalMagnitude := computeMagnitudes(ws.spectrum, ws.magnitudes)
	if maxMagnitude <= 1e-12 || totalMagnitude <= 0 {
		return domain.PitchEstimate{Status: domain.StatusUnvoiced}, nil
	}

	var frequency, magnitude float64
	if harmonics > 1 {
		frequency, magnitude = detectPitchHPSFromMagnitudes(ws.magnitudes, maxMagnitude, ws.scores, n, sampleRate, harmonics, minFreq, maxFreq)
	} else {
		frequency, magnitude = detectPitchPeakFromMagnitudes(ws.magnitudes, n, sampleRate, minFreq, maxFreq)
	}
	if frequency <= 0 || magnitude <= 0 {
		return domain.PitchEstimate{Status: domain.StatusUnvoiced}, nil
	}

	confidence := spectralConfidenceFromMagnitudes(ws.magnitudes, totalMagnitude, ws.marked, n, sampleRate, frequency, harmonics)
	status := domain.StatusValid
	if confidence < minConfidence {
		status = domain.StatusUnvoiced
	}
	return domain.PitchEstimate{
		Frequency:  frequency,
		Confidence: confidence,
		Magnitude:  magnitude,
		Status:     status,
	}, nil
}

// DetectPitchHPS estimates the fundamental frequency (Hz) and associated spectral
// magnitude from a precomputed FFT spectrum using HPS across [60 Hz, Nyquist).
//
// Complexity: O(N) time and O(N) space where N = len(spectrum).
func DetectPitchHPS(spectrum []complex128, sampleRate int, harmonics int) (float64, float64) {
	return DetectPitchHPSInRange(spectrum, sampleRate, harmonics, 60, float64(sampleRate)/2)
}

// DetectPitchHPSInRange estimates the fundamental frequency (Hz) and associated
// spectral magnitude from a precomputed FFT spectrum using log-domain HPS
// constrained to [minFreq, maxFreq] Hz.
//
// Complexity: O(N) time and O(N) space where N = len(spectrum).
func DetectPitchHPSInRange(spectrum []complex128, sampleRate, harmonics int, minFreq, maxFreq float64) (float64, float64) {
	n := len(spectrum)
	if n < 4 || sampleRate <= 0 || harmonics < 2 || !finite(minFreq) || !finite(maxFreq) || minFreq <= 0 || maxFreq <= minFreq {
		return 0, 0
	}
	ws := acquireWorkspace(n)
	defer releaseWorkspace(ws)

	maxMagnitude, _ := computeMagnitudes(spectrum, ws.magnitudes)
	if maxMagnitude <= 1e-12 {
		return 0, 0
	}
	return detectPitchHPSFromMagnitudes(ws.magnitudes, maxMagnitude, ws.scores, n, sampleRate, harmonics, minFreq, maxFreq)
}

// DetectPitchPeak estimates the fundamental frequency (Hz) and peak spectral
// magnitude from a precomputed FFT spectrum within [minFreq, maxFreq] Hz using
// log-magnitude parabolic inter-bin interpolation (RF-07 / US-06).
//
// Complexity: O(N) time and O(1) steady-state heap allocations via sync.Pool,
// where N = len(spectrum).
func DetectPitchPeak(spectrum []complex128, sampleRate int, minFreq, maxFreq float64) (float64, float64) {
	n := len(spectrum)
	if n < 4 || sampleRate <= 0 || !finite(minFreq) || !finite(maxFreq) || minFreq <= 0 || maxFreq <= minFreq {
		return 0, 0
	}
	ws := acquireWorkspace(n)
	defer releaseWorkspace(ws)

	maxMagnitude, _ := computeMagnitudes(spectrum, ws.magnitudes)
	if maxMagnitude <= 1e-12 {
		return 0, 0
	}
	return detectPitchPeakFromMagnitudes(ws.magnitudes, n, sampleRate, minFreq, maxFreq)
}

func computeMagnitudes(spectrum []complex128, magnitudes []float64) (maxMagnitude, totalMagnitude float64) {
	for i := range magnitudes {
		mag := cmplx.Abs(spectrum[i])
		magnitudes[i] = mag
		totalMagnitude += mag
		if mag > maxMagnitude {
			maxMagnitude = mag
		}
	}
	return maxMagnitude, totalMagnitude
}

func detectPitchHPSFromMagnitudes(magnitudes []float64, maxMagnitude float64, scores []float64, n, sampleRate, harmonics int, minFreq, maxFreq float64) (float64, float64) {
	halfN := len(magnitudes)
	hpsLen := halfN / harmonics
	if hpsLen < 3 {
		return 0, 0
	}

	binResolution := float64(sampleRate) / float64(n)
	minBin := max(1, int(math.Ceil(minFreq/binResolution)))
	maxBin := min(hpsLen-2, int(math.Floor(maxFreq/binResolution)))
	if minBin > maxBin {
		return 0, 0
	}

	floorMag := maxMagnitude * 1e-12
	bestBin := -1
	bestScore := math.Inf(-1)
	for bin := minBin - 1; bin <= maxBin+1; bin++ {
		score := 0.0
		for harmonic := 1; harmonic <= harmonics; harmonic++ {
			magnitude := magnitudes[bin*harmonic]
			if magnitude < floorMag {
				magnitude = floorMag
			}
			score += math.Log(magnitude)
		}
		scores[bin] = score
		if bin >= minBin && bin <= maxBin && score > bestScore {
			bestScore = score
			bestBin = bin
		}
	}
	if bestBin < 0 {
		return 0, 0
	}

	harmonicSupport := 0
	peakHarmonicMag := magnitudes[bestBin]
	for harmonic := 1; harmonic <= harmonics; harmonic++ {
		hMag := magnitudes[bestBin*harmonic]
		if hMag >= maxMagnitude*0.01 {
			harmonicSupport++
		}
		if hMag > peakHarmonicMag {
			peakHarmonicMag = hMag
		}
	}
	if harmonicSupport < 2 {
		return detectPitchPeakFromMagnitudes(magnitudes, n, sampleRate, minFreq, maxFreq)
	}

	delta := parabolicOffset(scores[bestBin-1], scores[bestBin], scores[bestBin+1])
	frequency := (float64(bestBin) + delta) * binResolution
	reportedMag := magnitudes[bestBin]
	if reportedMag < maxMagnitude*0.01 {
		// Missing-fundamental fallback (HPS-05): report supporting harmonic energy
		// so valid missing-fundamental detections are not rejected as silence.
		reportedMag = peakHarmonicMag
	}
	return frequency, reportedMag
}

func detectPitchPeakFromMagnitudes(magnitudes []float64, n, sampleRate int, minFreq, maxFreq float64) (float64, float64) {
	halfN := len(magnitudes)
	binResolution := float64(sampleRate) / float64(n)
	minBin := max(1, int(math.Ceil(minFreq/binResolution)))
	maxBin := min(halfN-2, int(math.Floor(maxFreq/binResolution)))
	if minBin > maxBin {
		return 0, 0
	}

	peakBin := minBin
	for bin := minBin + 1; bin <= maxBin; bin++ {
		if magnitudes[bin] > magnitudes[peakBin] {
			peakBin = bin
		}
	}
	magnitude := magnitudes[peakBin]
	if magnitude <= 1e-12 {
		return 0, 0
	}

	left := math.Log(max(magnitudes[peakBin-1], 1e-12))
	center := math.Log(magnitude)
	right := math.Log(max(magnitudes[peakBin+1], 1e-12))
	delta := parabolicOffset(left, center, right)
	return (float64(peakBin) + delta) * binResolution, magnitude
}

// parabolicOffset computes the fractional bin displacement delta in [-0.5, 0.5]
// of a quadratic fitted through (k-1, left), (k, center), and (k+1, right).
// Returns 0 when the points do not form a concave-down local maximum (PITCH-03).
//
// Complexity: O(1) time and space.
func parabolicOffset(left, center, right float64) float64 {
	denominator := left - 2*center + right
	if denominator >= -1e-12 {
		return 0
	}
	offset := 0.5 * (left - right) / denominator
	return max(-0.5, min(0.5, offset))
}

func spectralConfidenceFromMagnitudes(magnitudes []float64, total float64, marked []bool, n, sampleRate int, frequency float64, harmonics int) float64 {
	halfN := len(magnitudes)
	if halfN == 0 || harmonics < 1 || total <= 0 {
		return 0
	}
	clear(marked)

	fundamentalBin := int(math.Round(frequency * float64(n) / float64(sampleRate)))
	if fundamentalBin < 1 {
		fundamentalBin = 1
	}
	maxHarmonics := min(harmonics, (halfN-1)/fundamentalBin)
	if maxHarmonics < 1 {
		maxHarmonics = 1
	}
	for harmonic := 1; harmonic <= maxHarmonics; harmonic++ {
		bin := int(math.Round(frequency * float64(n) * float64(harmonic) / float64(sampleRate)))
		for offset := -1; offset <= 1; offset++ {
			index := bin + offset
			if index >= 0 && index < halfN {
				marked[index] = true
			}
		}
	}
	matched := 0.0
	for bin, selected := range marked {
		if selected {
			matched += magnitudes[bin]
		}
	}
	return max(0, min(1, matched/total))
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
