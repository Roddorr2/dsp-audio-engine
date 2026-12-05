// Package benchmark provides analytical pitch accuracy metrics, deterministic
// reference datasets, and comparative evaluation harnesses for the DSP engine
// (RF-13 / US-10).
package benchmark

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sort"
	"time"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

var (
	// ErrInvalidFrequency indicates a non-positive or non-finite frequency value.
	ErrInvalidFrequency = errors.New("frequency must be finite and positive")
	// ErrInvalidDataset indicates an empty or malformed evaluation dataset or configuration.
	ErrInvalidDataset = errors.New("invalid benchmark dataset or evaluation configuration")
)

// EvalCase pairs a synthesized or recorded audio frame with its ground-truth
// fundamental frequency in Hz.
type EvalCase struct {
	Name    string
	TruthHz float64
	Buffer  *domain.AudioBuffer
}

// CaseResult holds the analytical evaluation outcome for a single EvalCase.
type CaseResult struct {
	Name          string             `json:"name"`
	TruthHz       float64            `json:"truth_hz"`
	DetectedHz    float64            `json:"detected_hz"`
	AbsErrorHz    float64            `json:"abs_error_hz"`
	CentsError    float64            `json:"cents_error"`
	AbsCentsError float64            `json:"abs_cents_error"`
	Confidence    float64            `json:"confidence"`
	Status        domain.PitchStatus `json:"status"`
	Hit           bool               `json:"hit"`
}

// EnvironmentInfo records the runtime and hardware target for reproducibility (BENCH-05).
type EnvironmentInfo struct {
	GoVersion string `json:"go_version"`
	GOOS      string `json:"goos"`
	GOARCH    string `json:"goarch"`
	NumCPU    int    `json:"num_cpu"`
}

// DetectorReport aggregates analytical accuracy and timing metrics for one
// PitchDetector evaluated across a dataset of ground-truth signals.
type DetectorReport struct {
	DetectorName    string          `json:"detector_name"`
	DatasetName     string          `json:"dataset_name"`
	Environment     EnvironmentInfo `json:"environment"`
	Seed            int64           `json:"seed"`
	ToleranceCents  float64         `json:"tolerance_cents"`
	EvaluatedCases  int             `json:"evaluated_cases"`
	ValidDetections int             `json:"valid_detections"`
	Hits            int             `json:"hits"`
	HitRate         float64         `json:"hit_rate"`
	MAEHz           float64         `json:"mae_hz"`
	MeanAbsCents    float64         `json:"mean_abs_cents"`
	MeanSignedCents float64         `json:"mean_signed_cents"`
	P95AbsCents     float64         `json:"p95_abs_cents"`
	MaxAbsCents     float64         `json:"max_abs_cents"`
	AvgWindowMicros float64         `json:"avg_window_micros"`
	Results         []CaseResult    `json:"results"`
}

// ComparisonReport compares multiple PitchDetector implementations over an
// identical set of reference signals (BENCH-02).
type ComparisonReport struct {
	DatasetName    string           `json:"dataset_name"`
	Environment    EnvironmentInfo  `json:"environment"`
	Seed           int64            `json:"seed"`
	ToleranceCents float64          `json:"tolerance_cents"`
	Reports        []DetectorReport `json:"reports"`
}

// NoiseRobustnessReport compares a detector's hit rate on a clean reference
// dataset against the same signals mixed with additive white noise at SNRDB (BENCH-03).
type NoiseRobustnessReport struct {
	DetectorName   string         `json:"detector_name"`
	SNRDB          float64        `json:"snr_db"`
	Seed           int64          `json:"seed"`
	ToleranceCents float64        `json:"tolerance_cents"`
	CleanReport    DetectorReport `json:"clean_report"`
	NoisyReport    DetectorReport `json:"noisy_report"`
	RetentionRate  float64        `json:"retention_rate"`
}

// CurrentEnvironment captures Go runtime and platform metadata.
func CurrentEnvironment() EnvironmentInfo {
	return EnvironmentInfo{
		GoVersion: runtime.Version(),
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		NumCPU:    runtime.NumCPU(),
	}
}

