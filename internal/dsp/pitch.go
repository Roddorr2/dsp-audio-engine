package dsp

import (
	"errors"
	"math"
	"math/cmplx"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

var (
	ErrInvalidPitchConfig = errors.New("invalid pitch detector configuration")
	ErrInvalidPitchFrame  = errors.New("pitch detector requires a power-of-two frame of at least four samples")
	ErrInvalidPitchInput  = errors.New("pitch detector input contains a non-finite sample")
)

const defaultSilenceThreshold = 1e-6

type HPSDetector struct {
	Window           WindowType
	MinFreq          float64
	MaxFreq          float64
	Harmonics        int
	MinConfidence    float64
	SilenceThreshold float64
}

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

func (d HPSDetector) Detect(samples []float32, sampleRate int) (domain.PitchEstimate, error) {
	if d.Harmonics < 2 {
		return domain.PitchEstimate{}, ErrInvalidPitchConfig
	}
	return d.detect(samples, sampleRate, d.Harmonics)
}

func (d PeakDetector) Detect(samples []float32, sampleRate int) (domain.PitchEstimate, error) {
	return d.detect(samples, sampleRate, 1)
}

func (d HPSDetector) detect(samples []float32, sampleRate, harmonics int) (domain.PitchEstimate, error) {
	return detectPitch(samples, sampleRate, d.Window, d.MinFreq, d.MaxFreq,
		d.MinConfidence, d.SilenceThreshold, harmonics)
}

func (d PeakDetector) detect(samples []float32, sampleRate, harmonics int) (domain.PitchEstimate, error) {
	return detectPitch(samples, sampleRate, d.Window, d.MinFreq, d.MaxFreq,
		d.MinConfidence, d.SilenceThreshold, harmonics)
}

func detectPitch(samples []float32, sampleRate int, window WindowType, minFreq, maxFreq, minConfidence, silenceThreshold float64, harmonics int) (domain.PitchEstimate, error) {
	if sampleRate <= 0 || !finite(minFreq) || !finite(maxFreq) ||
		minFreq <= 0 || maxFreq <= minFreq || maxFreq >= float64(sampleRate)/2 ||
		!finite(minConfidence) || minConfidence < 0 || minConfidence > 1 ||
		!finite(silenceThreshold) || silenceThreshold < 0 {
		return domain.PitchEstimate{}, ErrInvalidPitchConfig
	}
	if len(samples) < 4 || len(samples)&(len(samples)-1) != 0 {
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
	rms := math.Sqrt(sumSquares / float64(len(samples)))
	if silenceThreshold == 0 {
		silenceThreshold = defaultSilenceThreshold
	}
	if rms <= silenceThreshold {
		return domain.PitchEstimate{Status: domain.StatusSilence}, nil
	}

	spectrum, err := ApplyWindow(samples, window)
	if err != nil {
		return domain.PitchEstimate{}, err
	}
	if err := FFT(spectrum); err != nil {
		return domain.PitchEstimate{}, err
	}

	var frequency, magnitude float64
	if harmonics > 1 {
		frequency, magnitude = DetectPitchHPSInRange(spectrum, sampleRate, harmonics, minFreq, maxFreq)
	} else {
		frequency, magnitude = DetectPitchPeak(spectrum, sampleRate, minFreq, maxFreq)
	}
	if frequency <= 0 || magnitude <= 0 {
		return domain.PitchEstimate{Status: domain.StatusUnvoiced}, nil
	}

	confidence := spectralConfidence(spectrum, sampleRate, frequency, harmonics)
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

func DetectPitchHPS(spectrum []complex128, sampleRate int, harmonics int) (float64, float64) {
	return DetectPitchHPSInRange(spectrum, sampleRate, harmonics, 60, float64(sampleRate)/2)
}

func DetectPitchHPSInRange(spectrum []complex128, sampleRate, harmonics int, minFreq, maxFreq float64) (float64, float64) {
	n := len(spectrum)
	if n < 4 || sampleRate <= 0 || harmonics < 2 || minFreq <= 0 || maxFreq <= minFreq {
		return 0, 0
	}

	halfN := n / 2
	hpsLen := halfN / harmonics
	if hpsLen < 3 {
		return 0, 0
	}
	magnitudes := make([]float64, halfN)
	maxMagnitude := 0.0
	for i := range magnitudes {
		magnitudes[i] = cmplx.Abs(spectrum[i])
		if magnitudes[i] > maxMagnitude {
			maxMagnitude = magnitudes[i]
		}
	}
	if maxMagnitude <= 1e-12 {
		return 0, 0
	}

	binResolution := float64(sampleRate) / float64(n)
	minBin := max(1, int(math.Ceil(minFreq/binResolution)))
	maxBin := min(hpsLen-2, int(math.Floor(maxFreq/binResolution)))
	if minBin > maxBin {
		return 0, 0
	}

	bestBin := -1
	bestScore := math.Inf(-1)
	scores := make([]float64, hpsLen)
	for bin := minBin - 1; bin <= maxBin+1; bin++ {
		score := 0.0
		for harmonic := 1; harmonic <= harmonics; harmonic++ {
			magnitude := magnitudes[bin*harmonic]
			if magnitude < maxMagnitude*1e-12 {
				magnitude = maxMagnitude * 1e-12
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
	for harmonic := 1; harmonic <= harmonics; harmonic++ {
		if magnitudes[bestBin*harmonic] >= maxMagnitude*0.01 {
			harmonicSupport++
		}
	}
	if harmonicSupport < 2 {
		return DetectPitchPeak(spectrum, sampleRate, minFreq, maxFreq)
	}

	delta := parabolicOffset(scores[bestBin-1], scores[bestBin], scores[bestBin+1])
	frequency := (float64(bestBin) + delta) * binResolution
	return frequency, magnitudes[bestBin]
}

func DetectPitchPeak(spectrum []complex128, sampleRate int, minFreq, maxFreq float64) (float64, float64) {
	n := len(spectrum)
	if n < 3 || sampleRate <= 0 || minFreq <= 0 || maxFreq <= minFreq {
		return 0, 0
	}

	binResolution := float64(sampleRate) / float64(n)
	minBin := max(1, int(math.Ceil(minFreq/binResolution)))
	maxBin := min(n/2-2, int(math.Floor(maxFreq/binResolution)))
	if minBin > maxBin {
		return 0, 0
	}

	magnitudes := make([]float64, n/2)
	for i := range magnitudes {
		magnitudes[i] = cmplx.Abs(spectrum[i])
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

func parabolicOffset(left, center, right float64) float64 {
	denominator := left - 2*center + right
	if math.Abs(denominator) < 1e-12 {
		return 0
	}
	offset := 0.5 * (left - right) / denominator
	return max(-0.5, min(0.5, offset))
}

func spectralConfidence(spectrum []complex128, sampleRate int, frequency float64, harmonics int) float64 {
	halfN := len(spectrum) / 2
	if halfN == 0 || harmonics < 1 {
		return 0
	}
	magnitudes := make([]float64, halfN)
	total := 0.0
	for bin := range magnitudes {
		magnitudes[bin] = cmplx.Abs(spectrum[bin])
		total += magnitudes[bin]
	}
	if total <= 0 {
		return 0
	}

	marked := make([]bool, halfN)
	fundamentalBin := int(math.Round(frequency * float64(len(spectrum)) / float64(sampleRate)))
	if fundamentalBin < 1 {
		fundamentalBin = 1
	}
	maxHarmonics := min(harmonics, (halfN-1)/fundamentalBin)
	if maxHarmonics < 1 {
		maxHarmonics = 1
	}
	for harmonic := 1; harmonic <= maxHarmonics; harmonic++ {
		bin := int(math.Round(frequency * float64(len(spectrum)) * float64(harmonic) / float64(sampleRate)))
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
