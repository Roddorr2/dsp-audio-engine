package benchmark

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/generator"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/service"
)

func TestCentsDeviationAndPercentile(t *testing.T) {
	tests := []struct {
		name     string
		detected float64
		truth    float64
		want     float64
		wantErr  error
	}{
		{"exact match", 440, 440, 0, nil},
		{"one octave up", 880, 440, 1200, nil},
		{"one octave down", 220, 440, -1200, nil},
		{"one semitone up", 440 * math.Pow(2, 1.0/12.0), 440, 100, nil},
		{"zero detected", 0, 440, 0, ErrInvalidFrequency},
		{"negative truth", 440, -440, 0, ErrInvalidFrequency},
		{"NaN detected", math.NaN(), 440, 0, ErrInvalidFrequency},
		{"Inf truth", 440, math.Inf(1), 0, ErrInvalidFrequency},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CentsDeviation(tc.detected, tc.truth)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("CentsDeviation() err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("CentsDeviation() unexpected err: %v", err)
			}
			if math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("CentsDeviation(%v, %v) = %v, want %v", tc.detected, tc.truth, got, tc.want)
			}
		})
	}

	if got := Percentile(nil, 95); got != 0 {
		t.Fatalf("Percentile(nil, 95) = %v, want 0", got)
	}
	if got := Percentile([]float64{4.2}, 95); got != 4.2 {
		t.Fatalf("Percentile([4.2], 95) = %v, want 4.2", got)
	}
	vals := []float64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	if got := Percentile(vals, 0); got != 0 {
		t.Fatalf("P0 = %v, want 0", got)
	}
	if got := Percentile(vals, 50); math.Abs(got-50) > 1e-9 {
		t.Fatalf("P50 = %v, want 50", got)
	}
	if got := Percentile(vals, 95); math.Abs(got-95) > 1e-9 {
		t.Fatalf("P95 = %v, want 95", got)
	}
	if got := Percentile(vals, 100); got != 100 {
		t.Fatalf("P100 = %v, want 100", got)
	}
}

// BENCH-01 / US-10 Scenario 1: 50 pure tones between 80 Hz and 1000 Hz.
func TestEvaluateFiftyPureTonesReport(t *testing.T) {
	const (
		sampleRate     = 44100
		windowSize     = 8192
		toleranceCents = 10.0
		seed           = 42
	)
	cases, err := PureToneDataset(50, 80.0, 1000.0, sampleRate, windowSize, 0.8)
	if err != nil {
		t.Fatalf("PureToneDataset() error: %v", err)
	}
	if len(cases) != 50 {
		t.Fatalf("len(cases) = %d, want 50", len(cases))
	}

	detector := dsp.PeakDetector{
		Window:        dsp.WindowHann,
		MinFreq:       65.0,
		MaxFreq:       2000.0,
		MinConfidence: 0.1,
	}
	report, err := Evaluate("peak", detector, "pure_tones_50_80_1000Hz", cases, toleranceCents, seed)
	if err != nil {
		t.Fatalf("Evaluate() error: %v", err)
	}
	if report.EvaluatedCases != 50 || report.ValidDetections != 50 {
		t.Fatalf("evaluated=%d valid=%d, want 50/50", report.EvaluatedCases, report.ValidDetections)
	}
	if report.HitRate < 0.95 {
		t.Fatalf("HitRate = %.2f%%, want >= 95%% (MAE=%.4f Hz, mean=%.2f cents, P95=%.2f cents, max=%.2f cents)",
			report.HitRate*100, report.MAEHz, report.MeanAbsCents, report.P95AbsCents, report.MaxAbsCents)
	}
	if report.Environment.GoVersion == "" || report.Environment.GOOS == "" || report.Environment.GOARCH == "" {
		t.Fatalf("incomplete environment metadata: %+v", report.Environment)
	}

	// Verify report serializes cleanly as structured JSON.
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal(report) error: %v", err)
	}
	var decoded DetectorReport
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(report) error: %v", err)
	}
	if decoded.EvaluatedCases != 50 || decoded.ToleranceCents != toleranceCents {
		t.Fatalf("round-tripped report mismatch: %+v", decoded)
	}

	t.Logf("BENCH-01 Peak (N=%d): MAE=%.4f Hz | mean=%.3f cents | P95=%.3f cents | max=%.3f cents | hit=%.1f%% | %.1f us/op",
		windowSize, report.MAEHz, report.MeanAbsCents, report.P95AbsCents, report.MaxAbsCents, report.HitRate*100, report.AvgWindowMicros)
}

