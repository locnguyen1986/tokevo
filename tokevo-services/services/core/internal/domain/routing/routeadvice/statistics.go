package routeadvice

import "math"

const (
	significant = 0.01
	z95         = 1.96
)

func signTest(wins, losses int) float64 {
	n := wins + losses
	if n == 0 {
		return 1
	}
	p := 0.0
	for k := wins; k <= n; k++ {
		p += math.Exp(logChoose(n, k) - float64(n)*math.Ln2)
	}
	return math.Min(p, 1)
}

func logChoose(n, k int) float64 {
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}

func interval(hits, n int64) (low, high float64) {
	if n <= 0 {
		return 0, 1
	}
	size, share := float64(n), float64(hits)/float64(n)
	middle := share + z95*z95/(2*size)
	spread := z95 * math.Sqrt(share*(1-share)/size+z95*z95/(4*size*size))
	scale := 1 + z95*z95/size
	return (middle - spread) / scale, (middle + spread) / scale
}

func clearlyHigher(hitsA, nA, hitsB, nB int64) bool {
	low, _ := interval(hitsA, nA)
	_, high := interval(hitsB, nB)
	return low > high
}
