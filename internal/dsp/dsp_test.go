package dsp

import (
	"errors"
	"math"
	"math/cmplx"
	"testing"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

func TestApplyWindowAndFFT(t *testing.T) {
	samples := make([]float32, 1024)
	for i := range samples {
		samples[i] = 1
	}
	windowed, err := ApplyWindow(samples, WindowHann)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(real(windowed[0])) > 1e-6 || math.Abs(real(windowed[len(windowed)-1])) > 1e-6 {
		t.Fatal("Hann window endpoints should be approximately zero")
	}
	if err := FFT(windowed); err != nil {
		t.Fatal(err)
	}
	if math.Abs(real(windowed[0])-511.5) > 1e-6 {
		t.Fatalf("unexpected DC magnitude: %v", windowed[0])
	}
	for i := 2; i < len(windowed)-1; i++ {
		if math.Abs(real(windowed[i])) > 0.2 || math.Abs(imag(windowed[i])) > 0.2 {
			t.Fatalf("unexpected FFT energy in bin %d: %v", i, windowed[i])
		}
	}
}

func TestFFTRejectsNonPowerOfTwoWithoutMutation(t *testing.T) {
	buffer := []complex128{1, 2, 3}
	before := append([]complex128(nil), buffer...)
	if err := FFT(buffer); !errors.Is(err, ErrNonPowerOfTwo) {
		t.Fatalf("FFT() error = %v, want %v", err, ErrNonPowerOfTwo)
	}
	for i := range buffer {
		if buffer[i] != before[i] {
			t.Fatal("FFT mutated buffer on invalid input")
		}
	}
}

func TestDetectPitchPeakInterpolatesSine(t *testing.T) {
	const sampleRate, size = 44100, 4096
	samples := make([]float32, size)
	for i := range samples {
		samples[i] = float32(math.Sin(2 * math.Pi * 440 * float64(i) / sampleRate))
	}
	spectrum, err := ApplyWindow(samples, WindowHann)
	if err != nil {
		t.Fatal(err)
	}
	if err := FFT(spectrum); err != nil {
		t.Fatal(err)
	}
	frequency, magnitude := DetectPitchPeak(spectrum, sampleRate, 100, 1000)
	if math.Abs(frequency-440) > 1 {
		t.Fatalf("detected frequency %.3f Hz, want 440 Hz", frequency)
	}
	if magnitude <= 0 {
		t.Fatalf("unexpected magnitude %f", magnitude)
	}
}

func TestDetectPitchHPSFindsFundamentalWithStrongHarmonics(t *testing.T) {
	const sampleRate, size = 8192, 4096
	samples := make([]float32, size)
	for i := range samples {
		time := float64(i) / sampleRate
		samples[i] = float32(
			0.1*math.Sin(2*math.Pi*110*time) +
				0.5*math.Sin(2*math.Pi*220*time) +
				0.4*math.Sin(2*math.Pi*330*time),
		)
	}
	spectrum, err := ApplyWindow(samples, WindowHann)
	if err != nil {
		t.Fatal(err)
	}
	if err := FFT(spectrum); err != nil {
		t.Fatal(err)
	}
	frequency, magnitude := DetectPitchHPSInRange(spectrum, sampleRate, 3, 80, 500)
	if math.Abs(frequency-110) > 2 {
		t.Fatalf("detected fundamental %.3f Hz, want approximately 110 Hz", frequency)
	}
	if magnitude <= 0 {
		t.Fatalf("unexpected fundamental magnitude %f", magnitude)
	}
}

func TestPitchDetectorsImplementDomainContract(t *testing.T) {
	const sampleRate, size = 8192, 4096
	samples := make([]float32, size)
	for i := range samples {
		samples[i] = float32(math.Sin(2 * math.Pi * 440 * float64(i) / sampleRate))
	}

	detectors := []domain.PitchDetector{
		PeakDetector{
			Window: WindowHann, MinFreq: 100, MaxFreq: 1000, MinConfidence: 0.1,
		},
		HPSDetector{
			Window: WindowHann, MinFreq: 100, MaxFreq: 1000, Harmonics: 4, MinConfidence: 0.1,
		},
	}
	for _, detector := range detectors {
		estimate, err := detector.Detect(samples, sampleRate)
		if err != nil {
			t.Fatal(err)
		}
		if estimate.Status != domain.StatusValid {
			t.Fatalf("detector returned status %q, want %q (estimate %+v)",
				estimate.Status, domain.StatusValid, estimate)
		}
		if math.Abs(estimate.Frequency-440) > 2 {
			t.Errorf("detector frequency %.3f Hz, want approximately 440 Hz", estimate.Frequency)
		}
		if estimate.Confidence < 0 || estimate.Confidence > 1 {
			t.Errorf("confidence %f is outside [0, 1]", estimate.Confidence)
		}
		if estimate.Magnitude <= 0 {
			t.Errorf("expected positive magnitude, got %f", estimate.Magnitude)
		}
	}
}

func TestPitchDetectorReportsSilenceUnvoicedAndInvalidInput(t *testing.T) {
	const sampleRate, size = 8192, 4096
	detector := PeakDetector{
		Window: WindowHann, MinFreq: 100, MaxFreq: 1000, MinConfidence: 0.99,
	}

	estimate, err := detector.Detect(make([]float32, size), sampleRate)
	if err != nil {
		t.Fatal(err)
	}
	if estimate.Status != domain.StatusSilence || estimate.Confidence != 0 {
		t.Fatalf("silence estimate = %+v", estimate)
	}

	multipleTones := make([]float32, size)
	for i := range multipleTones {
		multipleTones[i] = float32(math.Sin(2*math.Pi*173*float64(i)/sampleRate) +
			0.8*math.Sin(2*math.Pi*317*float64(i)/sampleRate) +
			0.6*math.Sin(2*math.Pi*563*float64(i)/sampleRate))
	}
	estimate, err = detector.Detect(multipleTones, sampleRate)
	if err != nil {
		t.Fatal(err)
	}
	if estimate.Status != domain.StatusUnvoiced {
		t.Fatalf("low-confidence estimate status = %q, want %q", estimate.Status, domain.StatusUnvoiced)
	}

	multipleTones[0] = float32(math.NaN())
	if _, err := detector.Detect(multipleTones, sampleRate); !errors.Is(err, ErrInvalidPitchInput) {
		t.Fatalf("non-finite sample error = %v, want %v", err, ErrInvalidPitchInput)
	}
	if _, err := detector.Detect([]float32{1, 2, 3}, sampleRate); !errors.Is(err, ErrInvalidPitchFrame) {
		t.Fatalf("invalid frame error = %v, want %v", err, ErrInvalidPitchFrame)
	}
}

// WIN-02, WIN-03, WIN-04, WIN-05
func TestApplyWindowFunctionsAndEdgeCases(t *testing.T) {
	ones := make([]float32, 16)
	for i := range ones {
		ones[i] = 1.0
	}

	hamming, err := ApplyWindow(ones, WindowHamming)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(real(hamming[0])-0.08) > 1e-6 || math.Abs(real(hamming[15])-0.08) > 1e-6 {
		t.Fatalf("Hamming endpoints = (%v, %v), want 0.08", real(hamming[0]), real(hamming[15]))
	}

	blackman, err := ApplyWindow(ones, WindowBlackman)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range blackman {
		phase := 2.0 * math.Pi * float64(i) / float64(len(ones)-1)
		want := 0.42 - 0.5*math.Cos(phase) + 0.08*math.Cos(2*phase)
		if math.Abs(real(c)-want) > 1e-6 {
			t.Fatalf("Blackman[%d] = %v, want %v", i, real(c), want)
		}
	}

	// Edge lengths 0, 1, 2 without NaN or panic.
	for _, w := range []WindowType{WindowHann, WindowHamming, WindowBlackman} {
		for _, n := range []int{0, 1, 2, 3} {
			in := make([]float32, n)
			for i := range in {
				in[i] = 1
			}
			out, err := ApplyWindow(in, w)
			if err != nil {
				t.Fatalf("ApplyWindow(n=%d, %s) error: %v", n, w, err)
			}
			if len(out) != n {
				t.Fatalf("len(out) = %d, want %d", len(out), n)
			}
			for _, v := range out {
				if math.IsNaN(real(v)) || math.IsInf(real(v), 0) {
					t.Fatalf("non-finite value for n=%d, %s", n, w)
				}
			}
		}
	}

	// WIN-05: invalid window rejected.
	if _, err := ApplyWindow(ones, WindowType("kaiser")); !errors.Is(err, ErrInvalidWindow) {
		t.Fatalf("ApplyWindow(invalid) = %v, want %v", err, ErrInvalidWindow)
	}
	if err := ApplyWindowInto(make([]complex128, 4), ones, WindowHann); !errors.Is(err, ErrBufferLengthMismatch) {
		t.Fatalf("ApplyWindowInto(mismatch) = %v, want %v", err, ErrBufferLengthMismatch)
	}
}

// FFT-02, FFT-03, FFT-05
func TestFFTMatchesDirectReferenceDFT(t *testing.T) {
	// N = 1 and N = 2 edge lengths.
	one := []complex128{complex(3.5, -1.2)}
	if err := FFT(one); err != nil || one[0] != complex(3.5, -1.2) {
		t.Fatalf("FFT(N=1) = %v, err=%v", one, err)
	}
	two := []complex128{1, 3}
	if err := FFT(two); err != nil || two[0] != 4 || two[1] != -2 {
		t.Fatalf("FFT(N=2) = %v, err=%v", two, err)
	}

	// Deterministic mixed signal compared against O(N^2) direct DFT.
	const n = 32
	input := make([]complex128, n)
	for i := range input {
		val := math.Sin(2*math.Pi*3*float64(i)/n) + 0.5*math.Cos(2*math.Pi*7.3*float64(i)/n)
		input[i] = complex(val, 0)
	}
	ref := make([]complex128, n)
	for k := 0; k < n; k++ {
		var sum complex128
		for j := 0; j < n; j++ {
			angle := -2.0 * math.Pi * float64(k*j) / float64(n)
			sum += input[j] * cmplx.Rect(1, angle)
		}
		ref[k] = sum
	}
	got := append([]complex128(nil), input...)
	if err := FFT(got); err != nil {
		t.Fatal(err)
	}
	for k := range got {
		if diff := cmplx.Abs(got[k] - ref[k]); diff > 1e-10 {
			t.Fatalf("FFT[%d] = %v, ref = %v (diff=%g)", k, got[k], ref[k], diff)
		}
	}
}

// PITCH-01, PITCH-03, PITCH-04
func TestDetectPitchPeakInterBinBoundaryAndAmplitudeScaling(t *testing.T) {
	// PITCH-01: 450 Hz with ~43.06 Hz bin width (44100 / 1024).
	const (
		sampleRate = 44100
		size       = 1024
	)
	binWidth := float64(sampleRate) / float64(size)
	samples := make([]float32, size)
	for i := range samples {
		samples[i] = float32(0.8 * math.Sin(2*math.Pi*450.0*float64(i)/sampleRate))
	}
	detector := PeakDetector{Window: WindowHann, MinFreq: 100, MaxFreq: 2000, MinConfidence: 0.1}
	est, err := detector.Detect(samples, sampleRate)
	if err != nil {
		t.Fatal(err)
	}
	if errHz := math.Abs(est.Frequency - 450.0); errHz >= 0.30*binWidth {
		t.Fatalf("PITCH-01 error = %.3f Hz, want < %.3f Hz (30%% of bin)", errHz, 0.30*binWidth)
	}

	// PITCH-04: Halving amplitude keeps frequency invariant and halves magnitude.
	halfSamples := make([]float32, size)
	for i, s := range samples {
		halfSamples[i] = s * 0.5
	}
	estHalf, err := detector.Detect(halfSamples, sampleRate)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(estHalf.Frequency-est.Frequency) > 0.1 {
		t.Fatalf("frequency shifted with amplitude: %.3f vs %.3f", estHalf.Frequency, est.Frequency)
	}
	if math.Abs(estHalf.Magnitude*2-est.Magnitude)/est.Magnitude > 0.01 {
		t.Fatalf("magnitude did not scale linearly: full=%f half=%f", est.Magnitude, estHalf.Magnitude)
	}

	// PITCH-03: Flat peak and concave-up boundary must return offset 0 safely.
	if got := parabolicOffset(5, 5, 5); got != 0 {
		t.Fatalf("flat parabolicOffset = %v, want 0", got)
	}
	if got := parabolicOffset(10, 5, 1); got != 0 {
		t.Fatalf("non-maximum boundary parabolicOffset = %v, want 0", got)
	}
	if f, m := DetectPitchPeak(make([]complex128, 64), 8192, 100, 1000); f != 0 || m != 0 {
		t.Fatalf("zero spectrum returned (%v, %v), want (0, 0)", f, m)
	}
}

// HPS-03, HPS-05
func TestHPSDetectorMissingFundamentalAndInvalidConfigs(t *testing.T) {
	const (
		sampleRate = 44100
		size       = 8192
		truthHz    = 150.0
	)
	// Missing fundamental: 1*f0 = 0, harmonics 2*f0, 3*f0, 4*f0 present.
	samples := make([]float32, size)
	for i := range samples {
		sec := float64(i) / sampleRate
		samples[i] = float32(
			0.35*math.Sin(2*math.Pi*2*truthHz*sec) +
				0.35*math.Sin(2*math.Pi*3*truthHz*sec) +
				0.30*math.Sin(2*math.Pi*4*truthHz*sec),
		)
	}
	hps := HPSDetector{
		Window:        WindowHann,
		MinFreq:       65,
		MaxFreq:       1000,
		Harmonics:     4,
		MinConfidence: 0.1,
	}
	est, err := hps.Detect(samples, sampleRate)
	if err != nil {
		t.Fatalf("HPS missing-fundamental error: %v", err)
	}
	if est.Status != domain.StatusValid {
		t.Fatalf("HPS missing-fundamental status = %q, want valid (%+v)", est.Status, est)
	}
	if math.Abs(est.Frequency-truthHz) > 3.0 {
		t.Fatalf("HPS missing-fundamental freq = %.2f Hz, want ~%.2f Hz", est.Frequency, truthHz)
	}
	if est.Magnitude <= 0 {
		t.Fatalf("HPS missing-fundamental magnitude = %f, want > 0", est.Magnitude)
	}

	// Invalid detector configs return ErrInvalidPitchConfig.
	badHPS := HPSDetector{Window: WindowHann, MinFreq: 65, MaxFreq: 1000, Harmonics: 1}
	if _, err := badHPS.Detect(samples, sampleRate); !errors.Is(err, ErrInvalidPitchConfig) {
		t.Fatalf("HPS(harmonics=1) = %v, want %v", err, ErrInvalidPitchConfig)
	}
	badRange := PeakDetector{Window: WindowHann, MinFreq: 1000, MaxFreq: 500}
	if _, err := badRange.Detect(samples, sampleRate); !errors.Is(err, ErrInvalidPitchConfig) {
		t.Fatalf("Peak(min>max) = %v, want %v", err, ErrInvalidPitchConfig)
	}
}