// BENCH-02 & BENCH-05: Compare HPS and Peak on identical datasets and verify reproducibility.
func TestCompareDetectorsAndReproducibility(t *testing.T) {
	const (
		sampleRate     = 44100
		windowSize     = 8192
		toleranceCents = 25.0
		seed           = 2026
	)
	// Harmonic dataset with stronger 2nd and 3rd harmonics than fundamental.
	cases, err := HarmonicDataset(25, 100.0, 600.0, []float64{0.2, 1.0, 0.7, 0.4}, sampleRate, windowSize, 0.8)
	if err != nil {
		t.Fatalf("HarmonicDataset() error: %v", err)
	}

	detectors := map[string]domain.PitchDetector{
		"hps": dsp.HPSDetector{
			Window:        dsp.WindowHann,
			MinFreq:       65.0,
			MaxFreq:       2000.0,
			Harmonics:     4,
			MinConfidence: 0.1,
		},
		"peak": dsp.PeakDetector{
			Window:        dsp.WindowHann,
			MinFreq:       65.0,
			MaxFreq:       2000.0,
			MinConfidence: 0.1,
		},
	}

	compA, err := Compare(detectors, "harmonic_strong_overtones", cases, toleranceCents, seed)
	if err != nil {
		t.Fatalf("Compare() first run error: %v", err)
	}
	compB, err := Compare(detectors, "harmonic_strong_overtones", cases, toleranceCents, seed)
	if err != nil {
		t.Fatalf("Compare() second run error: %v", err)
	}

	if len(compA.Reports) != 2 || compA.Reports[0].DetectorName != "hps" || compA.Reports[1].DetectorName != "peak" {
		t.Fatalf("expected deterministic alphabetical order [hps, peak], got %+v", compA.Reports)
	}

	// BENCH-05: identical analytical results across repeated runs.
	for i := range compA.Reports {
		a, b := compA.Reports[i], compB.Reports[i]
		if a.EvaluatedCases != b.EvaluatedCases ||
			a.ValidDetections != b.ValidDetections ||
			a.Hits != b.Hits ||
			a.MAEHz != b.MAEHz ||
			a.MeanAbsCents != b.MeanAbsCents ||
			a.P95AbsCents != b.P95AbsCents ||
			a.MaxAbsCents != b.MaxAbsCents {
			t.Fatalf("non-reproducible report for %s: %+v vs %+v", a.DetectorName, a, b)
		}
	}

	hpsReport := compA.Reports[0]
	peakReport := compA.Reports[1]
	t.Logf("BENCH-02 Harmonic overtones — HPS hit=%.1f%% (MAE=%.3f Hz, P95=%.2f cents) vs Peak hit=%.1f%% (MAE=%.3f Hz)",
		hpsReport.HitRate*100, hpsReport.MAEHz, hpsReport.P95AbsCents, peakReport.HitRate*100, peakReport.MAEHz)

	if hpsReport.HitRate <= peakReport.HitRate {
		t.Fatalf("expected HPS (%.1f%%) to outperform Peak (%.1f%%) on strong-overtone harmonic signals",
			hpsReport.HitRate*100, peakReport.HitRate*100)
	}
}

