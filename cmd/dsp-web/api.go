package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/benchmark"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/generator"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/service"
)

const (
	maxWebSynthDuration  = 15.0
	minWebSampleRate     = 8000
	maxWebSampleRate     = 96000
	defaultWebSampleRate = 44100
	defaultWebDuration   = 2.0
	defaultWebAmplitude  = 0.5
	defaultWebFreq       = 440.0
	defaultWebEndFreq    = 880.0
	defaultWebSeed       = 42
	defaultWebTolerance  = 10.0
	defaultWebSNR        = 10.0
	defaultHarmonicTol   = 25.0
	defaultNoiseTol      = 25.0
	defaultBenchmarkSR   = 44100
	defaultBenchmarkWin  = 8192
)

var (
	defaultHarmonicWeights = []float64{0.2, 1.0, 0.7, 0.4}
	supportedWindowSizes   = []int{1024, 2048, 4096, 8192}
	supportedHopSizes      = []int{256, 512, 1024, 2048, 4096}
)

type optionDescriptor struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type suiteDescriptor struct {
	ID                    string  `json:"id"`
	Label                 string  `json:"label"`
	DefaultToleranceCents float64 `json:"defaultToleranceCents"`
	UsesSNR               bool    `json:"usesSnr"`
	DefaultSNRDB          float64 `json:"defaultSnrDb,omitempty"`
}

type synthDefaults struct {
	SignalTypes []optionDescriptor `json:"signalTypes"`
	ChirpModes  []optionDescriptor `json:"chirpModes"`
	Frequency   float64            `json:"frequency"`
	EndFreq     float64            `json:"endFreq"`
	Weights     []float64          `json:"weights"`
	SampleRate  int                `json:"sampleRate"`
	Duration    float64            `json:"duration"`
	MaxDuration float64            `json:"maxDuration"`
	Amplitude   float64            `json:"amplitude"`
	SNRDB       float64            `json:"snrDb"`
	Seed        int64              `json:"seed"`
}

type defaultsResponse struct {
	Config      service.AnalysisConfig `json:"config"`
	Methods     []optionDescriptor     `json:"methods"`
	Windows     []optionDescriptor     `json:"windows"`
	WindowSizes []int                  `json:"windowSizes"`
	HopSizes    []int                  `json:"hopSizes"`
	Synth       synthDefaults          `json:"synth"`
	Suites      []suiteDescriptor      `json:"suites"`
}

func (s *server) handleDefaults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAPIError(w, http.StatusMethodNotAllowed, "Usa GET para consultar la configuración predeterminada.")
		return
	}
	writeJSON(w, http.StatusOK, defaultsResponse{
		Config: service.DefaultAnalysisConfig(),
		Methods: []optionDescriptor{
			{Value: string(service.MethodHPS), Label: "HPS"},
			{Value: string(service.MethodPeak), Label: "Peak (Parabolic)"},
		},
		Windows: []optionDescriptor{
			{Value: string(dsp.WindowHann), Label: "Hann"},
			{Value: string(dsp.WindowHamming), Label: "Hamming"},
			{Value: string(dsp.WindowBlackman), Label: "Blackman"},
		},
		WindowSizes: supportedWindowSizes,
		HopSizes:    supportedHopSizes,
		Synth: synthDefaults{
			SignalTypes: []optionDescriptor{
				{Value: "sine", Label: "Sine Wave"},
				{Value: "harmonic", Label: "Harmonic Series"},
				{Value: "chirp", Label: "Chirp Sweep"},
				{Value: "noise", Label: "White Noise"},
			},
			ChirpModes: []optionDescriptor{
				{Value: string(generator.ChirpLinear), Label: "Linear"},
				{Value: string(generator.ChirpLogarithmic), Label: "Logarithmic"},
			},
			Frequency:   defaultWebFreq,
			EndFreq:     defaultWebEndFreq,
			Weights:     defaultHarmonicWeights,
			SampleRate:  defaultWebSampleRate,
			Duration:    defaultWebDuration,
			MaxDuration: maxWebSynthDuration,
			Amplitude:   defaultWebAmplitude,
			SNRDB:       defaultWebSNR,
			Seed:        defaultWebSeed,
		},
		Suites: []suiteDescriptor{
			{
				ID:                    "pure_tones",
				Label:                 "50 Pure Tones (80–1000 Hz)",
				DefaultToleranceCents: defaultWebTolerance,
			},
			{
				ID:                    "harmonic_comparison",
				Label:                 "25 Strong-Overtone Harmonics (HPS vs Peak)",
				DefaultToleranceCents: defaultHarmonicTol,
			},
			{
				ID:                    "snr_10db",
				Label:                 "30 Tones @ 10 dB SNR Noise Robustness",
				DefaultToleranceCents: defaultNoiseTol,
				UsesSNR:               true,
				DefaultSNRDB:          defaultWebSNR,
			},
		},
	})
}

