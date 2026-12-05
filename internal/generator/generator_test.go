package generator

import (
	"errors"
	"math"
	"testing"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
)

// GEN-01 / US-02 Scenario 1
func TestSineWaveMatchesSpecification(t *testing.T) {
	buf, err := SineWave(440.0, 44100, 2.0, 0.8)
	if err != nil {
		t.Fatalf("SineWave() unexpected error: %v", err)
	}
	if buf.SampleRate != 44100 || buf.Channels != 1 {
		t.Fatalf("metadata = (sr=%d, ch=%d), want (44100, 1)", buf.SampleRate, buf.Channels)
	}
	if len(buf.Samples) != 88200 {
		t.Fatalf("len(Samples) = %d, want 88200", len(buf.Samples))
	}
	if math.Abs(buf.Duration()-2.0) > 1e-9 {
		t.Fatalf("Duration() = %f, want 2.0", buf.Duration())
	}

	maxAbs := 0.0
	for i, s := range buf.Samples {
		a := math.Abs(float64(s))
		if a > 0.8+1e-6 {
			t.Fatalf("sample[%d] = %f exceeds [-0.8, 0.8]", i, s)
		}
		if a > maxAbs {
			maxAbs = a
		}
	}
	if math.Abs(maxAbs-0.8) > 1e-3 {
		t.Fatalf("peak amplitude = %f, want ~0.8", maxAbs)
	}

	detector := dsp.PeakDetector{
		Window:        dsp.WindowHann,
		MinFreq:       100,
		MaxFreq:       1000,
		MinConfidence: 0.1,
	}
	est, err := detector.Detect(buf.Samples[:4096], buf.SampleRate)
	if err != nil {
		t.Fatalf("Detect() error: %v", err)
	}
	if math.Abs(est.Frequency-440.0) > 0.5 {
		t.Fatalf("detected frequency = %.3f Hz, want ~440.0 Hz", est.Frequency)
	}
}

// GEN-02 / US-02 Scenario 2
func TestHarmonicWavePeriodicityAmplitudeAndDeterminism(t *testing.T) {
	weights := []float64{1.0, 0.5, 0.25}
	// Use 40000 Hz so 200 Hz has an exact integer period of 200 samples.
	bufA, err := HarmonicWave(200.0, weights, 40000, 0.5, 1.0)
	if err != nil {
		t.Fatalf("HarmonicWave() error: %v", err)
	}
	bufB, err := HarmonicWave(200.0, weights, 40000, 0.5, 1.0)
	if err != nil {
		t.Fatalf("HarmonicWave() second call error: %v", err)
	}
	if len(bufA.Samples) != 20000 {
		t.Fatalf("len(Samples) = %d, want 20000", len(bufA.Samples))
	}

	const period = 200
	for i, s := range bufA.Samples {
		if math.Abs(float64(s)) > 1.0 {
			t.Fatalf("sample[%d] = %f saturates beyond [-1.0, 1.0]", i, s)
		}
		if s != bufB.Samples[i] {
			t.Fatalf("non-deterministic sample at %d: %f vs %f", i, s, bufB.Samples[i])
		}
		if i+period < len(bufA.Samples) {
			if diff := math.Abs(float64(s - bufA.Samples[i+period])); diff > 1e-4 {
				t.Fatalf("periodicity mismatch at %d vs %d: diff=%g", i, i+period, diff)
			}
		}
	}

	// Verify missing-fundamental weights (0 for fundamental, positive upper harmonics) are supported.
	missingFund, err := HarmonicWave(200.0, []float64{0.0, 0.6, 0.4, 0.2}, 44100, 0.2, 0.9)
	if err != nil {
		t.Fatalf("HarmonicWave(missing fundamental) error: %v", err)
	}
	for i, s := range missingFund.Samples {
		if math.Abs(float64(s)) > 0.9+1e-6 {
			t.Fatalf("missingFund sample[%d] = %f exceeds [-0.9, 0.9]", i, s)
		}
	}
}

