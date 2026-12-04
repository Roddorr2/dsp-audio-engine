// Package generator synthesizes deterministic digital audio reference signals
// for analytical verification and benchmarking of the DSP engine (RF-12 / US-02).
//
// All generators produce normalized mono float32 AudioBuffers compatible with
// the core DSP pipeline without external dependencies.
package generator

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

// MaxSamples bounds the maximum number of samples a single synthesis call may
// allocate to prevent out-of-memory failures on invalid durations (GEN-05).
const MaxSamples = 100_000_000

const pcgSeedStream uint64 = 0x9e3779b97f4a7c15

var (
	// ErrInvalidSampleRate indicates a non-positive sampling frequency.
	ErrInvalidSampleRate = errors.New("sample rate must be positive")
	// ErrInvalidDuration indicates a non-finite, non-positive, or sub-sample duration.
	ErrInvalidDuration = errors.New("duration must be finite and positive")
	// ErrInvalidFrequency indicates a non-finite, non-positive, or aliasing frequency.
	ErrInvalidFrequency = errors.New("frequency must be finite, positive, and below Nyquist")
	// ErrInvalidAmplitude indicates a non-finite amplitude outside (0, 1].
	ErrInvalidAmplitude = errors.New("amplitude must be finite and in (0, 1]")
	// ErrInvalidHarmonics indicates empty, negative, non-finite, or all-zero harmonic weights.
	ErrInvalidHarmonics = errors.New("harmonic weights must be non-empty, finite, non-negative, and have at least one positive entry")
	// ErrInvalidChirpMode indicates an unsupported frequency sweep trajectory.
	ErrInvalidChirpMode = errors.New("unsupported chirp sweep mode")
	// ErrInvalidSNR indicates a non-finite signal-to-noise ratio.
	ErrInvalidSNR = errors.New("SNR must be finite")
	// ErrBufferTooLarge indicates the requested signal exceeds MaxSamples.
	ErrBufferTooLarge = errors.New("requested signal exceeds maximum allowed sample count")
	// ErrInvalidBuffer indicates a nil, empty, non-mono, silent, incompatible, or non-finite input buffer.
	ErrInvalidBuffer = errors.New("invalid audio buffer")
)

// ChirpMode specifies the instantaneous frequency trajectory of a chirp sweep.
type ChirpMode string

const (
	// ChirpLinear sweeps frequency linearly from startFreq to endFreq.
	ChirpLinear ChirpMode = "linear"
	// ChirpLogarithmic sweeps frequency exponentially from startFreq to endFreq.
	ChirpLogarithmic ChirpMode = "logarithmic"
)

// SineWave synthesizes a pure mono sine wave of the given frequency (Hz),
// sample rate (Hz), duration (seconds), and peak amplitude in (0, 1].
//
// Mathematical definition:
//
//	s[n] = amplitude * sin(2 * pi * freq * n / sampleRate)
//
// Complexity: O(N) time and O(N) space where N = round(sampleRate * durationSec).
func SineWave(freq float64, sampleRate int, durationSec, amplitude float64) (*domain.AudioBuffer, error) {
	n, err := validateSynthesisParams(sampleRate, durationSec, amplitude)
	if err != nil {
		return nil, err
	}
	if err := validateFrequency(freq, sampleRate); err != nil {
		return nil, err
	}

	samples := make([]float32, n)
	omega := 2.0 * math.Pi * freq / float64(sampleRate)
	for i := range samples {
		samples[i] = float32(amplitude * math.Sin(omega*float64(i)))
	}
	return &domain.AudioBuffer{
		SampleRate: sampleRate,
		Channels:   1,
		Samples:    samples,
	}, nil
}