// analysisConfigPatch applies optional UI overrides onto a base AnalysisConfig (RF-18).
type analysisConfigPatch struct {
	Method        *string  `json:"method,omitempty"`
	Window        *string  `json:"window,omitempty"`
	WindowSize    *int     `json:"window_size,omitempty"`
	HopSize       *int     `json:"hop_size,omitempty"`
	MinFreq       *float64 `json:"min_freq,omitempty"`
	MaxFreq       *float64 `json:"max_freq,omitempty"`
	Harmonics     *int     `json:"harmonics,omitempty"`
	MinMagnitude  *float64 `json:"min_magnitude,omitempty"`
	MinConfidence *float64 `json:"min_confidence,omitempty"`
	MinNoteFrames *int     `json:"min_note_frames,omitempty"`
	MaxGapFrames  *int     `json:"max_gap_frames,omitempty"`
}

func (p *analysisConfigPatch) apply(base service.AnalysisConfig) service.AnalysisConfig {
	if p == nil {
		return base
	}
	if p.Method != nil {
		base.Method = service.AnalysisMethod(strings.ToLower(strings.TrimSpace(*p.Method)))
	}
	if p.Window != nil {
		base.Window = dsp.WindowType(strings.ToLower(strings.TrimSpace(*p.Window)))
	}
	if p.WindowSize != nil {
		base.WindowSize = *p.WindowSize
	}
	if p.HopSize != nil {
		base.HopSize = *p.HopSize
	}
	if p.MinFreq != nil {
		base.MinFreq = *p.MinFreq
	}
	if p.MaxFreq != nil {
		base.MaxFreq = *p.MaxFreq
	}
	if p.Harmonics != nil {
		base.Harmonics = *p.Harmonics
	}
	if p.MinMagnitude != nil {
		base.MinMagnitude = *p.MinMagnitude
	}
	if p.MinConfidence != nil {
		base.MinConfidence = *p.MinConfidence
	}
	if p.MinNoteFrames != nil {
		base.MinNoteFrames = *p.MinNoteFrames
	}
	if p.MaxGapFrames != nil {
		base.MaxGapFrames = *p.MaxGapFrames
	}
	return base
}

type generateRequest struct {
	SignalType string               `json:"signalType"`
	Frequency  float64              `json:"frequency"`
	EndFreq    float64              `json:"endFreq"`
	ChirpMode  string               `json:"chirpMode"`
	Weights    []float64            `json:"weights"`
	SampleRate int                  `json:"sampleRate"`
	Duration   float64              `json:"duration"`
	Amplitude  float64              `json:"amplitude"`
	AddNoise   bool                 `json:"addNoise"`
	SNRDB      *float64             `json:"snrDb,omitempty"`
	Seed       *int64               `json:"seed,omitempty"`
	Config     *analysisConfigPatch `json:"config,omitempty"`
}

type benchmarkRequest struct {
	Suite          string               `json:"suite"`
	Seed           *int64               `json:"seed,omitempty"`
	ToleranceCents *float64             `json:"toleranceCents,omitempty"`
	SNRDB          *float64             `json:"snrDb,omitempty"`
	Config         *analysisConfigPatch `json:"config,omitempty"`
}

type benchmarkResponse struct {
	Suite          string                            `json:"suite"`
	Environment    benchmark.EnvironmentInfo         `json:"environment"`
	Configuration  service.AnalysisConfig            `json:"configuration"`
	Seed           int64                             `json:"seed"`
	ToleranceCents float64                           `json:"toleranceCents"`
	SNRDB          float64                           `json:"snrDb,omitempty"`
	Comparison     *benchmark.ComparisonReport       `json:"comparison,omitempty"`
	NoiseReports   []benchmark.NoiseRobustnessReport `json:"noiseReports,omitempty"`
}