// CentsDeviation returns the signed pitch deviation in cents between detectedHz
// and truthHz under 12-tone equal temperament:
//
//	cents = 1200 * log2(detectedHz / truthHz)
//
// Complexity: O(1) time and O(1) space.
func CentsDeviation(detectedHz, truthHz float64) (float64, error) {
	if !finite(detectedHz) || !finite(truthHz) || detectedHz <= 0 || truthHz <= 0 {
		return 0, ErrInvalidFrequency
	}
	return 1200.0 * math.Log2(detectedHz/truthHz), nil
}

// Percentile computes the p-th percentile (0 <= p <= 100) using linear
// interpolation over an ascending sorted slice. Returns 0 if sortedValues is empty.
//
// Complexity: O(1) time and O(1) space (assumes input is already sorted).
func Percentile(sortedValues []float64, p float64) float64 {
	n := len(sortedValues)
	if n == 0 {
		return 0
	}
	if p <= 0 {
		return sortedValues[0]
	}
	if p >= 100 || n == 1 {
		return sortedValues[n-1]
	}
	rank := (p / 100.0) * float64(n-1)
	lower := int(math.Floor(rank))
	upper := int(math.Ceil(rank))
	if lower == upper {
		return sortedValues[lower]
	}
	weight := rank - float64(lower)
	return sortedValues[lower]*(1.0-weight) + sortedValues[upper]*weight
}

// Evaluate runs detector over every EvalCase in cases and computes analytical
// accuracy metrics (MAE in Hz, mean/P95/max deviation in cents, hit rate, and
// average processing time per window in microseconds).
//
// A case counts as a hit when Status == domain.StatusValid and
// |CentsDeviation(detected, truth)| <= toleranceCents.
//
// Complexity: O(M * (T_detect + log M)) time and O(M) space where M = len(cases).
func Evaluate(
	detectorName string,
	detector domain.PitchDetector,
	datasetName string,
	cases []EvalCase,
	toleranceCents float64,
	seed int64,
) (DetectorReport, error) {
	if detector == nil {
		return DetectorReport{}, fmt.Errorf("%w: detector must not be nil", ErrInvalidDataset)
	}
	if len(cases) == 0 {
		return DetectorReport{}, fmt.Errorf("%w: dataset must contain at least one case", ErrInvalidDataset)
	}
	if !finite(toleranceCents) || toleranceCents <= 0 {
		return DetectorReport{}, fmt.Errorf("%w: tolerance in cents must be finite and positive", ErrInvalidDataset)
	}

	results := make([]CaseResult, len(cases))
	absCentsList := make([]float64, 0, len(cases))

	var (
		totalElapsed    time.Duration
		sumAbsHz        float64
		sumAbsCents     float64
		sumSignedCents  float64
		maxAbsCents     float64
		validDetections int
		hits            int
	)

	for i, tc := range cases {
		if tc.Buffer == nil || tc.Buffer.SampleRate <= 0 || len(tc.Buffer.Samples) == 0 {
			return DetectorReport{}, fmt.Errorf("%w: case %d (%q) has invalid buffer", ErrInvalidDataset, i, tc.Name)
		}
		if !finite(tc.TruthHz) || tc.TruthHz <= 0 {
			return DetectorReport{}, fmt.Errorf("%w: case %d (%q) has invalid truth frequency %v", ErrInvalidFrequency, i, tc.Name, tc.TruthHz)
		}

		start := time.Now()
		estimate, err := detector.Detect(tc.Buffer.Samples, tc.Buffer.SampleRate)
		totalElapsed += time.Since(start)
		if err != nil {
			return DetectorReport{}, fmt.Errorf("evaluate case %d (%q): %w", i, tc.Name, err)
		}

		res := CaseResult{
			Name:       tc.Name,
			TruthHz:    tc.TruthHz,
			DetectedHz: estimate.Frequency,
			Confidence: estimate.Confidence,
			Status:     estimate.Status,
		}
		if estimate.Status == domain.StatusValid && estimate.Frequency > 0 && finite(estimate.Frequency) {
			centsErr, err := CentsDeviation(estimate.Frequency, tc.TruthHz)
			if err != nil {
				return DetectorReport{}, err
			}
			absHz := math.Abs(estimate.Frequency - tc.TruthHz)
			absCents := math.Abs(centsErr)
			res.AbsErrorHz = absHz
			res.CentsError = centsErr
			res.AbsCentsError = absCents
			res.Hit = absCents <= toleranceCents

			validDetections++
			sumAbsHz += absHz
			sumAbsCents += absCents
			sumSignedCents += centsErr
			if absCents > maxAbsCents {
				maxAbsCents = absCents
			}
			if res.Hit {
				hits++
			}
			absCentsList = append(absCentsList, absCents)
		}
		results[i] = res
	}

	sort.Float64s(absCentsList)

	report := DetectorReport{
		DetectorName:    detectorName,
		DatasetName:     datasetName,
		Environment:     CurrentEnvironment(),
		Seed:            seed,
		ToleranceCents:  toleranceCents,
		EvaluatedCases:  len(cases),
		ValidDetections: validDetections,
		Hits:            hits,
		HitRate:         float64(hits) / float64(len(cases)),
		P95AbsCents:     Percentile(absCentsList, 95.0),
		MaxAbsCents:     maxAbsCents,
		AvgWindowMicros: float64(totalElapsed.Microseconds()) / float64(len(cases)),
		Results:         results,
	}
	if validDetections > 0 {
		report.MAEHz = sumAbsHz / float64(validDetections)
		report.MeanAbsCents = sumAbsCents / float64(validDetections)
		report.MeanSignedCents = sumSignedCents / float64(validDetections)
	}
	return report, nil
}

