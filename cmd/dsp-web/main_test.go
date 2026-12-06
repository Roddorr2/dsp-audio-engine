package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/decoder"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/service"
)

func TestHandleIndexServesEmbeddedApplication(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	app.handleIndex(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("content type = %q, want HTML", contentType)
	}
	for _, expected := range []string{"DSP / MONITOR", "Sample rate", "timeRuler", "waveform", "pianoRoll", "confidenceMeter", "/static/style.css", "/static/app.js", "LOAD WAV", "synthPanel", "configPanel", "benchPanel"} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Errorf("embedded application is missing %q", expected)
		}
	}
	for _, forbidden := range []string{"RF-", "AnalysisConfig.Validate"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Errorf("embedded UI leaks internal metadata %q", forbidden)
		}
	}
}

func TestHandleDefaultsReturnsSingleSourceOfTruth(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}

	req := httptest.NewRequest(http.MethodGet, "/api/defaults", nil)
	rec := httptest.NewRecorder()
	app.handleDefaults(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var got defaultsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	wantCfg := service.DefaultAnalysisConfig()
	if got.Config != wantCfg {
		t.Fatalf("defaults config = %+v, want %+v", got.Config, wantCfg)
	}
	if len(got.Methods) < 2 || len(got.Windows) < 3 || len(got.Suites) < 3 || len(got.Synth.SignalTypes) < 4 {
		t.Fatalf("incomplete defaults metadata: %+v", got)
	}

	badReq := httptest.NewRequest(http.MethodPost, "/api/defaults", nil)
	badRec := httptest.NewRecorder()
	app.handleDefaults(badRec, badReq)
	if badRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/defaults status = %d, want 405", badRec.Code)
	}
}

func TestHandleStaticServesEmbeddedStylesAndScript(t *testing.T) {
	handler := http.FileServer(http.FS(staticFiles))
	tests := []struct {
		path         string
		contentTypes []string
		expected     string
	}{
		{path: "/static/style.css", contentTypes: []string{"text/css"}, expected: ".transport"},
		{path: "/static/app.js", contentTypes: []string{"text/javascript", "application/javascript"}, expected: "drawPianoRoll"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tt.path, nil)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			contentType := response.Header().Get("Content-Type")
			matched := false
			for _, prefix := range tt.contentTypes {
				if strings.HasPrefix(contentType, prefix) {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("content type = %q, want one of prefixes %v", contentType, tt.contentTypes)
			}
			if !strings.Contains(response.Body.String(), tt.expected) {
				t.Errorf("asset is missing %q", tt.expected)
			}
		})
	}
}

func TestHandleAnalyzeReturnsWaveformAndNotes(t *testing.T) {
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	part, err := form.CreateFormFile("audio", "tone.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(testWAV()); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	app := &server{analyzer: service.NewAudioService()}
	request := httptest.NewRequest(http.MethodPost, "/api/analyze", body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()

	app.handleAnalyze(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, response: %s", response.Code, response.Body.String())
	}
	var result analysisResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("invalid analysis response: %v", err)
	}
	if result.FileName != "tone.wav" || result.SampleRate != 8192 || result.Duration != 1 {
		t.Fatalf("unexpected analysis metadata: %+v", result)
	}
	if result.Channels != 1 {
		t.Fatalf("channels = %d, want mono analysis channel", result.Channels)
	}
	if len(result.Waveform) == 0 || len(result.Waveform) > waveformPoints {
		t.Fatalf("waveform has unexpected point count: %d", len(result.Waveform))
	}
	if len(result.Events) == 0 || result.Events[0].NoteName != "A4" {
		t.Fatalf("expected detected A4, got %+v", result.Events)
	}
	if result.Events[0].Confidence <= 0 || result.Events[0].Confidence > 1 {
		t.Fatalf("event confidence is not normalized: %f", result.Events[0].Confidence)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("analysis response should not be cached")
	}
}

func TestHandleAnalyzeRejectsMissingAndUnsupportedFiles(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}
	tests := []struct {
		name        string
		filename    string
		content     []byte
		wantStatus  int
		wantMessage string
	}{
		{name: "missing file", wantStatus: http.StatusBadRequest, wantMessage: "Selecciona un archivo WAV"},
		{name: "wrong extension", filename: "tone.mp3", content: []byte("audio"), wantStatus: http.StatusUnsupportedMediaType, wantMessage: ".wav"},
		{name: "invalid WAV", filename: "broken.wav", content: []byte("invalid"), wantStatus: http.StatusUnprocessableEntity, wantMessage: "WAV PCM de 16 bits"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := &bytes.Buffer{}
			form := multipart.NewWriter(body)
			if tt.filename != "" {
				part, err := form.CreateFormFile("audio", tt.filename)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write(tt.content); err != nil {
					t.Fatal(err)
				}
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/analyze", body)
			request.Header.Set("Content-Type", form.FormDataContentType())
			response := httptest.NewRecorder()

			app.handleAnalyze(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, tt.wantStatus, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), tt.wantMessage) {
				t.Fatalf("error response %q does not contain %q", response.Body.String(), tt.wantMessage)
			}
		})
	}
}

