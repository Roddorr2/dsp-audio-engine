package benchmark

import (
	"fmt"
	"math"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/generator"
)

// PureToneDataset builds a deterministic dataset of count pure sine waves
// logarithmically spaced across [minFreq, maxFreq] Hz, each of exact length
// windowSize samples at sampleRate Hz.
//
// Logarithmic frequency spacing distributes cases evenly in perceptual pitch
// (cents / octaves) across the evaluated range.
//
// Complexity: O(count * windowSize) time and space.
func PureToneDataset(count int, minFreq, maxFreq float64, sampleRate, windowSize int, amplitude float64) ([]EvalCase, error) {
	freqs, duration, err := sweepFrequencies(count, minFreq, maxFreq, sampleRate, windowSize)
	if err != nil {
		return nil, err
	}
	cases := make([]EvalCase, 0, count)
	for i, freq := range freqs {
		buf, err := generator.SineWave(freq, sampleRate, duration, amplitude)
		if err != nil {
			return nil, err
		}
		cases = append(cases, EvalCase{
			Name:    fmt.Sprintf("sine_%02d_%.2fHz", i+1, freq),
			TruthHz: freq,
			Buffer:  buf,
		})
	}
	return cases, nil
}

// HarmonicDataset builds a deterministic dataset of count periodic harmonic
// waves logarithmically spaced across [minFreq, maxFreq] Hz with the supplied
// harmonic weights, each of exact length windowSize samples.
//
// Complexity: O(count * windowSize * len(weights)) time and O(count * windowSize) space.
func HarmonicDataset(count int, minFreq, maxFreq float64, weights []float64, sampleRate, windowSize int, amplitude float64) ([]EvalCase, error) {
	freqs, duration, err := sweepFrequencies(count, minFreq, maxFreq, sampleRate, windowSize)
	if err != nil {
		return nil, err
	}
	cases := make([]EvalCase, 0, count)
	for i, freq := range freqs {
		buf, err := generator.HarmonicWave(freq, weights, sampleRate, duration, amplitude)
		if err != nil {
			return nil, err
		}
		cases = append(cases, EvalCase{
			Name:    fmt.Sprintf("harmonic_%02d_%.2fHz", i+1, freq),
			TruthHz: freq,
			Buffer:  buf,
		})
	}
	return cases, nil
}

// NoisyDataset derives a deterministic noisy copy of base by mixing each case's
// buffer with zero-mean Gaussian white noise at snrDB using a per-case seed
// deterministically derived from seed.
//
// Complexity: O(sum(len(case.Buffer.Samples))) time and space.
func NoisyDataset(base []EvalCase, snrDB float64, seed int64) ([]EvalCase, error) {
	if len(base) == 0 {
		return nil, fmt.Errorf("%w: base dataset must not be empty", ErrInvalidDataset)
	}
	noisy := make([]EvalCase, len(base))
	for i, tc := range base {
		caseSeed := seed + int64(i)*7919
		mixed, err := generator.MixWithSNR(tc.Buffer, snrDB, caseSeed)
		if err != nil {
			return nil, fmt.Errorf("noisy case %d (%q): %w", i, tc.Name, err)
		}
		noisy[i] = EvalCase{
			Name:    fmt.Sprintf("%s_snr%.0fdB", tc.Name, snrDB),
			TruthHz: tc.TruthHz,
			Buffer:  mixed,
		}
	}
	return noisy, nil
}

func sweepFrequencies(count int, minFreq, maxFreq float64, sampleRate, windowSize int) ([]float64, float64, error) {
	if count < 1 {
		return nil, 0, fmt.Errorf("%w: count must be at least 1", ErrInvalidDataset)
	}
	if sampleRate <= 0 {
		return nil, 0, generator.ErrInvalidSampleRate
	}
	if windowSize < 4 || windowSize&(windowSize-1) != 0 {
		return nil, 0, fmt.Errorf("%w: window size must be a power of two >= 4", ErrInvalidDataset)
	}
	if !finite(minFreq) || !finite(maxFreq) || minFreq <= 0 || maxFreq < minFreq {
		return nil, 0, ErrInvalidFrequency
	}
	if count > 1 && maxFreq <= minFreq {
		return nil, 0, ErrInvalidFrequency
	}

	freqs := make([]float64, count)
	if count == 1 {
		freqs[0] = minFreq
	} else {
		ratio := maxFreq / minFreq
		for i := 0; i < count; i++ {
			t := float64(i) / float64(count-1)
			freqs[i] = minFreq * math.Pow(ratio, t)
		}
	}
	duration := float64(windowSize) / float64(sampleRate)
	return freqs, duration, nil
}
