package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/decoder"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/dsp"
	"github.com/Roddorr2/audio-dsp-engine.git/internal/service"
)

type analysisOutput struct {
	SampleRate    int                    `json:"sample_rate"`
	Duration      float64                `json:"duration_seconds"`
	Configuration service.AnalysisConfig `json:"configuration"`
	Events        []domain.NoteEvent     `json:"events"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "analyze" {
		_, _ = fmt.Fprintln(stderr, "usage: dsp-engine analyze --input <file.wav> [options]")
		return 2
	}

	config := service.DefaultAnalysisConfig()
	flags := flag.NewFlagSet("analyze", flag.ContinueOnError)
	flags.SetOutput(stderr)
	inputPath := flags.String("input", "", "path to a 16-bit PCM WAV file")
	outputPath := flags.String("output", "", "write JSON to this file instead of stdout")
	method := flags.String("method", string(config.Method), "pitch detection method: hps or peak")
	format := flags.String("format", "json", "output format (json)")
	windowSize := flags.Int("window-size", config.WindowSize, "analysis window size (power of two)")
	hopSize := flags.Int("hop-size", config.HopSize, "hop size in samples")
	minFreq := flags.Float64("min-freq", config.MinFreq, "minimum pitch frequency in Hz")
	maxFreq := flags.Float64("max-freq", config.MaxFreq, "maximum pitch frequency in Hz")
	window := flags.String("window", string(config.Window), "window function: hann, hamming, or blackman")
	harmonics := flags.Int("harmonics", config.Harmonics, "number of HPS harmonics")
	minMagnitude := flags.Float64("min-magnitude", config.MinMagnitude, "minimum spectral magnitude")
	minConfidence := flags.Float64("min-confidence", config.MinConfidence, "minimum normalized pitch confidence")
	minNoteFrames := flags.Int("min-note-frames", config.MinNoteFrames, "minimum consecutive valid frames to confirm a note")
	maxGapFrames := flags.Int("max-gap-frames", config.MaxGapFrames, "maximum transient glitch frames bridged inside a note")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if *inputPath == "" {
		_, _ = fmt.Fprintln(stderr, "an input WAV file is required (--input)")
		return 2
	}
	if strings.ToLower(*format) != "json" {
		_, _ = fmt.Fprintf(stderr, "unsupported output format %q (only json is supported)\n", *format)
		return 2
	}

	config.Method = service.AnalysisMethod(strings.ToLower(*method))
	config.WindowSize = *windowSize
	config.HopSize = *hopSize
	config.MinFreq = *minFreq
	config.MaxFreq = *maxFreq
	config.Window = dsp.WindowType(strings.ToLower(*window))
	config.Harmonics = *harmonics
	config.MinMagnitude = *minMagnitude
	config.MinConfidence = *minConfidence
	config.MinNoteFrames = *minNoteFrames
	config.MaxGapFrames = *maxGapFrames
	if err := config.Validate(); err != nil {
		_, _ = fmt.Fprintf(stderr, "invalid analysis configuration: %v\n", err)
		return 2
	}

	input, err := os.Open(*inputPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "open input: %v\n", err)
		return 1
	}
	buffer, decodeErr := decoder.DecodeWAV(input)
	closeErr := input.Close()
	if decodeErr != nil {
		_, _ = fmt.Fprintf(stderr, "decode input: %v\n", decodeErr)
		return 1
	}
	if closeErr != nil {
		_, _ = fmt.Fprintf(stderr, "close input: %v\n", closeErr)
		return 1
	}

	events, err := service.NewAudioService().AnalyzeStream(buffer, config)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "analyze input: %v\n", err)
		return 1
	}
	if events == nil {
		events = []domain.NoteEvent{}
	}
	result := analysisOutput{
		SampleRate:    buffer.SampleRate,
		Duration:      buffer.Duration(),
		Configuration: config,
		Events:        events,
	}

	var output io.Writer = stdout
	var outputFile *os.File
	if *outputPath != "" {
		outputFile, err = os.Create(*outputPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "create output: %v\n", err)
			return 1
		}
		output = outputFile
	}
	encodeErr := json.NewEncoder(output).Encode(result)
	if outputFile != nil {
		closeErr = outputFile.Close()
	}
	if encodeErr != nil {
		_, _ = fmt.Fprintf(stderr, "write JSON output: %v\n", encodeErr)
		return 1
	}
	if closeErr != nil {
		_, _ = fmt.Fprintf(stderr, "close output: %v\n", closeErr)
		return 1
	}
	return 0
}