func TestHandleAnalyzeRejectsWrongMethod(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}
	request := httptest.NewRequest(http.MethodGet, "/api/analyze", nil)
	response := httptest.NewRecorder()

	app.handleAnalyze(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
	if response.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("Allow header = %q, want POST", response.Header().Get("Allow"))
	}
}

// WEB-05: Custom AnalysisConfig overrides on POST /api/analyze.
func TestHandleAnalyzeAppliesAndValidatesConfig(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}

	t.Run("applies valid custom config", func(t *testing.T) {
		body := &bytes.Buffer{}
		form := multipart.NewWriter(body)
		if err := form.WriteField("config", `{"method":"peak","window":"hamming","window_size":1024,"hop_size":256,"min_note_frames":2,"max_gap_frames":1}`); err != nil {
			t.Fatal(err)
		}
		part, err := form.CreateFormFile("audio", "tone.wav")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(testWAV()); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, "/api/analyze", body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		app.handleAnalyze(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var result analysisResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Configuration.Method != service.MethodPeak || result.Configuration.WindowSize != 1024 {
			t.Fatalf("custom config not applied: %+v", result.Configuration)
		}
		if len(result.Events) != 1 || result.Events[0].NoteName != "A4" {
			t.Fatalf("expected A4 event, got %+v", result.Events)
		}
	})

	t.Run("rejects invalid config", func(t *testing.T) {
		body := &bytes.Buffer{}
		form := multipart.NewWriter(body)
		_ = form.WriteField("config", `{"min_freq":1000,"max_freq":500}`)
		_ = form.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/analyze", body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		app.handleAnalyze(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
		}
	})
}

// WEB-04 & WEB-05: POST /api/generate synthesizes playable WAV + detects notes.
func TestHandleGenerateSynthesizesAnalyzesAndRoundTripsWAV(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}

	cases := []struct {
		name         string
		payload      string
		wantNote     string
		wantMinNotes int
	}{
		{
			name:         "sine 440Hz",
			payload:      `{"signalType":"sine","frequency":440,"duration":1.0,"sampleRate":44100,"config":{"method":"peak"}}`,
			wantNote:     "A4",
			wantMinNotes: 1,
		},
		{
			name:         "harmonic 220Hz strong overtones with HPS",
			payload:      `{"signalType":"harmonic","frequency":220,"weights":[0.2,1.0,0.7,0.4],"duration":1.0,"config":{"method":"hps","harmonics":4}}`,
			wantNote:     "A3",
			wantMinNotes: 1,
		},
		{
			name:         "chirp logarithmic",
			payload:      `{"signalType":"chirp","frequency":220,"endFreq":440,"chirpMode":"logarithmic","duration":1.0,"config":{"method":"peak"}}`,
			wantMinNotes: 1,
		},
		{
			name:         "sine with 10 dB SNR noise",
			payload:      `{"signalType":"sine","frequency":440,"duration":1.0,"addNoise":true,"snrDb":10,"seed":42,"config":{"method":"peak","min_confidence":0.05}}`,
			wantNote:     "A4",
			wantMinNotes: 1,
		},
		{
			name:         "white noise",
			payload:      `{"signalType":"noise","duration":0.5,"seed":42}`,
			wantMinNotes: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/generate", strings.NewReader(tc.payload))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			app.handleGenerate(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			var res analysisResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
				t.Fatalf("invalid JSON: %v", err)
			}
			if res.AudioWavBase64 == "" {
				t.Fatal("expected non-empty audioWavBase64")
			}
			wavBytes, err := base64.StdEncoding.DecodeString(res.AudioWavBase64)
			if err != nil {
				t.Fatalf("base64 decode failed: %v", err)
			}
			decodedBuf, err := decoder.DecodeWAV(bytes.NewReader(wavBytes))
			if err != nil {
				t.Fatalf("round-trip DecodeWAV failed: %v", err)
			}
			if decodedBuf.SampleRate != res.SampleRate || decodedBuf.Channels != 1 {
				t.Fatalf("round-trip WAV metadata mismatch: %+v vs %+v", decodedBuf, res)
			}
			if len(res.Events) < tc.wantMinNotes {
				t.Fatalf("len(Events) = %d, want >= %d", len(res.Events), tc.wantMinNotes)
			}
			if tc.wantNote != "" && res.Events[0].NoteName != tc.wantNote {
				t.Fatalf("first note = %q, want %q", res.Events[0].NoteName, tc.wantNote)
			}
		})
	}

	t.Run("rejects invalid generate requests", func(t *testing.T) {
		badCases := []struct {
			name       string
			method     string
			body       string
			wantStatus int
		}{
			{"wrong method", http.MethodGet, "", http.StatusMethodNotAllowed},
			{"malformed JSON", http.MethodPost, "{bad", http.StatusBadRequest},
			{"unsupported signal", http.MethodPost, `{"signalType":"square"}`, http.StatusBadRequest},
			{"excessive duration", http.MethodPost, `{"signalType":"sine","duration":60}`, http.StatusBadRequest},
			{"invalid config", http.MethodPost, `{"signalType":"sine","config":{"window_size":1000}}`, http.StatusBadRequest},
			{"aliasing freq", http.MethodPost, `{"signalType":"sine","frequency":30000,"sampleRate":44100}`, http.StatusUnprocessableEntity},
		}
		for _, bc := range badCases {
			t.Run(bc.name, func(t *testing.T) {
				req := httptest.NewRequest(bc.method, "/api/generate", strings.NewReader(bc.body))
				rec := httptest.NewRecorder()
				app.handleGenerate(rec, req)
				if rec.Code != bc.wantStatus {
					t.Fatalf("status = %d, want %d: %s", rec.Code, bc.wantStatus, rec.Body.String())
				}
			})
		}
	})
}