// HarmonicWave synthesizes a periodic mono signal composed of integer harmonics
// of fundamental (Hz) weighted by weights[0] for 1*f0, weights[1] for 2*f0, etc.
// A weight of 0 omits that harmonic (enabling missing-fundamental test signals).
// The summed waveform is deterministically peak-normalized so that all samples
// remain within [-amplitude, amplitude] without saturation (|s[n]| <= 1.0).
//
// Complexity: O(N * H) time and O(N) space where N = round(sampleRate * durationSec)
// and H = len(weights).
func HarmonicWave(fundamental float64, weights []float64, sampleRate int, durationSec, amplitude float64) (*domain.AudioBuffer, error) {
	n, err := validateSynthesisParams(sampleRate, durationSec, amplitude)
	if err != nil {
		return nil, err
	}
	if err := validateFrequency(fundamental, sampleRate); err != nil {
		return nil, err
	}
	if len(weights) == 0 {
		return nil, ErrInvalidHarmonics
	}

	nyquist := float64(sampleRate) / 2.0
	hasPositive := false
	for idx, w := range weights {
		if !finite(w) || w < 0 {
			return nil, ErrInvalidHarmonics
		}
		if w > 0 {
			hasPositive = true
			harmonicFreq := fundamental * float64(idx+1)
			if !finite(harmonicFreq) || harmonicFreq >= nyquist {
				return nil, fmt.Errorf("%w: harmonic %d (%.2f Hz) meets or exceeds Nyquist (%.2f Hz)",
					ErrInvalidFrequency, idx+1, harmonicFreq, nyquist)
			}
		}
	}
	if !hasPositive {
		return nil, ErrInvalidHarmonics
	}

	raw := make([]float64, n)
	baseOmega := 2.0 * math.Pi * fundamental / float64(sampleRate)
	maxAbs := 0.0
	for i := 0; i < n; i++ {
		phase := baseOmega * float64(i)
		sum := 0.0
		for idx, w := range weights {
			if w == 0 {
				continue
			}
			sum += w * math.Sin(phase*float64(idx+1))
		}
		raw[i] = sum
		if abs := math.Abs(sum); abs > maxAbs {
			maxAbs = abs
		}
	}

	samples := make([]float32, n)
	scale := 0.0
	if maxAbs > 0 {
		scale = amplitude / maxAbs
	}
	for i, val := range raw {
		samples[i] = clampFloat32(val*scale, amplitude)
	}
	return &domain.AudioBuffer{
		SampleRate: sampleRate,
		Channels:   1,
		Samples:    samples,
	}, nil
}

// Chirp synthesizes a deterministic mono frequency sweep from startFreq (Hz) to
// endFreq (Hz) using either a linear or logarithmic instantaneous frequency curve.
//
// Linear instantaneous frequency: f(t) = f0 + (f1 - f0) * (t / T).
// Logarithmic instantaneous frequency: f(t) = f0 * (f1 / f0)^(t / T).
//
// Complexity: O(N) time and O(N) space where N = round(sampleRate * durationSec).
func Chirp(startFreq, endFreq float64, sampleRate int, durationSec, amplitude float64, mode ChirpMode) (*domain.AudioBuffer, error) {
	n, err := validateSynthesisParams(sampleRate, durationSec, amplitude)
	if err != nil {
		return nil, err
	}
	if err := validateFrequency(startFreq, sampleRate); err != nil {
		return nil, err
	}
	if err := validateFrequency(endFreq, sampleRate); err != nil {
		return nil, err
	}
	if mode != ChirpLinear && mode != ChirpLogarithmic {
		return nil, fmt.Errorf("%w: %q", ErrInvalidChirpMode, mode)
	}

	samples := make([]float32, n)
	fs := float64(sampleRate)
	totalDuration := float64(n) / fs

	switch mode {
	case ChirpLinear:
		rate := (endFreq - startFreq) / totalDuration
		for i := range samples {
			t := float64(i) / fs
			phase := 2.0 * math.Pi * (startFreq*t + 0.5*rate*t*t)
			samples[i] = float32(amplitude * math.Sin(phase))
		}
	case ChirpLogarithmic:
		if math.Abs(endFreq-startFreq) < 1e-12 {
			omega := 2.0 * math.Pi * startFreq / fs
			for i := range samples {
				samples[i] = float32(amplitude * math.Sin(omega*float64(i)))
			}
		} else {
			ratio := endFreq / startFreq
			lnRatio := math.Log(ratio)
			factor := 2.0 * math.Pi * startFreq * totalDuration / lnRatio
			for i := range samples {
				t := float64(i) / fs
				phase := factor * (math.Pow(ratio, t/totalDuration) - 1.0)
				samples[i] = float32(amplitude * math.Sin(phase))
			}
		}
	}

	return &domain.AudioBuffer{
		SampleRate: sampleRate,
		Channels:   1,
		Samples:    samples,
	}, nil
}

