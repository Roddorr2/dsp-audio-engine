package decoder

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestDecodeWAVDownmixesStereoToMono(t *testing.T) {
	data := wavFile(2, 44100, []int16{32767, -32768, 16384, 16384})
	buffer, err := DecodeWAV(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if buffer.SampleRate != 44100 || buffer.Channels != 1 {
		t.Fatalf("unexpected audio format: sample rate %d, channels %d", buffer.SampleRate, buffer.Channels)
	}
	if len(buffer.Samples) != 2 {
		t.Fatalf("got %d mono samples, want 2", len(buffer.Samples))
	}
	if buffer.Samples[0] < -0.00002 || buffer.Samples[0] > 0.00002 ||
		buffer.Samples[1] < 0.499 || buffer.Samples[1] > 0.501 {
		t.Fatalf("unexpected downmixed samples: %v", buffer.Samples)
	}
}

func TestDecodeWAVRejectsMalformedInputs(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "invalid header", data: []byte("not a wav"), want: ErrTruncatedWAV},
		{name: "wrong container", data: []byte("NOPE\x00\x00\x00\x00WAVE"), want: ErrInvalidHeader},
		{name: "truncated data", data: wavFileWithDeclaredSize(1, 44100, []int16{10}, 8), want: ErrTruncatedWAV},
		{name: "unsupported encoding", data: wavFileWithEncoding(1, 44100, 3, 16, []int16{10}), want: ErrUnsupportedWAV},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DecodeWAV(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.want) {
				t.Fatalf("DecodeWAV() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDecodeWAVReturnsTypedErrorsForInvalidFiles(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "empty", data: []byte{}, want: ErrTruncatedWAV},
		{name: "truncated RIFF header", data: []byte("RIFF\x04\x00"), want: ErrTruncatedWAV},
		{name: "invalid RIFF/WAVE identifier", data: []byte("NOPE\x04\x00\x00\x00WAVE"), want: ErrInvalidHeader},
		{name: "missing data chunk", data: wavWithoutDataChunk(), want: ErrMissingData},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DecodeWAV(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.want) {
				t.Fatalf("DecodeWAV() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestDecodeWAVRejectsNilReader(t *testing.T) {
	if _, err := DecodeWAV(nil); !errors.Is(err, ErrTruncatedWAV) {
		t.Fatalf("DecodeWAV(nil) error = %v, want %v", err, ErrTruncatedWAV)
	}
}

func TestDecodeWAVRejectsMalformedChunkLayouts(t *testing.T) {
	validFormat := wavFormatChunk(1, 44100, 1, 16)
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "RIFF size below WAVE form size", data: rawWAVWithSize(0), want: ErrMalformedWAV},
		{name: "truncated chunk header", data: rawWAVWithSize(12), want: ErrTruncatedWAV},
		{name: "chunk exceeds RIFF boundary", data: rawWAVWithSize(12, wavChunk{id: "JUNK", size: 5}), want: ErrMalformedWAV},
		{name: "fmt chunk too short", data: rawWAV(wavChunk{id: "fmt ", size: 8, data: make([]byte, 8)}), want: ErrMalformedWAV},
		{name: "truncated fmt payload", data: rawWAVWithSize(28, wavChunk{id: "fmt ", size: 16, data: make([]byte, 8)}), want: ErrTruncatedWAV},
		{name: "unsupported bit depth", data: rawWAV(wavFormatChunk(1, 44100, 1, 8)), want: ErrUnsupportedWAV},
		{name: "invalid channel count", data: rawWAV(wavFormatChunk(1, 44100, 0, 16)), want: ErrMalformedWAV},
		{name: "truncated fmt extension", data: rawWAVWithSize(30, wavChunk{id: "fmt ", size: 18, data: validFormat.data}), want: ErrTruncatedWAV},
		{name: "data before format", data: rawWAV(wavChunk{id: "data"}), want: ErrMalformedWAV},
		{name: "partial frame", data: rawWAV(wavFormatChunk(1, 44100, 1, 16), wavChunk{id: "data", size: 1, data: []byte{1}}), want: ErrMalformedWAV},
		{name: "truncated unknown chunk", data: rawWAVWithSize(14, wavChunk{id: "JUNK", size: 2, data: []byte{1}}), want: ErrTruncatedWAV},
		{name: "missing odd chunk padding", data: rawWAVWithSize(13, wavChunk{id: "JUNK", size: 1, data: []byte{1}}), want: ErrMalformedWAV},
		{name: "truncated odd chunk padding", data: rawWAVWithoutPadding(14, wavChunk{id: "JUNK", size: 1, data: []byte{1}}), want: ErrTruncatedWAV},
		{name: "trailing incomplete chunk header", data: rawWAV(wavFormatChunk(1, 44100, 1, 16), wavChunk{id: "JUNK", size: 0, data: []byte{1, 2, 3, 4}}), want: ErrMalformedWAV},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DecodeWAV(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.want) {
				t.Fatalf("DecodeWAV() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestDecodeWAVSkipsUnknownChunksAndPadding(t *testing.T) {
	data := rawWAV(
		wavChunk{id: "JUNK", size: 1, data: []byte{0x7f}},
		wavFormatChunk(1, 44100, 1, 16),
		wavChunk{id: "data", size: 2, data: []byte{0x00, 0x40}},
	)
	buffer, err := DecodeWAV(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(buffer.Samples) != 1 || buffer.Samples[0] < 0.499 || buffer.Samples[0] > 0.501 {
		t.Fatalf("unexpected decoded sample: %v", buffer.Samples)
	}
}

// WAV-03, WAV-05, WAV-09
func TestDecodeWAVMultichannelExtendedFmtAndExtremes(t *testing.T) {
	// WAV-03: 4-channel deterministic arithmetic average.
	quad := wavFile(4, 44100, []int16{
		16384, 16384, 0, 0, // average = 8192 / 32768 = 0.25
		-32768, -32768, 32767, 32767, // average ~= -0.000015
	})
	buf, err := DecodeWAV(bytes.NewReader(quad))
	if err != nil {
		t.Fatalf("DecodeWAV(4ch) error: %v", err)
	}
	if buf.Channels != 1 || len(buf.Samples) != 2 {
		t.Fatalf("4ch downmix shape = (ch=%d, len=%d), want (1, 2)", buf.Channels, len(buf.Samples))
	}
	if buf.Samples[0] < 0.249 || buf.Samples[0] > 0.251 {
		t.Fatalf("4ch frame 0 = %f, want 0.25", buf.Samples[0])
	}

	// WAV-05: Extended 18-byte fmt chunk after metadata chunk.
	extFmt := wavFormatChunk(1, 44100, 1, 16)
	extFmt.size = 18
	extFmt.data = append(extFmt.data, 0, 0)
	extData := rawWAV(
		wavChunk{id: "LIST", size: 4, data: []byte("INFO")},
		extFmt,
		wavChunk{id: "data", size: 6, data: []byte{0x00, 0x80, 0x00, 0x00, 0xff, 0x7f}}, // -32768, 0, 32767
	)
	extBuf, err := DecodeWAV(bytes.NewReader(extData))
	if err != nil {
		t.Fatalf("DecodeWAV(extended fmt) error: %v", err)
	}
	// WAV-09: Normalization extremes.
	if len(extBuf.Samples) != 3 {
		t.Fatalf("len(extBuf.Samples) = %d, want 3", len(extBuf.Samples))
	}
	if extBuf.Samples[0] != -1.0 {
		t.Fatalf("-32768 normalized to %f, want -1.0", extBuf.Samples[0])
	}
	if extBuf.Samples[1] != 0.0 {
		t.Fatalf("0 normalized to %f, want 0.0", extBuf.Samples[1])
	}
	if extBuf.Samples[2] <= 0.9999 || extBuf.Samples[2] > 1.0 {
		t.Fatalf("32767 normalized to %f, want in (0.9999, 1.0]", extBuf.Samples[2])
	}
}

func FuzzDecodeWAV(f *testing.F) {
	f.Add(wavFile(1, 44100, []int16{0, 100, -100}))
	f.Add([]byte("invalid"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = DecodeWAV(bytes.NewReader(data))
	})
}

func wavWithoutDataChunk() []byte {
	var data bytes.Buffer
	data.WriteString("RIFF")
	_ = binary.Write(&data, binary.LittleEndian, uint32(28))
	data.WriteString("WAVEfmt ")
	_ = binary.Write(&data, binary.LittleEndian, uint32(16))
	_ = binary.Write(&data, binary.LittleEndian, uint16(1))
	_ = binary.Write(&data, binary.LittleEndian, uint16(1))
	_ = binary.Write(&data, binary.LittleEndian, uint32(44100))
	_ = binary.Write(&data, binary.LittleEndian, uint32(88200))
	_ = binary.Write(&data, binary.LittleEndian, uint16(2))
	_ = binary.Write(&data, binary.LittleEndian, uint16(16))
	return data.Bytes()
}

type wavChunk struct {
	id   string
	size uint32
	data []byte
}

func wavFormatChunk(encoding uint16, sampleRate uint32, channels, bitsPerSample uint16) wavChunk {
	var data bytes.Buffer
	_ = binary.Write(&data, binary.LittleEndian, encoding)
	_ = binary.Write(&data, binary.LittleEndian, channels)
	_ = binary.Write(&data, binary.LittleEndian, sampleRate)
	_ = binary.Write(&data, binary.LittleEndian, sampleRate*uint32(channels)*uint32(bitsPerSample)/8)
	_ = binary.Write(&data, binary.LittleEndian, channels*bitsPerSample/8)
	_ = binary.Write(&data, binary.LittleEndian, bitsPerSample)
	return wavChunk{id: "fmt ", size: uint32(data.Len()), data: data.Bytes()}
}

func rawWAV(chunks ...wavChunk) []byte {
	var content bytes.Buffer
	content.WriteString("WAVE")
	for _, chunk := range chunks {
		content.WriteString(chunk.id)
		_ = binary.Write(&content, binary.LittleEndian, chunk.size)
		content.Write(chunk.data)
		if chunk.size%2 != 0 && uint32(len(chunk.data)) >= chunk.size {
			content.WriteByte(0)
		}
	}
	return rawWAVWithSize(uint32(content.Len()), chunks...)
}

func rawWAVWithSize(riffSize uint32, chunks ...wavChunk) []byte {
	return rawWAVWithPadding(riffSize, true, chunks...)
}

func rawWAVWithoutPadding(riffSize uint32, chunks ...wavChunk) []byte {
	return rawWAVWithPadding(riffSize, false, chunks...)
}

func rawWAVWithPadding(riffSize uint32, addPadding bool, chunks ...wavChunk) []byte {
	var data bytes.Buffer
	data.WriteString("RIFF")
	_ = binary.Write(&data, binary.LittleEndian, riffSize)
	data.WriteString("WAVE")
	for _, chunk := range chunks {
		data.WriteString(chunk.id)
		_ = binary.Write(&data, binary.LittleEndian, chunk.size)
		data.Write(chunk.data)
		if addPadding && chunk.size%2 != 0 && uint32(len(chunk.data)) >= chunk.size {
			data.WriteByte(0)
		}
	}
	return data.Bytes()
}

func wavFile(channels uint16, sampleRate uint32, samples []int16) []byte {
	return wavFileWithDeclaredSize(channels, sampleRate, samples, uint32(len(samples)*2))
}

func wavFileWithDeclaredSize(channels uint16, sampleRate uint32, samples []int16, declaredDataSize uint32) []byte {
	return wavFileWithEncoding(channels, sampleRate, 1, 16, samples, declaredDataSize)
}

func wavFileWithEncoding(channels uint16, sampleRate uint32, encoding, bitsPerSample uint16, samples []int16, declaredDataSize ...uint32) []byte {
	var data bytes.Buffer
	dataSize := uint32(len(samples) * 2)
	if len(declaredDataSize) > 0 {
		dataSize = declaredDataSize[0]
	}
	data.WriteString("RIFF")
	_ = binary.Write(&data, binary.LittleEndian, uint32(36+dataSize))
	data.WriteString("WAVEfmt ")
	_ = binary.Write(&data, binary.LittleEndian, uint32(16))
	_ = binary.Write(&data, binary.LittleEndian, encoding)
	_ = binary.Write(&data, binary.LittleEndian, channels)
	_ = binary.Write(&data, binary.LittleEndian, sampleRate)
	_ = binary.Write(&data, binary.LittleEndian, sampleRate*uint32(channels)*uint32(bitsPerSample)/8)
	_ = binary.Write(&data, binary.LittleEndian, channels*bitsPerSample/8)
	_ = binary.Write(&data, binary.LittleEndian, bitsPerSample)
	data.WriteString("data")
	_ = binary.Write(&data, binary.LittleEndian, dataSize)
	for _, sample := range samples {
		_ = binary.Write(&data, binary.LittleEndian, sample)
	}
	return data.Bytes()
}