// GEN-03
func TestChirpTrajectoryAndReproducibility(t *testing.T) {
	const (
		sampleRate = 44100
		duration   = 2.0
		windowSize = 4096
	)
	detector := dsp.PeakDetector{
		Window:        dsp.WindowHann,
		MinFreq:       100,
		MaxFreq:       2000,
		MinConfidence: 0.05,
	}

	t.Run("linear sweep", func(t *testing.T) {
		a, err := Chirp(200.0, 1000.0, sampleRate, duration, 0.8, ChirpLinear)
		if err != nil {
			t.Fatalf("Chirp(linear) error: %v", err)
		}
		b, err := Chirp(200.0, 1000.0, sampleRate, duration, 0.8, ChirpLinear)
		if err != nil {
			t.Fatalf("Chirp(linear) second call error: %v", err)
		}
		for i := range a.Samples {
			if a.Samples[i] != b.Samples[i] {
				t.Fatalf("linear chirp non-deterministic at %d", i)
			}
		}

		// Midpoint of linear sweep from 200 to 1000 Hz should be ~600 Hz.
		midStart := len(a.Samples)/2 - windowSize/2
		estMid, err := detector.Detect(a.Samples[midStart:midStart+windowSize], sampleRate)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(estMid.Frequency-600.0) > 25.0 {
			t.Fatalf("linear chirp midpoint freq = %.2f Hz, want ~600 Hz", estMid.Frequency)
		}
	})

	t.Run("logarithmic sweep", func(t *testing.T) {
		a, err := Chirp(200.0, 800.0, sampleRate, duration, 0.8, ChirpLogarithmic)
		if err != nil {
			t.Fatalf("Chirp(log) error: %v", err)
		}
		b, err := Chirp(200.0, 800.0, sampleRate, duration, 0.8, ChirpLogarithmic)
		if err != nil {
			t.Fatalf("Chirp(log) second call error: %v", err)
		}
		for i := range a.Samples {
			if a.Samples[i] != b.Samples[i] {
				t.Fatalf("log chirp non-deterministic at %d", i)
			}
		}

		// Midpoint of logarithmic sweep from 200 to 800 Hz is geometric mean sqrt(200*800) = 400 Hz.
		midStart := len(a.Samples)/2 - windowSize/2
		estMid, err := detector.Detect(a.Samples[midStart:midStart+windowSize], sampleRate)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(estMid.Frequency-400.0) > 25.0 {
			t.Fatalf("log chirp midpoint freq = %.2f Hz, want ~400 Hz", estMid.Frequency)
		}
	})

	t.Run("logarithmic constant frequency", func(t *testing.T) {
		c, err := Chirp(440.0, 440.0, sampleRate, 0.5, 0.7, ChirpLogarithmic)
		if err != nil {
			t.Fatalf("Chirp(log constant) error: %v", err)
		}
		est, err := detector.Detect(c.Samples[:windowSize], sampleRate)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(est.Frequency-440.0) > 1.0 {
			t.Fatalf("constant log chirp freq = %.2f Hz, want ~440 Hz", est.Frequency)
		}
	})
}

// GEN-04
func TestWhiteNoiseAndSilence(t *testing.T) {
	noiseA, err := WhiteNoise(44100, 1.0, 0.6, 12345)
	if err != nil {
		t.Fatalf("WhiteNoise() error: %v", err)
	}
	noiseB, err := WhiteNoise(44100, 1.0, 0.6, 12345)
	if err != nil {
		t.Fatalf("WhiteNoise() second call error: %v", err)
	}
	noiseDiff, err := WhiteNoise(44100, 1.0, 0.6, 99999)
	if err != nil {
		t.Fatalf("WhiteNoise() different seed error: %v", err)
	}

	var sum, sumSq float64
	diffCount := 0
	for i, s := range noiseA.Samples {
		if s != noiseB.Samples[i] {
			t.Fatalf("WhiteNoise non-deterministic at %d", i)
		}
		if s != noiseDiff.Samples[i] {
			diffCount++
		}
		if math.Abs(float64(s)) > 0.6+1e-6 {
			t.Fatalf("WhiteNoise sample[%d] = %f exceeds [-0.6, 0.6]", i, s)
		}
		v := float64(s)
		sum += v
		sumSq += v * v
	}
	if diffCount == 0 {
		t.Fatal("different seeds produced identical noise")
	}
	mean := sum / float64(len(noiseA.Samples))
	variance := sumSq/float64(len(noiseA.Samples)) - mean*mean
	expectedVar := (0.6 * 0.6) / 3.0 // uniform distribution on [-A, A]
	if math.Abs(mean) > 0.02 {
		t.Fatalf("WhiteNoise mean = %f, want ~0", mean)
	}
	if math.Abs(variance-expectedVar) > 0.01 {
		t.Fatalf("WhiteNoise variance = %f, want ~%f", variance, expectedVar)
	}

	silence, err := Silence(44100, 0.25)
	if err != nil {
		t.Fatalf("Silence() error: %v", err)
	}
	if len(silence.Samples) != 11025 {
		t.Fatalf("len(Silence) = %d, want 11025", len(silence.Samples))
	}
	for i, s := range silence.Samples {
		if s != 0 {
			t.Fatalf("Silence sample[%d] = %f, want 0", i, s)
		}
	}
}