// WhiteNoise synthesizes deterministic zero-mean uniform white noise bounded in
// [-amplitude, amplitude] using a seeded PCG pseudo-random generator.
//
// Complexity: O(N) time and O(N) space where N = round(sampleRate * durationSec).
func WhiteNoise(sampleRate int, durationSec, amplitude float64, seed int64) (*domain.AudioBuffer, error) {
	n, err := validateSynthesisParams(sampleRate, durationSec, amplitude)
	if err != nil {
		return nil, err
	}

	rng := rand.New(rand.NewPCG(uint64(seed), pcgSeedStream))
	samples := make([]float32, n)
	for i := range samples {
		val := (2.0*rng.Float64() - 1.0) * amplitude
		samples[i] = clampFloat32(val, amplitude)
	}
	return &domain.AudioBuffer{
		SampleRate: sampleRate,
		Channels:   1,
		Samples:    samples,
	}, nil
}

// Silence synthesizes a mono buffer filled exclusively with zeros.
//
// Complexity: O(N) time and O(N) space where N = round(sampleRate * durationSec).
func Silence(sampleRate int, durationSec float64) (*domain.AudioBuffer, error) {
	n, err := sampleCount(sampleRate, durationSec)
	if err != nil {
		return nil, err
	}
	return &domain.AudioBuffer{
		SampleRate: sampleRate,
		Channels:   1,
		Samples:    make([]float32, n),
	}, nil
}

// MixWithSNR returns a new mono AudioBuffer containing signal mixed with
// deterministic zero-mean Gaussian white noise scaled to achieve the target
// signal-to-noise ratio in decibels (snrDB = 10 * log10(P_signal / P_noise)).
// Resulting samples are clamped to [-1.0, 1.0] to preserve the normalized PCM
// buffer invariant; callers testing high SNR without clipping should supply
// signals with sufficient headroom (e.g., amplitude <= 0.5).
//
// Complexity: O(N) time and O(N) space where N = len(signal.Samples).
func MixWithSNR(signal *domain.AudioBuffer, snrDB float64, seed int64) (*domain.AudioBuffer, error) {
	if !finite(snrDB) {
		return nil, ErrInvalidSNR
	}
	if signal == nil || signal.SampleRate <= 0 || signal.Channels != 1 || len(signal.Samples) == 0 {
		return nil, fmt.Errorf("%w: MixWithSNR requires a non-empty mono buffer", ErrInvalidBuffer)
	}

	var sigPowerSum float64
	for _, s := range signal.Samples {
		v := float64(s)
		if !finite(v) {
			return nil, fmt.Errorf("%w: input signal contains non-finite sample", ErrInvalidBuffer)
		}
		sigPowerSum += v * v
	}
	sigPower := sigPowerSum / float64(len(signal.Samples))
	if sigPower <= 0 {
		return nil, fmt.Errorf("%w: cannot compute SNR for a zero-energy signal", ErrInvalidBuffer)
	}

	rng := rand.New(rand.NewPCG(uint64(seed), pcgSeedStream))
	noise := make([]float64, len(signal.Samples))
	var noiseMean float64
	for i := range noise {
		noise[i] = rng.NormFloat64()
		noiseMean += noise[i]
	}
	noiseMean /= float64(len(noise))

	var noisePowerSum float64
	for i := range noise {
		noise[i] -= noiseMean
		noisePowerSum += noise[i] * noise[i]
	}
	noisePower := noisePowerSum / float64(len(noise))
	if noisePower <= 0 {
		return nil, fmt.Errorf("%w: generated zero-variance noise", ErrInvalidBuffer)
	}

	targetNoisePower := sigPower * math.Pow(10.0, -snrDB/10.0)
	noiseScale := math.Sqrt(targetNoisePower / noisePower)

	mixed := make([]float32, len(signal.Samples))
	for i, s := range signal.Samples {
		mixed[i] = clampFloat32(float64(s)+noise[i]*noiseScale, 1.0)
	}
	return &domain.AudioBuffer{
		SampleRate: signal.SampleRate,
		Channels:   1,
		Samples:    mixed,
	}, nil
}