// WEB-06: POST /api/benchmark executes deterministic RF-13 suites.
func TestHandleBenchmarkSuitesAndValidation(t *testing.T) {
	app := &server{analyzer: service.NewAudioService()}

	t.Run("pure tones suite", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/benchmark", strings.NewReader(`{"suite":"pure_tones","seed":42,"toleranceCents":10}`))
		rec := httptest.NewRecorder()
		app.handleBenchmark(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var res benchmarkResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if res.Comparison == nil || len(res.Comparison.Reports) != 2 {
			t.Fatalf("expected 2 detector reports (hps & peak), got %+v", res.Comparison)
		}
		if res.Environment.GoVersion == "" {
			t.Fatalf("expected environment metadata, got %+v", res.Environment)
		}
	})

	t.Run("harmonic comparison suite", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/benchmark", strings.NewReader(`{"suite":"harmonic_comparison","seed":42}`))
		rec := httptest.NewRecorder()
		app.handleBenchmark(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var res benchmarkResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if res.Comparison == nil || res.Comparison.Reports[0].HitRate <= res.Comparison.Reports[1].HitRate {
			t.Fatalf("expected HPS to outperform Peak on harmonic suite: %+v", res.Comparison)
		}
	})

	t.Run("snr 10dB suite", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/benchmark", strings.NewReader(`{"suite":"snr_10db","seed":42,"snrDb":10}`))
		rec := httptest.NewRecorder()
		app.handleBenchmark(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var res benchmarkResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if len(res.NoiseReports) != 2 {
			t.Fatalf("expected 2 noise robustness reports, got %d", len(res.NoiseReports))
		}
	})

	t.Run("rejects invalid benchmark requests", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/benchmark", nil)
		rec := httptest.NewRecorder()
		app.handleBenchmark(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET status = %d, want 405", rec.Code)
		}

		req = httptest.NewRequest(http.MethodPost, "/api/benchmark", strings.NewReader(`{"suite":"unknown"}`))
		rec = httptest.NewRecorder()
		app.handleBenchmark(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("unknown suite status = %d, want 400", rec.Code)
		}
	})
}

func testWAV() []byte {
	const sampleRate = 8192
	data := make([]byte, 44+sampleRate*2)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
	copy(data[8:12], "WAVE")
	copy(data[12:16], "fmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], sampleRate)
	binary.LittleEndian.PutUint32(data[28:32], sampleRate*2)
	binary.LittleEndian.PutUint16(data[32:34], 2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], sampleRate*2)
	for sample := 0; sample < sampleRate; sample++ {
		value := int16(32767 * math.Sin(2*math.Pi*440*float64(sample)/sampleRate))
		binary.LittleEndian.PutUint16(data[44+sample*2:], uint16(value))
	}
	return data
}
