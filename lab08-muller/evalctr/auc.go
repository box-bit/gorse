package main

import "sort"

// aucResult is an independent recomputation of the ROC AUC from raw scores.
//
// For every (positive, negative) pair of test rows:
//   - "win"  = the positive row has the strictly higher score,
//   - "tie"  = both rows have exactly the same score,
//   - "loss" = the negative row has the higher score.
//
// AUC (standard, Mann-Whitney)  = (wins + 0.5 * ties) / (nPos * nNeg)
// AUC (Gorse convention)        =  wins               / (nPos * nNeg)
//
// Gorse's ctr.AUC counts a tie as a loss, so the two values differ only when
// ties exist. Computing both lets us check that our scores agree with Gorse's
// own evaluator and that ties do not distort the result.
type aucResult struct {
	NPos      int     `json:"n_pos"`
	NNeg      int     `json:"n_neg"`
	TiePairs  float64 `json:"tie_pairs"`
	AUC       float64 `json:"auc"`        // ties count 0.5
	AUCStrict float64 `json:"auc_strict"` // ties count 0 (Gorse convention)
}

// computeAUC computes the AUC with mid-ranks (handles ties) in O(n log n).
func computeAUC(pos, neg []float32) aucResult {
	type row struct {
		score float32
		pos   bool
	}
	rows := make([]row, 0, len(pos)+len(neg))
	for _, s := range pos {
		rows = append(rows, row{s, true})
	}
	for _, s := range neg {
		rows = append(rows, row{s, false})
	}
	res := aucResult{NPos: len(pos), NNeg: len(neg)}
	if len(pos) == 0 || len(neg) == 0 {
		return res
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].score < rows[j].score })

	// rankSumPos = sum of the (1-based, mid-ranked) ranks of the positive rows
	var rankSumPos, tiePairs float64
	for i := 0; i < len(rows); {
		j := i
		var p, n float64
		for j < len(rows) && rows[j].score == rows[i].score {
			if rows[j].pos {
				p++
			} else {
				n++
			}
			j++
		}
		midRank := float64(i+1+j) / 2 // average of ranks i+1 .. j
		rankSumPos += p * midRank
		tiePairs += p * n
		i = j
	}
	nPos, nNeg := float64(len(pos)), float64(len(neg))
	u := rankSumPos - nPos*(nPos+1)/2 // = wins + 0.5 * ties
	res.TiePairs = tiePairs
	res.AUC = u / (nPos * nNeg)
	res.AUCStrict = (u - 0.5*tiePairs) / (nPos * nNeg)
	return res
}

// thresholdMetrics computes precision, recall and accuracy at Gorse's fixed
// decision threshold: a row is predicted positive when its logit is > 0
// (probability > 0.5), exactly as ctr.Precision / ctr.Recall / ctr.Accuracy.
type thresholdMetrics struct {
	TP        int     `json:"tp"`
	FP        int     `json:"fp"`
	TN        int     `json:"tn"`
	FN        int     `json:"fn"`
	ZeroNeg   int     `json:"zero_neg"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	Accuracy  float64 `json:"accuracy"`
}

func computeThreshold(pos, neg []float32) thresholdMetrics {
	var m thresholdMetrics
	for _, s := range pos {
		if s > 0 {
			m.TP++
		} else {
			m.FN++
		}
	}
	for _, s := range neg {
		if s > 0 {
			m.FP++
		} else if s < 0 {
			m.TN++
		} else {
			// Same as Gorse: a negative row with a logit of exactly 0 is not a
			// false positive (precision) but is not counted correct (accuracy).
			m.ZeroNeg++
		}
	}
	if m.TP+m.FP > 0 {
		m.Precision = float64(m.TP) / float64(m.TP+m.FP)
	}
	if m.TP+m.FN > 0 {
		m.Recall = float64(m.TP) / float64(m.TP+m.FN)
	}
	if n := len(pos) + len(neg); n > 0 {
		m.Accuracy = float64(m.TP+m.TN) / float64(n)
	}
	return m
}