// Concat concatenates one or more AudioBuffers sharing the same SampleRate and
// Channels into a single newly allocated AudioBuffer.
//
// Complexity: O(N) time and O(N) space where N is the sum of sample lengths.
func Concat(buffers ...*domain.AudioBuffer) (*domain.AudioBuffer, error) {
	if len(buffers) == 0 {
		return nil, fmt.Errorf("%w: at least one buffer is required", ErrInvalidBuffer)
	}
	first := buffers[0]
	if first == nil || first.SampleRate <= 0 || first.Channels <= 0 {
		return nil, fmt.Errorf("%w: invalid buffer metadata", ErrInvalidBuffer)
	}

	totalLen := 0
	for _, buf := range buffers {
		if buf == nil || buf.SampleRate != first.SampleRate || buf.Channels != first.Channels {
			return nil, fmt.Errorf("%w: all buffers must be non-nil with matching sample rate and channels", ErrInvalidBuffer)
		}
		if len(buf.Samples)%buf.Channels != 0 {
			return nil, fmt.Errorf("%w: incomplete channel frame", ErrInvalidBuffer)
		}
		if len(buf.Samples) > MaxSamples-totalLen {
			return nil, ErrBufferTooLarge
		}
		for _, s := range buf.Samples {
			if !finite(float64(s)) {
				return nil, fmt.Errorf("%w: non-finite sample", ErrInvalidBuffer)
			}
		}
		totalLen += len(buf.Samples)
	}

	samples := make([]float32, 0, totalLen)
	for _, buf := range buffers {
		samples = append(samples, buf.Samples...)
	}
	return &domain.AudioBuffer{
		SampleRate: first.SampleRate,
		Channels:   first.Channels,
		Samples:    samples,
	}, nil
}

func validateSynthesisParams(sampleRate int, durationSec, amplitude float64) (int, error) {
	n, err := sampleCount(sampleRate, durationSec)
	if err != nil {
		return 0, err
	}
	if !finite(amplitude) || amplitude <= 0 || amplitude > 1.0 {
		return 0, ErrInvalidAmplitude
	}
	return n, nil
}

func sampleCount(sampleRate int, durationSec float64) (int, error) {
	if sampleRate <= 0 {
		return 0, ErrInvalidSampleRate
	}
	if !finite(durationSec) || durationSec <= 0 {
		return 0, ErrInvalidDuration
	}
	rawCount := math.Round(float64(sampleRate) * durationSec)
	if !finite(rawCount) || rawCount < 1 {
		return 0, ErrInvalidDuration
	}
	if rawCount > float64(MaxSamples) {
		return 0, ErrBufferTooLarge
	}
	return int(rawCount), nil
}

func validateFrequency(freq float64, sampleRate int) error {
	nyquist := float64(sampleRate) / 2.0
	if !finite(freq) || freq <= 0 || freq >= nyquist {
		return ErrInvalidFrequency
	}
	return nil
}

func clampFloat32(val, limit float64) float32 {
	if val > limit {
		return float32(limit)
	}
	if val < -limit {
		return float32(-limit)
	}
	return float32(val)
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