// Compare evaluates every detector in detectors over the identical cases slice
// and returns a deterministic report ordered alphabetically by detector name (BENCH-02).
//
// Complexity: O(D * M * (T_detect + log M)) time where D = len(detectors) and M = len(cases).
func Compare(
	detectors map[string]domain.PitchDetector,
	datasetName string,
	cases []EvalCase,
	toleranceCents float64,
	seed int64,
) (ComparisonReport, error) {
	if len(detectors) == 0 {
		return ComparisonReport{}, fmt.Errorf("%w: at least one detector is required", ErrInvalidDataset)
	}

	names := make([]string, 0, len(detectors))
	for name := range detectors {
		names = append(names, name)
	}
	sort.Strings(names)

	reports := make([]DetectorReport, 0, len(names))
	for _, name := range names {
		report, err := Evaluate(name, detectors[name], datasetName, cases, toleranceCents, seed)
		if err != nil {
			return ComparisonReport{}, err
		}
		reports = append(reports, report)
	}
	return ComparisonReport{
		DatasetName:    datasetName,
		Environment:    CurrentEnvironment(),
		Seed:           seed,
		ToleranceCents: toleranceCents,
		Reports:        reports,
	}, nil
}

// EvaluateNoiseRobustness evaluates a detector on cleanCases and on a noisy
// copy mixed at snrDB with the given deterministic seed, computing the hit-rate
// retention relative to the clean baseline (US-10 Scenario 2 / BENCH-03).
//
// Complexity: O(M * (N + T_detect + log M)) time where M = len(cleanCases) and N is window size.
func EvaluateNoiseRobustness(
	detectorName string,
	detector domain.PitchDetector,
	cleanCases []EvalCase,
	snrDB float64,
	seed int64,
	toleranceCents float64,
) (NoiseRobustnessReport, error) {
	cleanReport, err := Evaluate(detectorName, detector, "clean", cleanCases, toleranceCents, seed)
	if err != nil {
		return NoiseRobustnessReport{}, err
	}
	noisyCases, err := NoisyDataset(cleanCases, snrDB, seed)
	if err != nil {
		return NoiseRobustnessReport{}, err
	}
	noisyName := fmt.Sprintf("snr_%.1fdB", snrDB)
	noisyReport, err := Evaluate(detectorName, detector, noisyName, noisyCases, toleranceCents, seed)
	if err != nil {
		return NoiseRobustnessReport{}, err
	}

	retention := 0.0
	if cleanReport.HitRate > 0 {
		retention = noisyReport.HitRate / cleanReport.HitRate
	}
	return NoiseRobustnessReport{
		DetectorName:   detectorName,
		SNRDB:          snrDB,
		Seed:           seed,
		ToleranceCents: toleranceCents,
		CleanReport:    cleanReport,
		NoisyReport:    noisyReport,
		RetentionRate:  retention,
	}, nil
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