func TestMixWithSNRAchievesTargetSNR(t *testing.T) {
	clean, err := SineWave(440.0, 44100, 1.0, 0.4)
	if err != nil {
		t.Fatal(err)
	}
	noisyA, err := MixWithSNR(clean, 10.0, 42)
	if err != nil {
		t.Fatalf("MixWithSNR() error: %v", err)
	}
	noisyB, err := MixWithSNR(clean, 10.0, 42)
	if err != nil {
		t.Fatalf("MixWithSNR() second call error: %v", err)
	}

	var sigPower, noisePower float64
	for i := range clean.Samples {
		if noisyA.Samples[i] != noisyB.Samples[i] {
			t.Fatalf("MixWithSNR non-deterministic at %d", i)
		}
		if math.Abs(float64(noisyA.Samples[i])) > 1.0 {
			t.Fatalf("MixWithSNR sample[%d] = %f exceeds [-1.0, 1.0]", i, noisyA.Samples[i])
		}
		s := float64(clean.Samples[i])
		n := float64(noisyA.Samples[i]) - s
		sigPower += s * s
		noisePower += n * n
	}
	actualSNR := 10.0 * math.Log10(sigPower/noisePower)
	if math.Abs(actualSNR-10.0) > 0.1 {
		t.Fatalf("empirical SNR = %.3f dB, want 10.0 +/- 0.1 dB", actualSNR)
	}
}

