package dsp

import (
	"errors"
	"math"
	"math/cmplx"
)

type WindowType string

const (
	WindowHann     WindowType = "hann"
	WindowHamming  WindowType = "hamming"
	WindowBlackman WindowType = "blackman"
)

var (
	ErrNonPowerOfTwo = errors.New("FFT length must be a power of two")
	ErrInvalidWindow = errors.New("unsupported window type")
)

func ApplyWindow(samples []float32, window WindowType) ([]complex128, error) {
	n := len(samples)
	if n == 0 {
		return []complex128{}, nil
	}
	if window != WindowHann && window != WindowHamming && window != WindowBlackman {
		return nil, ErrInvalidWindow
	}

	out := make([]complex128, n)
	for i := 0; i < n; i++ {
		coefficient := 1.0
		if n > 1 {
			phase := 2.0 * math.Pi * float64(i) / float64(n-1)
			switch window {
			case WindowHann:
				coefficient = 0.5 * (1.0 - math.Cos(phase))
			case WindowHamming:
				coefficient = 0.54 - 0.46*math.Cos(phase)
			case WindowBlackman:
				coefficient = 0.42 - 0.5*math.Cos(phase) + 0.08*math.Cos(2*phase)
			}
		}
		out[i] = complex(float64(samples[i])*coefficient, 0)
	}
	return out, nil
}

func ApplyHannWindow(samples []float32) []complex128 {
	windowed, _ := ApplyWindow(samples, WindowHann)
	return windowed
}

func FFT(buffer []complex128) error {
	n := len(buffer)
	if n == 0 || n&(n-1) != 0 {
		return ErrNonPowerOfTwo
	}
	if n == 1 {
		return nil
	}

	j := 0
	for i := 0; i < n; i++ {
		if j > i {
			buffer[i], buffer[j] = buffer[j], buffer[i]
		}
		bit := n >> 1
		for bit > 0 && j&bit != 0 {
			j ^= bit
			bit >>= 1
		}
		j |= bit
	}

	for length := 2; length <= n; length <<= 1 {
		half := length >> 1
		angle := -2.0 * math.Pi / float64(length)
		step := cmplx.Rect(1.0, angle)

		for i := 0; i < n; i += length {
			w := complex(1.0, 0.0)
			for k := 0; k < half; k++ {
				u := buffer[i+k]
				v := buffer[i+k+half] * w
				buffer[i+k] = u + v
				buffer[i+k+half] = u - v
				w *= step
			}
		}
	}
	return nil
}
