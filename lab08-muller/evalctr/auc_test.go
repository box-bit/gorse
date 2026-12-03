package main

import (
	"math"
	"math/rand"
	"testing"

	"github.com/gorse-io/gorse/model/ctr"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Hand-computed cases.
func TestComputeAUC_HandComputed(t *testing.T) {
	cases := []struct {
		name        string
		pos, neg    []float32
		auc, strict float64
		tiePairs    float64
	}{
		// every positive above every negative
		{"perfect", []float32{3, 4}, []float32{1, 2}, 1, 1, 0},
		// every negative above every positive
		{"inverted", []float32{1, 2}, []float32{3, 4}, 0, 0, 0},
		// pairs: (2>1 win) (2<3 loss) (4>1 win) (4>3 win) => 3/4
		{"mixed", []float32{2, 4}, []float32{1, 3}, 0.75, 0.75, 0},
		// all scores equal: 4 tie pairs => standard 0.5, Gorse convention 0
		{"all ties", []float32{1, 1}, []float32{1, 1}, 0.5, 0, 4},
		// pos {1,2}, neg {1}: (1=1 tie) (2>1 win) => (1+0.5)/2 = 0.75, strict 1/2
		{"one tie", []float32{1, 2}, []float32{1}, 0.75, 0.5, 1},
	}
	for _, c := range cases {
		r := computeAUC(c.pos, c.neg)
		if !near(r.AUC, c.auc) || !near(r.AUCStrict, c.strict) || !near(r.TiePairs, c.tiePairs) {
			t.Errorf("%s: got auc=%v strict=%v ties=%v, want %v %v %v", c.name, r.AUC, r.AUCStrict, r.TiePairs, c.auc, c.strict, c.tiePairs)
		}
	}
}

// The strict variant must equal Gorse's own ctr.AUC on random data, with and
// without ties, so the independent recomputation really checks Gorse's number.
func TestComputeAUC_MatchesGorse(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 50; trial++ {
		pos := make([]float32, 1+rng.Intn(300))
		neg := make([]float32, 1+rng.Intn(300))
		for i := range pos {
			pos[i] = float32(rng.Intn(20)) // coarse values => many ties
			if trial%2 == 0 {
				pos[i] = rng.Float32() + 0.2
			}
		}
		for i := range neg {
			neg[i] = float32(rng.Intn(20))
			if trial%2 == 0 {
				neg[i] = rng.Float32()
			}
		}
		ours := computeAUC(append([]float32(nil), pos...), append([]float32(nil), neg...))
		gorse := ctr.AUC(append([]float32(nil), pos...), append([]float32(nil), neg...))
		if math.Abs(ours.AUCStrict-float64(gorse)) > 1e-5 {
			t.Fatalf("trial %d: ours %v, gorse %v", trial, ours.AUCStrict, gorse)
		}
	}
}

func TestComputeThreshold_MatchesGorse(t *testing.T) {
	pos := []float32{2, -1, 0.5, 0}
	neg := []float32{-3, 1, 0, -0.1}
	m := computeThreshold(pos, neg)
	// pos: 2 and 0.5 are > 0 => TP=2, FN=2 ; neg: 1 > 0 => FP=1, TN=2, one zero
	if m.TP != 2 || m.FN != 2 || m.FP != 1 || m.TN != 2 || m.ZeroNeg != 1 {
		t.Fatalf("unexpected counts %+v", m)
	}
	if math.Abs(m.Precision-float64(ctr.Precision(pos, neg))) > 1e-6 ||
		math.Abs(m.Recall-float64(ctr.Recall(pos, neg))) > 1e-6 ||
		math.Abs(m.Accuracy-float64(ctr.Accuracy(pos, neg))) > 1e-6 {
		t.Fatalf("mismatch with Gorse: ours %+v, gorse p=%v r=%v a=%v", m, ctr.Precision(pos, neg), ctr.Recall(pos, neg), ctr.Accuracy(pos, neg))
	}
}

func TestMeanStd(t *testing.T) {
	m, s := meanStd([]float64{1, 2, 3, 4})
	if !near(m, 2.5) || !near(s, math.Sqrt(5.0/3.0)) {
		t.Fatalf("got %v %v", m, s)
	}
}
