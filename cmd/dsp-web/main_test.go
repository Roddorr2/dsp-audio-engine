package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	for _, expected := range []string{"DSP / MONITOR", "Sample rate", "timeRuler", "waveform", "pianoRoll", "confidenceMeter", "/static/style.css", "/static/app.js", "LOAD WAV"} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Errorf("embedded application is missing %q", expected)
		}
	}
}

func TestHandleStaticServesEmbeddedStylesAndScript(t *testing.T) {
	handler := http.FileServer(http.FS(staticFiles))
	tests := []struct {
		path        string
		contentType string
		expected    string
	}{
		{path: "/static/style.css", contentType: "text/css", expected: ".transport"},
		{path: "/static/app.js", contentType: "text/javascript", expected: "drawPianoRoll"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tt.path, nil)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, tt.contentType) {
				t.Fatalf("content type = %q, want prefix %q", contentType, tt.contentType)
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