// BENCH-03 / US-10 Scenario 2: 10 dB SNR additive white noise evaluation.
func TestEvaluateNoiseRobustnessAt10dBSNR(t *testing.T) {
	const (
		sampleRate     = 44100
		windowSize     = 8192
		snrDB          = 10.0
		seed           = 777
		toleranceCents = 25.0
	)
	// Amplitude 0.5 leaves headroom so 10 dB Gaussian noise does not clip.
	cleanCases, err := PureToneDataset(30, 100.0, 1000.0, sampleRate, windowSize, 0.5)
	if err != nil {
		t.Fatalf("PureToneDataset() error: %v", err)
	}

	detector := dsp.PeakDetector{
		Window:        dsp.WindowHann,
		MinFreq:       65.0,
		MaxFreq:       2000.0,
		MinConfidence: 0.05,
	}

	robustA, err := EvaluateNoiseRobustness("peak", detector, cleanCases, snrDB, seed, toleranceCents)
	if err != nil {
		t.Fatalf("EvaluateNoiseRobustness() error: %v", err)
	}
	robustB, err := EvaluateNoiseRobustness("peak", detector, cleanCases, snrDB, seed, toleranceCents)
	if err != nil {
		t.Fatalf("EvaluateNoiseRobustness() second run error: %v", err)
	}

	if robustA.CleanReport.HitRate != robustB.CleanReport.HitRate ||
		robustA.NoisyReport.HitRate != robustB.NoisyReport.HitRate ||
		robustA.RetentionRate != robustB.RetentionRate {
		t.Fatalf("non-reproducible noise robustness report: %+v vs %+v", robustA, robustB)
	}
	if robustA.ToleranceCents != toleranceCents || robustA.SNRDB != snrDB {
		t.Fatalf("unexpected report metadata: tol=%v snr=%v", robustA.ToleranceCents, robustA.SNRDB)
	}
	if robustA.RetentionRate < 0.90 {
		t.Fatalf("10 dB SNR retention = %.1f%% (clean=%.1f%%, noisy=%.1f%%), want >= 90%%",
			robustA.RetentionRate*100, robustA.CleanReport.HitRate*100, robustA.NoisyReport.HitRate*100)
	}

	t.Logf("BENCH-03 10 dB SNR Peak: clean=%.1f%% | noisy=%.1f%% | retention=%.1f%% | noisy P95=%.2f cents",
		robustA.CleanReport.HitRate*100, robustA.NoisyReport.HitRate*100,
		robustA.RetentionRate*100, robustA.NoisyReport.P95AbsCents)
}

// NFR-05 / RNF-05 / PITCH-02: Clean sine sweep 100-2000 Hz systematic error <= +/- 5 cents.
func TestPeakDetectorMeetsRNF05Precision(t *testing.T) {
	const (
		sampleRate = 44100
		maxCents   = 5.0
	)
	for _, windowSize := range []int{4096, 8192} {
		t.Run(func() string {
			if windowSize == 4096 {
				return "window_4096"
			}
			return "window_8192"
		}(), func(t *testing.T) {
			cases, err := PureToneDataset(100, 100.0, 2000.0, sampleRate, windowSize, 0.8)
			if err != nil {
				t.Fatalf("PureToneDataset() error: %v", err)
			}

			detector := dsp.PeakDetector{
				Window:        dsp.WindowHann,
				MinFreq:       65.0,
				MaxFreq:       4000.0,
				MinConfidence: 0.1,
			}
			report, err := Evaluate("peak", detector, "rnf05_sweep_100_2000Hz", cases, maxCents, 0)
			if err != nil {
				t.Fatalf("Evaluate() error: %v", err)
			}

			t.Logf("RNF-05 Peak sweep 100-2000 Hz (N=%d): MAE=%.4f Hz | mean=%.3f cents | bias=%.3f cents | P95=%.3f cents | max=%.3f cents | hits=%d/%d",
				windowSize, report.MAEHz, report.MeanAbsCents, report.MeanSignedCents,
				report.P95AbsCents, report.MaxAbsCents, report.Hits, report.EvaluatedCases)

			if report.MaxAbsCents > maxCents {
				t.Fatalf("RNF-05 violation (N=%d): max deviation = %.3f cents > %.1f cents", windowSize, report.MaxAbsCents, maxCents)
			}
		})
	}
}

