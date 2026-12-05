// Package dsp implements zero-dependency digital signal processing primitives
// for windowing, Cooley-Tukey Radix-2 FFT, and fundamental frequency estimation.
package dsp

import (
	"errors"
	"math"
	"math/cmplx"
	"sync"
)

// WindowType identifies a symmetric time-domain tapering window applied prior
// to the FFT to reduce spectral leakage (RF-04).
type WindowType string

const (
	// WindowHann applies w[n] = 0.5 * (1 - cos(2*pi*n/(N-1))).
	WindowHann WindowType = "hann"
	// WindowHamming applies w[n] = 0.54 - 0.46 * cos(2*pi*n/(N-1)).
	WindowHamming WindowType = "hamming"
	// WindowBlackman applies w[n] = 0.42 - 0.5*cos(2*pi*n/(N-1)) + 0.08*cos(4*pi*n/(N-1)).
	WindowBlackman WindowType = "blackman"
)

var (
	// ErrNonPowerOfTwo indicates an FFT input whose length is zero or not a power of two.
	ErrNonPowerOfTwo = errors.New("FFT length must be a power of two")
	// ErrInvalidWindow indicates an unsupported WindowType.
	ErrInvalidWindow = errors.New("unsupported window type")
	// ErrBufferLengthMismatch indicates mismatched input and destination buffer lengths.
	ErrBufferLengthMismatch = errors.New("destination buffer length must match sample length")
)

const maxCachedWindowSize = 65536

type windowCacheKey struct {
	size   int
	window WindowType
}

var windowTableCache sync.Map

// ApplyWindow allocates a complex128 slice of length len(samples) and populates
// it with the float64-promoted, windowed time-domain samples (RF-04).
//
// Complexity: O(N) time and O(N) space where N = len(samples).
func ApplyWindow(samples []float32, window WindowType) ([]complex128, error) {
	if !isValidWindow(window) {
		return nil, ErrInvalidWindow
	}
	n := len(samples)
	if n == 0 {
		return []complex128{}, nil
	}
	out := make([]complex128, n)
	if err := ApplyWindowInto(out, samples, window); err != nil {
		return nil, err
	}
	return out, nil
}

// ApplyWindowInto applies window to samples and writes the float64-promoted
// complex values directly into dst without allocating per frame (RNF-02).
// For power-of-two lengths up to 65536, window coefficients are cached once
// and reused across frames.
//
// Complexity: O(N) time and O(1) steady-state auxiliary space where N = len(samples).
func ApplyWindowInto(dst []complex128, samples []float32, window WindowType) error {
	if !isValidWindow(window) {
		return ErrInvalidWindow
	}
	n := len(samples)
	if len(dst) != n {
		return ErrBufferLengthMismatch
	}
	if n == 0 {
		return nil
	}
	if n == 1 {
		dst[0] = complex(float64(samples[0]), 0)
		return nil
	}

	if coeffs := cachedWindowCoefficients(n, window); coeffs != nil {
		for i, s := range samples {
			dst[i] = complex(float64(s)*coeffs[i], 0)
		}
		return nil
	}

	denom := float64(n - 1)
	for i, s := range samples {
		phase := 2.0 * math.Pi * float64(i) / denom
		dst[i] = complex(float64(s)*windowCoeff(window, phase), 0)
	}
	return nil
}

// ApplyHannWindow applies a Hann window to samples and returns the newly
// allocated complex128 buffer.
//
// Complexity: O(N) time and O(N) space where N = len(samples).
func ApplyHannWindow(samples []float32) []complex128 {
	windowed, _ := ApplyWindow(samples, WindowHann)
	return windowed
}

// FFT computes the in-place forward Discrete Fourier Transform of buffer using
// the iterative Cooley-Tukey Radix-2 decimation-in-time algorithm (RF-05):
//
//	X[k] = sum_{n=0}^{N-1} x[n] * exp(-j * 2 * pi * k * n / N)
//
// Returns ErrNonPowerOfTwo without mutating buffer if len(buffer) is zero or
// not an exact power of two.
//
// Complexity: O(N log N) time and O(1) auxiliary space where N = len(buffer).
func FFT(buffer []complex128) error {
	n := len(buffer)
	if n == 0 || n&(n-1) != 0 {
		return ErrNonPowerOfTwo
	}
	if n == 1 {
		return nil
	}

	// Bit-reversal permutation in O(N).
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

	// Butterfly stages in O(N log N).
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

func isValidWindow(window WindowType) bool {
	return window == WindowHann || window == WindowHamming || window == WindowBlackman
}

func windowCoeff(window WindowType, phase float64) float64 {
	switch window {
	case WindowHann:
		return 0.5 * (1.0 - math.Cos(phase))
	case WindowHamming:
		return 0.54 - 0.46*math.Cos(phase)
	case WindowBlackman:
		return 0.42 - 0.5*math.Cos(phase) + 0.08*math.Cos(2.0*phase)
	default:
		return 1.0
	}
}

func cachedWindowCoefficients(n int, window WindowType) []float64 {
	if n < 2 || n > maxCachedWindowSize || n&(n-1) != 0 {
		return nil
	}
	key := windowCacheKey{size: n, window: window}
	if cached, ok := windowTableCache.Load(key); ok {
		return cached.([]float64)
	}
	coeffs := make([]float64, n)
	denom := float64(n - 1)
	for i := range coeffs {
		phase := 2.0 * math.Pi * float64(i) / denom
		coeffs[i] = windowCoeff(window, phase)
	}
	actual, _ := windowTableCache.LoadOrStore(key, coeffs)
	return actual.([]float64)
}
