package domain

// AudioBuffer contains normalized PCM samples. Samples use float32 storage;
// DSP calculations convert them to float64 complex values before the FFT.
type AudioBuffer struct {
	SampleRate int
	Channels   int
	Samples    []float32
}

// Duration returns the buffer duration in seconds.
func (b *AudioBuffer) Duration() float64 {
	if b == nil || b.SampleRate <= 0 || b.Channels <= 0 {
		return 0
	}
	return float64(len(b.Samples)) / float64(b.SampleRate) / float64(b.Channels)
}