func TestBenchmarkValidationErrors(t *testing.T) {
	validCases, err := PureToneDataset(2, 200, 400, 8192, 1024, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	detector := dsp.PeakDetector{Window: dsp.WindowHann, MinFreq: 65, MaxFreq: 2000, MinConfidence: 0.1}

	if _, err := Evaluate("peak", nil, "d", validCases, 5, 0); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("Evaluate(nil detector) = %v, want %v", err, ErrInvalidDataset)
	}
	if _, err := Evaluate("peak", detector, "d", nil, 5, 0); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("Evaluate(empty cases) = %v, want %v", err, ErrInvalidDataset)
	}
	if _, err := Evaluate("peak", detector, "d", validCases, 0, 0); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("Evaluate(zero tol) = %v, want %v", err, ErrInvalidDataset)
	}
	if _, err := Compare(nil, "d", validCases, 5, 0); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("Compare(empty detectors) = %v, want %v", err, ErrInvalidDataset)
	}
	if _, err := PureToneDataset(0, 100, 200, 8192, 1024, 0.5); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("PureToneDataset(count=0) = %v, want %v", err, ErrInvalidDataset)
	}
	if _, err := PureToneDataset(2, 100, 200, 8192, 1000, 0.5); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("PureToneDataset(non-pow2) = %v, want %v", err, ErrInvalidDataset)
	}
	if _, err := PureToneDataset(2, 500, 200, 8192, 1024, 0.5); !errors.Is(err, ErrInvalidFrequency) {
		t.Fatalf("PureToneDataset(min>max) = %v, want %v", err, ErrInvalidFrequency)
	}
	if _, err := NoisyDataset(nil, 10, 1); !errors.Is(err, ErrInvalidDataset) {
		t.Fatalf("NoisyDataset(nil) = %v, want %v", err, ErrInvalidDataset)
	}
}

// BENCH-04: Micro-benchmark of PeakDetector on a single 4096-sample window.
func BenchmarkPeakDetectorWindow4096(b *testing.B) {
	const (
		sampleRate = 44100
		windowSize = 4096
	)
	buf, err := generator.SineWave(440.0, sampleRate, float64(windowSize)/sampleRate, 0.8)
	if err != nil {
		b.Fatal(err)
	}
	detector := dsp.PeakDetector{
		Window:        dsp.WindowHann,
		MinFreq:       65.0,
		MaxFreq:       2000.0,
		MinConfidence: 0.1,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := detector.Detect(buf.Samples, sampleRate); err != nil {
			b.Fatal(err)
		}
	}
}

// BENCH-04: Micro-benchmark of HPSDetector on a single 4096-sample window.
func BenchmarkHPSDetectorWindow4096(b *testing.B) {
	const (
		sampleRate = 44100
		windowSize = 4096
	)
	buf, err := generator.HarmonicWave(220.0, []float64{1.0, 0.6, 0.4, 0.2}, sampleRate, float64(windowSize)/sampleRate, 0.8)
	if err != nil {
		b.Fatal(err)
	}
	detector := dsp.HPSDetector{
		Window:        dsp.WindowHann,
		MinFreq:       65.0,
		MaxFreq:       2000.0,
		Harmonics:     4,
		MinConfidence: 0.1,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := detector.Detect(buf.Samples, sampleRate); err != nil {
			b.Fatal(err)
		}
	}
}

// BENCH-04 / NFR-01: Single-threaded throughput benchmark over 60 seconds of 44.1 kHz audio.
func BenchmarkAnalyzeStream60s(b *testing.B) {
	const (
		sampleRate = 44100
		duration   = 60.0
	)
	buf, err := generator.HarmonicWave(440.0, []float64{1.0, 0.5, 0.25}, sampleRate, duration, 0.8)
	if err != nil {
		b.Fatal(err)
	}
	cfg := service.DefaultAnalysisConfig()
	svc := service.NewAudioService()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.AnalyzeStream(buf, cfg); err != nil {
			b.Fatal(err)
		}
	}
	elapsedPerOp := b.Elapsed().Seconds() / float64(b.N)
	if elapsedPerOp > 0 {
		b.ReportMetric(duration/elapsedPerOp, "x-realtime")
	}
}

// BENCH-04 / NFR-02: Baseline allocation scaling across increasing audio durations.
func BenchmarkAnalyzeStreamDurationScaling(b *testing.B) {
	const sampleRate = 44100
	cfg := service.DefaultAnalysisConfig()
	svc := service.NewAudioService()

	for _, tc := range []struct {
		name     string
		duration float64
	}{
		{"5s", 5.0},
		{"20s", 20.0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			buf, err := generator.SineWave(440.0, sampleRate, tc.duration, 0.8)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := svc.AnalyzeStream(buf, cfg); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
