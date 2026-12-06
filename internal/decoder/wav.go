// Package decoder parses uncompressed 16-bit PCM RIFF/WAVE streams into
// normalized mono float32 AudioBuffers without external dependencies (RF-01–RF-03).
package decoder

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/Roddorr2/audio-dsp-engine.git/internal/domain"
)

var (
	// ErrInvalidHeader indicates missing or mismatched RIFF/WAVE container identifiers.
	ErrInvalidHeader = errors.New("invalid RIFF/WAVE header")
	// ErrUnsupportedWAV indicates non-PCM encoding or a bit depth other than 16 bits.
	ErrUnsupportedWAV = errors.New("unsupported WAV format")
	// ErrMalformedWAV indicates structurally inconsistent RIFF/fmt/data chunks.
	ErrMalformedWAV = errors.New("malformed WAV file")
	// ErrTruncatedWAV indicates an unexpected EOF while reading headers or audio payload.
	ErrTruncatedWAV = errors.New("truncated WAV file")
	// ErrMissingData indicates a valid fmt chunk with no accompanying audio data chunk.
	ErrMissingData = errors.New("WAV data chunk is missing")
)

const decodeChunkSize = 32 * 1024

// DecodeWAV decodes 16-bit PCM RIFF/WAVE audio and downmixes it to mono.
func DecodeWAV(r io.Reader) (*domain.AudioBuffer, error) {
	if r == nil {
		return nil, ErrTruncatedWAV
	}
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return nil, ErrInvalidHeader
	}

	riffRemaining := int64(binary.LittleEndian.Uint32(header[4:8])) - 4
	if riffRemaining < 0 {
		return nil, ErrMalformedWAV
	}

	var sampleRate uint32
	var channels uint16
	var blockAlign uint16
	foundFormat := false

	for riffRemaining >= 8 {
		var chunkHeader [8]byte
		if _, err := io.ReadFull(r, chunkHeader[:]); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
		}
		riffRemaining -= 8

		chunkID := string(chunkHeader[:4])
		chunkSize := uint64(binary.LittleEndian.Uint32(chunkHeader[4:8]))
		if chunkSize > uint64(riffRemaining) {
			return nil, fmt.Errorf("%w: chunk %q declares %d bytes with %d RIFF bytes remaining",
				ErrMalformedWAV, chunkID, chunkSize, riffRemaining)
		}

		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return nil, fmt.Errorf("%w: fmt chunk is shorter than 16 bytes", ErrMalformedWAV)
			}
			var format [16]byte
			if _, err := io.ReadFull(r, format[:]); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
			}
			audioFormat := binary.LittleEndian.Uint16(format[0:2])
			channels = binary.LittleEndian.Uint16(format[2:4])
			sampleRate = binary.LittleEndian.Uint32(format[4:8])
			byteRate := binary.LittleEndian.Uint32(format[8:12])
			blockAlign = binary.LittleEndian.Uint16(format[12:14])
			bitsPerSample := binary.LittleEndian.Uint16(format[14:16])

			if audioFormat != 1 || bitsPerSample != 16 {
				return nil, ErrUnsupportedWAV
			}
			if channels == 0 || sampleRate == 0 ||
				uint32(blockAlign) != uint32(channels)*2 ||
				uint64(byteRate) != uint64(sampleRate)*uint64(blockAlign) {
				return nil, fmt.Errorf("%w: inconsistent PCM format fields", ErrMalformedWAV)
			}
			if _, err := io.CopyN(io.Discard, r, int64(chunkSize-16)); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
			}
			foundFormat = true
		case "data":
			if !foundFormat {
				return nil, fmt.Errorf("%w: data chunk appears before fmt chunk", ErrMalformedWAV)
			}
			if chunkSize%uint64(blockAlign) != 0 {
				return nil, fmt.Errorf("%w: data chunk ends in a partial audio frame", ErrMalformedWAV)
			}
			samples, err := decodeSamples(r, chunkSize, channels, blockAlign)
			if err != nil {
				return nil, err
			}
			return &domain.AudioBuffer{
				SampleRate: int(sampleRate),
				Channels:   1,
				Samples:    samples,
			}, nil
		default:
			if _, err := io.CopyN(io.Discard, r, int64(chunkSize)); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
			}
		}

		riffRemaining -= int64(chunkSize)
		if chunkSize%2 != 0 {
			if riffRemaining == 0 {
				return nil, ErrMalformedWAV
			}
			var padding [1]byte
			if _, err := io.ReadFull(r, padding[:]); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
			}
			riffRemaining--
		}
	}

	if !foundFormat {
		return nil, fmt.Errorf("%w: missing data chunk or incomplete RIFF chunks", ErrMalformedWAV)
	}
	if riffRemaining != 0 {
		return nil, fmt.Errorf("%w: incomplete RIFF chunk header", ErrMalformedWAV)
	}
	return nil, ErrMissingData
}

func decodeSamples(r io.Reader, dataSize uint64, channels, blockAlign uint16) ([]float32, error) {
	frameSize := int(blockAlign)
	framesPerChunk := decodeChunkSize / frameSize
	if framesPerChunk == 0 {
		framesPerChunk = 1
	}
	raw := make([]byte, framesPerChunk*frameSize)
	samples := make([]float32, 0)
	framesRemaining := dataSize / uint64(blockAlign)

	for framesRemaining > 0 {
		frames := uint64(framesPerChunk)
		if frames > framesRemaining {
			frames = framesRemaining
		}
		byteCount := int(frames) * frameSize
		if _, err := io.ReadFull(r, raw[:byteCount]); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTruncatedWAV, err)
		}
		for offset := 0; offset < byteCount; offset += frameSize {
			var sum float64
			for channel := 0; channel < int(channels); channel++ {
				sample := int16(binary.LittleEndian.Uint16(raw[offset+channel*2:]))
				sum += float64(sample) / 32768.0
			}
			samples = append(samples, float32(sum/float64(channels)))
		}
		framesRemaining -= frames
	}
	return samples, nil
}