func TestConcatJoinsBuffers(t *testing.T) {
	a, err := SineWave(440.0, 8192, 0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	gap, err := Silence(8192, 0.25)
	if err != nil {
		t.Fatal(err)
	}
	b, err := SineWave(523.25, 8192, 0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := Concat(a, gap, b)
	if err != nil {
		t.Fatalf("Concat() error: %v", err)
	}
	wantLen := len(a.Samples) + len(gap.Samples) + len(b.Samples)
	if len(joined.Samples) != wantLen {
		t.Fatalf("len(joined) = %d, want %d", len(joined.Samples), wantLen)
	}
	if joined.Samples[len(a.Samples)] != 0 {
		t.Fatalf("expected silence boundary at %d, got %f", len(a.Samples), joined.Samples[len(a.Samples)])
	}
}

// GEN-05
func TestGeneratorRejectsInvalidParameters(t *testing.T) {
	t.Run("SineWave invalid inputs", func(t *testing.T) {
		cases := []struct {
			name string
			freq float64
			sr   int
			dur  float64
			amp  float64
			want error
		}{
			{"zero sample rate", 440, 0, 1, 0.5, ErrInvalidSampleRate},
			{"negative sample rate", 440, -44100, 1, 0.5, ErrInvalidSampleRate},
			{"zero duration", 440, 44100, 0, 0.5, ErrInvalidDuration},
			{"negative duration", 440, 44100, -1, 0.5, ErrInvalidDuration},
			{"NaN duration", 440, 44100, math.NaN(), 0.5, ErrInvalidDuration},
			{"Inf duration", 440, 44100, math.Inf(1), 0.5, ErrInvalidDuration},
			{"sub-sample duration", 440, 44100, 1e-7, 0.5, ErrInvalidDuration},
			{"excessive duration", 440, 44100, 1e6, 0.5, ErrBufferTooLarge},
			{"zero amplitude", 440, 44100, 1, 0, ErrInvalidAmplitude},
			{"negative amplitude", 440, 44100, 1, -0.5, ErrInvalidAmplitude},
			{"amplitude > 1", 440, 44100, 1, 1.01, ErrInvalidAmplitude},
			{"NaN amplitude", 440, 44100, 1, math.NaN(), ErrInvalidAmplitude},
			{"zero freq", 0, 44100, 1, 0.5, ErrInvalidFrequency},
			{"negative freq", -100, 44100, 1, 0.5, ErrInvalidFrequency},
			{"Nyquist freq", 22050, 44100, 1, 0.5, ErrInvalidFrequency},
			{"above Nyquist freq", 30000, 44100, 1, 0.5, ErrInvalidFrequency},
			{"NaN freq", math.NaN(), 44100, 1, 0.5, ErrInvalidFrequency},
			{"Inf freq", math.Inf(1), 44100, 1, 0.5, ErrInvalidFrequency},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := SineWave(tc.freq, tc.sr, tc.dur, tc.amp); !errors.Is(err, tc.want) {
					t.Fatalf("SineWave() error = %v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("HarmonicWave invalid inputs", func(t *testing.T) {
		cases := []struct {
			name    string
			fund    float64
			weights []float64
			want    error
		}{
			{"empty weights", 200, nil, ErrInvalidHarmonics},
			{"all zero weights", 200, []float64{0, 0, 0}, ErrInvalidHarmonics},
			{"negative weight", 200, []float64{1, -0.5}, ErrInvalidHarmonics},
			{"NaN weight", 200, []float64{1, math.NaN()}, ErrInvalidHarmonics},
			{"Inf weight", 200, []float64{1, math.Inf(1)}, ErrInvalidHarmonics},
			{"harmonic exceeds Nyquist", 10000, []float64{1, 1, 1}, ErrInvalidFrequency},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := HarmonicWave(tc.fund, tc.weights, 44100, 0.1, 0.8); !errors.Is(err, tc.want) {
					t.Fatalf("HarmonicWave() error = %v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("Chirp invalid inputs", func(t *testing.T) {
		if _, err := Chirp(200, 800, 44100, 0.5, 0.5, ChirpMode("quadratic")); !errors.Is(err, ErrInvalidChirpMode) {
			t.Fatalf("Chirp(invalid mode) = %v, want %v", err, ErrInvalidChirpMode)
		}
		if _, err := Chirp(200, 25000, 44100, 0.5, 0.5, ChirpLinear); !errors.Is(err, ErrInvalidFrequency) {
			t.Fatalf("Chirp(aliasing endFreq) = %v, want %v", err, ErrInvalidFrequency)
		}
	})

	t.Run("MixWithSNR and Concat invalid inputs", func(t *testing.T) {
		silent, _ := Silence(8192, 0.1)
		if _, err := MixWithSNR(nil, 10, 1); !errors.Is(err, ErrInvalidBuffer) {
			t.Fatalf("MixWithSNR(nil) = %v, want %v", err, ErrInvalidBuffer)
		}
		if _, err := MixWithSNR(silent, 10, 1); !errors.Is(err, ErrInvalidBuffer) {
			t.Fatalf("MixWithSNR(silence) = %v, want %v", err, ErrInvalidBuffer)
		}
		if _, err := MixWithSNR(&domain.AudioBuffer{SampleRate: 8192, Channels: 1, Samples: []float32{float32(math.NaN())}}, 10, 1); !errors.Is(err, ErrInvalidBuffer) {
			t.Fatalf("MixWithSNR(NaN sample) = %v, want %v", err, ErrInvalidBuffer)
		}
		if _, err := MixWithSNR(silent, math.NaN(), 1); !errors.Is(err, ErrInvalidSNR) {
			t.Fatalf("MixWithSNR(NaN SNR) = %v, want %v", err, ErrInvalidSNR)
		}
		if _, err := Concat(); !errors.Is(err, ErrInvalidBuffer) {
			t.Fatalf("Concat() = %v, want %v", err, ErrInvalidBuffer)
		}
		if _, err := Concat(silent, &domain.AudioBuffer{SampleRate: 44100, Channels: 1, Samples: []float32{0}}); !errors.Is(err, ErrInvalidBuffer) {
			t.Fatalf("Concat(mismatched SR) = %v, want %v", err, ErrInvalidBuffer)
		}
	})
}
