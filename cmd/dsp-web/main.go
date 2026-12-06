package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/decoder"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/service"
)

//go:embed static/index.html static/style.css static/app.js
var staticFiles embed.FS

const (
	maxUploadBytes = 32 << 20
	maxJSONBytes   = 1 << 20
	waveformPoints = 1800
)

type server struct {
	analyzer *service.AudioService
}

type analysisResponse struct {
	FileName       string                 `json:"fileName"`
	SampleRate     int                    `json:"sampleRate"`
	Duration       float64                `json:"duration"`
	Channels       int                    `json:"channels"`
	Configuration  service.AnalysisConfig `json:"configuration"`
	Waveform       []waveformPoint        `json:"waveform"`
	Events         []domain.NoteEvent     `json:"events"`
	AudioWavBase64 string                 `json:"audioWavBase64,omitempty"`
}

type waveformPoint struct {
	Min float32 `json:"min"`
	Max float32 `json:"max"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func newServerMux(app *server) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", app.handleIndex)
	mux.HandleFunc("/api/defaults", app.handleDefaults)
	mux.HandleFunc("/api/analyze", app.handleAnalyze)
	mux.HandleFunc("/api/generate", app.handleGenerate)
	mux.HandleFunc("/api/benchmark", app.handleBenchmark)
	mux.Handle("/static/", http.FileServer(http.FS(staticFiles)))
	return mux
}

func main() {
	app := &server{analyzer: service.NewAudioService()}
	httpServer := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           newServerMux(app),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	fmt.Println("Audio DSP Studio: http://localhost:8080")
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Printf("server error: %v\n", err)
	}
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	indexHTML, err := staticFiles.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "No se pudo cargar la interfaz.", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(indexHTML)
}

func (s *server) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAPIError(w, http.StatusMethodNotAllowed, "Usa el formulario de carga para analizar un WAV.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "El archivo supera el límite de 32 MB.")
			return
		}
		writeAPIError(w, http.StatusBadRequest, "No se pudo leer la carga. Selecciona un archivo WAV válido.")
		return
	}
	if r.MultipartForm != nil {
		defer func() {
			_ = r.MultipartForm.RemoveAll()
		}()
	}

	config := service.DefaultAnalysisConfig()
	if rawCfg := strings.TrimSpace(r.FormValue("config")); rawCfg != "" {
		var patch analysisConfigPatch
		if err := json.Unmarshal([]byte(rawCfg), &patch); err != nil {
			writeAPIError(w, http.StatusBadRequest, "La configuración de análisis tiene un formato JSON inválido.")
			return
		}
		config = patch.apply(config)
	}
	if err := config.Validate(); err != nil {
		writeAPIError(w, http.StatusBadRequest, fmt.Sprintf("Configuración inválida: %v", err))
		return
	}

	file, header, err := r.FormFile("audio")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "Selecciona un archivo WAV para continuar.")
		return
	}
	defer func() {
		_ = file.Close()
	}()

	if !strings.EqualFold(filepath.Ext(header.Filename), ".wav") {
		writeAPIError(w, http.StatusUnsupportedMediaType, "El formato no es compatible. Elige un archivo .wav.")
		return
	}
	buffer, err := decoder.DecodeWAV(file)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "No se pudo analizar el archivo. Comprueba que sea WAV PCM de 16 bits.")
		return
	}
	if len(buffer.Samples) == 0 {
		writeAPIError(w, http.StatusUnprocessableEntity, "El archivo WAV no contiene audio para analizar.")
		return
	}

	events, err := s.analyzer.AnalyzeStream(buffer, config)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, fmt.Sprintf("No se pudo completar el análisis: %v", err))
		return
	}
	if events == nil {
		events = []domain.NoteEvent{}
	}

	writeJSON(w, http.StatusOK, analysisResponse{
		FileName:      filepath.Base(header.Filename),
		SampleRate:    buffer.SampleRate,
		Duration:      buffer.Duration(),
		Channels:      buffer.Channels,
		Configuration: config,
		Waveform:      makeWaveform(buffer.Samples, waveformPoints),
		Events:        events,
	})
}

func makeWaveform(samples []float32, maxPoints int) []waveformPoint {
	if len(samples) == 0 || maxPoints <= 0 {
		return []waveformPoint{}
	}
	pointCount := min(len(samples), maxPoints)
	points := make([]waveformPoint, pointCount)
	for point := range points {
		start := point * len(samples) / pointCount
		end := (point + 1) * len(samples) / pointCount
		minimum, maximum := samples[start], samples[start]
		for _, sample := range samples[start+1 : end] {
			minimum = min(minimum, sample)
			maximum = max(maximum, sample)
		}
		points[point] = waveformPoint{Min: minimum, Max: maximum}
	}
	return points
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}
