package dsp

import (
	"errors"
	"math"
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