// handleGenerate synthesizes a reference signal via internal/generator, analyzes it
// with AudioService, and returns playable in-memory 16-bit WAV audio plus events (RF-16, RF-18).
func (s *server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAPIError(w, http.StatusMethodNotAllowed, "Usa POST para sintetizar una señal de referencia.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	var req generateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "Solicitud JSON inválida para el generador.")
		return
	}

	config := req.Config.apply(service.DefaultAnalysisConfig())
	if err := config.Validate(); err != nil {
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("Configuración de análisis inválida: %v", err))
		return
	}

	if req.SampleRate == 0 {
		req.SampleRate = defaultWebSampleRate
	}
	if req.SampleRate < minWebSampleRate || req.SampleRate > maxWebSampleRate {
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("La tasa de muestreo debe estar entre %d y %d Hz.", minWebSampleRate, maxWebSampleRate))
		return
	}
	if req.Duration == 0 {
		req.Duration = defaultWebDuration
	}
	if math.IsNaN(req.Duration) || math.IsInf(req.Duration, 0) || req.Duration <= 0 || req.Duration > maxWebSynthDuration {
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("La duración debe estar entre 0 y %.0f segundos.", maxWebSynthDuration))
		return
	}
	if req.Amplitude == 0 {
		req.Amplitude = defaultWebAmplitude
	}
	seed := int64(defaultWebSeed)
	if req.Seed != nil {
		seed = *req.Seed
	}
	snrDB := defaultWebSNR
	if req.SNRDB != nil {
		snrDB = *req.SNRDB
	}

	var (
		buf   *domain.AudioBuffer
		label string
		err   error
	)

	switch strings.ToLower(strings.TrimSpace(req.SignalType)) {
	case "sine", "":
		if req.Frequency == 0 {
			req.Frequency = defaultWebFreq
		}
		buf, err = generator.SineWave(req.Frequency, req.SampleRate, req.Duration, req.Amplitude)
		label = fmt.Sprintf("synth-sine-%.0fHz.wav", req.Frequency)
	case "harmonic":
		if req.Frequency == 0 {
			req.Frequency = 220.0
		}
		weights := req.Weights
		if len(weights) == 0 {
			weights = defaultHarmonicWeights
		}
		buf, err = generator.HarmonicWave(req.Frequency, weights, req.SampleRate, req.Duration, req.Amplitude)
		label = fmt.Sprintf("synth-harmonic-%.0fHz.wav", req.Frequency)
	case "chirp":
		if req.Frequency == 0 {
			req.Frequency = 220.0
		}
		if req.EndFreq == 0 {
			req.EndFreq = 880.0
		}
		mode := generator.ChirpMode(strings.ToLower(strings.TrimSpace(req.ChirpMode)))
		if mode == "" {
			mode = generator.ChirpLinear
		}
		buf, err = generator.Chirp(req.Frequency, req.EndFreq, req.SampleRate, req.Duration, req.Amplitude, mode)
		label = fmt.Sprintf("synth-chirp-%.0f-%.0fHz.wav", req.Frequency, req.EndFreq)
	case "noise":
		buf, err = generator.WhiteNoise(req.SampleRate, req.Duration, req.Amplitude, seed)
		label = fmt.Sprintf("synth-noise-seed%d.wav", seed)
	default:
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("Tipo de señal no soportado: %q.", req.SignalType))
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("No se pudo sintetizar la señal: %v", err))
		return
	}

	if req.AddNoise && strings.ToLower(strings.TrimSpace(req.SignalType)) != "noise" {
		buf, err = generator.MixWithSNR(buf, snrDB, seed)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("No se pudo mezclar el ruido SNR: %v", err))
			return
		}
		label = strings.TrimSuffix(label, ".wav") + fmt.Sprintf("-snr%.0fdB.wav", snrDB)
	}

	events, err := s.analyzer.AnalyzeStream(buf, config)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("No se pudo analizar la señal generada: %v", err))
		return
	}
	if events == nil {
		events = []domain.NoteEvent{}
	}

	wavBytes := encodeWAV16(buf)
	writeJSON(w, http.StatusOK, analysisResponse{
		FileName:       label,
		SampleRate:     buf.SampleRate,
		Duration:       buf.Duration(),
		Channels:       buf.Channels,
		Configuration:  config,
		Waveform:       makeWaveform(buf.Samples, waveformPoints),
		Events:         events,
		AudioWavBase64: base64.StdEncoding.EncodeToString(wavBytes),
	})
}

