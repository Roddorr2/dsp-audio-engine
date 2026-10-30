package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

func TestAnalyzeCommandEmitsJSON(t *testing.T) {
	inputPath := filepath.Join(t.TempDir(), "tone.wav")
	if err := os.WriteFile(inputPath, testWAV(), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"analyze", "--input", inputPath, "--method", "peak",
		"--window-size", "1024", "--hop-size", "256", "--max-freq", "2000",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exit code = %d, stderr: %s", code, stderr.String())
	}
	var output analysisOutput
	if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout.String())
	}
	if output.SampleRate != 8192 || len(output.Events) != 1 || output.Events[0].NoteName != "A4" {
		t.Fatalf("unexpected analysis output: %+v", output)
	}
}

func TestAnalyzeCommandReportsMissingInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"analyze", "--input", filepath.Join(t.TempDir(), "missing.wav")}, &stdout, &stderr)
	if code != 1 || stderr.Len() == 0 {
		t.Fatalf("run() = (%d, %q), want a reported error and exit code 1", code, stderr.String())
	}
}

func TestAnalyzeCommandWritesOutputFile(t *testing.T) {
	tempDir := t.TempDir()
	inputPath := filepath.Join(tempDir, "tone.wav")
	outputPath := filepath.Join(tempDir, "analysis.json")
	if err := os.WriteFile(inputPath, testWAV(), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"analyze", "--input", inputPath, "--output", outputPath, "--method", "peak",
		"--window-size", "1024", "--hop-size", "256", "--max-freq", "2000",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exit code = %d, stderr: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected no stdout when --output is set, got %q", stdout.String())
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	var output analysisOutput
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatalf("invalid JSON file: %v", err)
	}
}

func TestAnalysisOutputIncludesEventFields(t *testing.T) {
	data, err := json.Marshal(analysisOutput{Events: []domain.NoteEvent{{NoteName: "A4", Duration: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["events"] == nil || decoded["configuration"] == nil {
		t.Fatalf("missing required JSON fields: %s", data)
	}
}

func testWAV() []byte {
	const sampleRate = 8192
	samples := make([]byte, 44+sampleRate*2)
	copy(samples[0:4], "RIFF")
	putUint32(samples[4:8], uint32(len(samples)-8))
	copy(samples[8:12], "WAVE")
	copy(samples[12:16], "fmt ")
	putUint32(samples[16:20], 16)
	putUint16(samples[20:22], 1)
	putUint16(samples[22:24], 1)
	putUint32(samples[24:28], sampleRate)
	putUint32(samples[28:32], sampleRate*2)
	putUint16(samples[32:34], 2)
	putUint16(samples[34:36], 16)
	copy(samples[36:40], "data")
	putUint32(samples[40:44], sampleRate*2)
	for i := 0; i < sampleRate; i++ {
		value := int16(32767 * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
		putUint16(samples[44+i*2:46+i*2], uint16(value))
	}
	return samples
}

func putUint16(out []byte, value uint16) {
	out[0] = byte(value)
	out[1] = byte(value >> 8)
}

func putUint32(out []byte, value uint32) {
	putUint16(out[:2], uint16(value))
	putUint16(out[2:], uint16(value>>16))
}
