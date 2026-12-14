package spectrum

import (
	"math"
	"math/bits"
)

const (
	Bands      = 20
	LowHz      = 60
	HighHz     = 16000
	FloorDB    = -96
	sampleRate = 48000
	size       = 4096 // 85 ms rolling window, 11.72 Hz per FFT bin
)

// Tables depend only on the analysis format. Audio Queue converts the default
// device's format to 48 kHz mono Float32 before delivering a buffer.
var (
	window      [size]float64
	roots       [size / 2]complex128
	band        [size / 2]int
	windowPower float64
)

func init() {
	for i := range window {
		window[i] = .5 - .5*math.Cos(2*math.Pi*float64(i)/size)
		windowPower += window[i] * window[i]
	}
	for i := range roots {
		s, c := math.Sincos(-2 * math.Pi * float64(i) / size)
		roots[i] = complex(c, s)
		hz := float64(i) * sampleRate / size
		band[i] = -1
		if hz >= LowHz && hz < HighHz {
			band[i] = int(Bands * math.Log(hz/LowHz) / math.Log(float64(HighHz)/LowHz))
		}
	}
}

func powerDB(power float64) float64 {
	return max(float64(FloorDB), 10*math.Log10(power))
}

// analyze computes unwindowed RMS and sample peak, then a Hann-windowed radix-2
// FFT. Integrate single-sided power per band and compensate for the window.
func analyze(samples *[size]float32) ([]float64, float64, float64) {
	var data [size]complex128
	var sum, peak float64
	for i, sample := range samples {
		x := float64(sample)
		if math.IsNaN(x) || math.IsInf(x, 0) {
			x = 0
		}
		sum += x * x
		peak = max(peak, math.Abs(x))
		j := bits.Reverse32(uint32(i)) >> (32 - bits.Len32(size-1))
		data[j] = complex(x*window[i], 0)
	}
	for width := 2; width <= size; width *= 2 {
		half := width / 2
		for start := 0; start < size; start += width {
			for j := 0; j < half; j++ {
				k := start + j
				a, b := data[k], data[k+half]*roots[j*(size/width)]
				data[k], data[k+half] = a+b, a-b
			}
		}
	}
	levels := make([]float64, Bands)
	for i, b := range band {
		if b >= 0 {
			x := data[i]
			levels[b] += real(x)*real(x) + imag(x)*imag(x)
		}
	}
	for i, power := range levels {
		db := powerDB(2 * power / (size * windowPower))
		levels[i] = min(1, max(0, (db+72)/72))
	}
	return levels, powerDB(sum / size), powerDB(peak * peak)
}
