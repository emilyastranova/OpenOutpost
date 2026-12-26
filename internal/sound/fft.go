package sound

import (
	"errors"
	"math"
)

// FFT works in place, on slices whose length is a power of two.
func FFT(re, im []float64) error {
	n := len(re)
	if n == 0 || n&(n-1) != 0 || len(im) != n {
		return errors.New("the length has to be a power of two")
	}
	for i, j := 1, 0; i < n; i++ {
		k := n >> 1
		for ; j&k != 0; k >>= 1 {
			j ^= k
		}
		if j ^= k; i < j {
			re[i], re[j], im[i], im[j] = re[j], re[i], im[j], im[i]
		}
	}
	for m := 1; m < n; m *= 2 {
		sin, cos := math.Sincos(-math.Pi / float64(m))
		c, s := 1.0, 0.0
		for k := range m {
			if k%64 == 0 { // the steps in between are close enough
				s, c = math.Sincos(-math.Pi * float64(k) / float64(m))
			}
			for i := k; i < n; i += 2 * m {
				x, y := re[i+m]*c-im[i+m]*s, re[i+m]*s+im[i+m]*c
				re[i+m], im[i+m] = re[i]-x, im[i]-y
				re[i], im[i] = re[i]+x, im[i]+y
			}
			c, s = c*cos-s*sin, c*sin+s*cos
		}
	}
	return nil
}

// Find looks for a pattern in sound. It returns where the match is best, and
// how good it is from 0 to 1.
func Find(x, pattern []float64) (at int, score float64) {
	m, last := len(pattern), len(x)-len(pattern)
	if last < 0 || m == 0 {
		return 0, 0
	}
	size := 1
	for size < len(x)+1 {
		size *= 2
	}
	re, im, pr, pi := make([]float64, size), make([]float64, size), make([]float64, size), make([]float64, size)
	copy(re, x)
	copy(pr, pattern)
	FFT(re, im)
	FFT(pr, pi)
	for i := range re { // the inverse transform, by swapping the parts
		re[i], im[i] = im[i]*pr[i]-re[i]*pi[i], re[i]*pr[i]+im[i]*pi[i]
	}
	FFT(re, im)
	energy, own, best := 0.0, 0.0, 0.0
	for i, p := range pattern {
		own += p * p
		energy += x[i] * x[i]
	}
	for i := 0; i <= last; i++ {
		c := im[i] / float64(size)
		if q := c * c / ((energy + 1e-9*float64(m)) * own); q > best {
			best, at = q, i
		}
		if i < last {
			energy = max(0, energy+x[i+m]*x[i+m]-x[i]*x[i])
		}
	}
	return at, math.Sqrt(best)
}