// handleBenchmark executes a deterministic evaluation suite via internal/benchmark
// comparing HPS and Peak detectors on identical reference datasets (RF-17, RF-18).
func (s *server) handleBenchmark(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAPIError(w, http.StatusMethodNotAllowed, "Usa POST para ejecutar una suite de benchmark.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	var req benchmarkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "Solicitud JSON inválida para el benchmark.")
		return
	}

	config := req.Config.apply(service.DefaultAnalysisConfig())
	if err := config.Validate(); err != nil {
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("Configuración de análisis inválida: %v", err))
		return
	}

	seed := int64(defaultWebSeed)
	if req.Seed != nil {
		seed = *req.Seed
	}
	snrDB := defaultWebSNR
	if req.SNRDB != nil {
		snrDB = *req.SNRDB
	}

	windowSize := max(config.WindowSize, defaultBenchmarkWin)
	if windowSize > 16384 {
		windowSize = 16384
	}

	hpsDetector := dsp.HPSDetector{
		Window:        config.Window,
		MinFreq:       config.MinFreq,
		MaxFreq:       config.MaxFreq,
		Harmonics:     max(2, config.Harmonics),
		MinConfidence: config.MinConfidence,
	}
	peakDetector := dsp.PeakDetector{
		Window:        config.Window,
		MinFreq:       config.MinFreq,
		MaxFreq:       config.MaxFreq,
		MinConfidence: config.MinConfidence,
	}
	detectors := map[string]domain.PitchDetector{
		"hps":  hpsDetector,
		"peak": peakDetector,
	}

	suite := strings.ToLower(strings.TrimSpace(req.Suite))
	switch suite {
	case "pure_tones", "":
		suite = "pure_tones"
		tol := defaultWebTolerance
		if req.ToleranceCents != nil {
			tol = *req.ToleranceCents
		}
		cases, err := benchmark.PureToneDataset(50, 80.0, 1000.0, defaultBenchmarkSR, windowSize, 0.8)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error generando dataset: %v", err))
			return
		}
		comp, err := benchmark.Compare(detectors, "pure_tones_50_80_1000Hz", cases, tol, seed)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error ejecutando benchmark: %v", err))
			return
		}
		writeJSON(w, http.StatusOK, benchmarkResponse{
			Suite:          suite,
			Environment:    comp.Environment,
			Configuration:  config,
			Seed:           seed,
			ToleranceCents: tol,
			Comparison:     &comp,
		})

	case "harmonic_comparison":
		tol := defaultHarmonicTol
		if req.ToleranceCents != nil {
			tol = *req.ToleranceCents
		}
		cases, err := benchmark.HarmonicDataset(25, 100.0, 600.0, defaultHarmonicWeights, defaultBenchmarkSR, windowSize, 0.8)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error generando dataset armónico: %v", err))
			return
		}
		comp, err := benchmark.Compare(detectors, "harmonic_strong_overtones_25", cases, tol, seed)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error ejecutando benchmark: %v", err))
			return
		}
		writeJSON(w, http.StatusOK, benchmarkResponse{
			Suite:          suite,
			Environment:    comp.Environment,
			Configuration:  config,
			Seed:           seed,
			ToleranceCents: tol,
			Comparison:     &comp,
		})

	case "snr_10db":
		tol := defaultNoiseTol
		if req.ToleranceCents != nil {
			tol = *req.ToleranceCents
		}
		cases, err := benchmark.PureToneDataset(30, 100.0, 1000.0, defaultBenchmarkSR, windowSize, 0.5)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error generando dataset SNR: %v", err))
			return
		}
		hpsNoise, err := benchmark.EvaluateNoiseRobustness("hps", hpsDetector, cases, snrDB, seed, tol)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error evaluando HPS con ruido: %v", err))
			return
		}
		peakNoise, err := benchmark.EvaluateNoiseRobustness("peak", peakDetector, cases, snrDB, seed, tol)
		if err != nil {
			writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Error evaluando Peak con ruido: %v", err))
			return
		}
		writeJSON(w, http.StatusOK, benchmarkResponse{
			Suite:          suite,
			Environment:    benchmark.CurrentEnvironment(),
			Configuration:  config,
			Seed:           seed,
			ToleranceCents: tol,
			SNRDB:          snrDB,
			NoiseReports:   []benchmark.NoiseRobustnessReport{hpsNoise, peakNoise},
		})

	default:
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("Suite de benchmark no soportada: %q.", req.Suite))
	}
}

// encodeWAV16 serializes a normalized mono AudioBuffer to 16-bit little-endian
// PCM RIFF/WAVE bytes in memory so the browser can play synthesized audio natively.
func encodeWAV16(buf *domain.AudioBuffer) []byte {
	numSamples := len(buf.Samples)
	dataSize := uint32(numSamples * 2)
	out := make([]byte, 44+dataSize)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], 36+dataSize)
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], 1) // Mono
	binary.LittleEndian.PutUint32(out[24:28], uint32(buf.SampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(buf.SampleRate*2))
	binary.LittleEndian.PutUint16(out[32:34], 2)  // BlockAlign
	binary.LittleEndian.PutUint16(out[34:36], 16) // BitsPerSample
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], dataSize)

	for i, s := range buf.Samples {
		clamped := math.Max(-1.0, math.Min(1.0, float64(s)))
		var pcm int16
		if clamped <= -1.0 {
			pcm = -32768
		} else {
			pcm = int16(math.Round(clamped * 32767.0))
		}
		binary.LittleEndian.PutUint16(out[44+i*2:46+i*2], uint16(pcm))
	}
	return out
}
