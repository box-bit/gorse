package main

import (
	"math"
	"slices"
	"strings"
	"testing"

	mapset "github.com/deckarep/golang-set/v2"
	"github.com/gorse-io/gorse/model/cf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tiny MovieLens-like file. User 1 liked 10 (t=100) and 20 (t=300); they rated
// 30 with 2 stars (t=200) and 40 with 3 stars at the latest time (t=400).
// User 2 liked 20 (t=50), 30 (t=60) and 40 (t=70). User 3 never liked anything.
const tiny = "1\t10\t5\t100\n" +
	"1\t30\t2\t200\n" +
	"1\t20\t4\t300\n" +
	"1\t40\t3\t400\n" +
	"2\t40\t5\t70\n" +
	"2\t20\t4\t50\n" +
	"2\t30\t4\t60\n" +
	"3\t10\t1\t10\n" +
	"3\t50\t3\t20\n"

var tinyOpt = options{topK: 2, candidates: 2, threshold: 4}

func tinySet(t *testing.T) (*evalSet, []rating) {
	ratings, err := readRatings(strings.NewReader(tiny))
	require.NoError(t, err)
	return newEvalSet(buildDataset(ratings, tinyOpt.threshold), tinyOpt.candidates), ratings
}

func ids(t *testing.T, s *evalSet, items []int32) []string {
	out := make([]string, len(items))
	for i, it := range items {
		v, ok := s.train.GetItemDict().String(it)
		require.True(t, ok)
		out[i] = v
	}
	return out
}

func TestReadRatingsRejectsMalformedLine(t *testing.T) {
	_, err := readRatings(strings.NewReader("1\t2\t3\n"))
	assert.ErrorContains(t, err, "line 1")
}

func TestSplitHoldsOutLatestLikedMovie(t *testing.T) {
	s, ratings := tinySet(t)
	// every user and movie is registered, also those without a like (user 3, movie 50)
	assert.Equal(t, 3, s.train.CountUsers())
	assert.Equal(t, 5, s.train.CountItems())
	// user 3 has no like, so is not evaluated
	assert.Len(t, s.users, 2)

	u1 := s.train.GetUserDict().Id("1")
	u2 := s.train.GetUserDict().Id("2")
	// user 1: 40 is later but only 3 stars, so the latest LIKED movie (20) is held out
	assert.Equal(t, []string{"20"}, ids(t, s, s.test.GetUserFeedback()[u1]))
	assert.Equal(t, []string{"10"}, ids(t, s, s.train.GetUserFeedback()[u1]))
	// user 2: line order differs from time order; 40 (t=70) is held out
	assert.Equal(t, []string{"40"}, ids(t, s, s.test.GetUserFeedback()[u2]))
	assert.ElementsMatch(t, []string{"20", "30"}, ids(t, s, s.train.GetUserFeedback()[u2]))

	stats, err := validate(s, ratings, tinyOpt)
	require.NoError(t, err)
	assert.Equal(t, 5, stats.PositiveRatings)
	assert.Equal(t, 3, stats.TrainFeedback)
	assert.Equal(t, 1, stats.UsersWithoutPositive)
}

func TestNegativesNeverContainALikedMovie(t *testing.T) {
	s, _ := tinySet(t)
	for i, u := range s.users {
		liked := mapset.NewSet(s.train.GetUserFeedback()[u]...)
		liked.Add(s.heldOut[i])
		negs := s.negatives[u]
		assert.Len(t, negs, tinyOpt.candidates)
		for _, n := range negs {
			assert.False(t, liked.Contains(n), "negative %d of user %d is a liked movie", n, u)
		}
	}
	// user 1 has only 3 non-liked movies (30, 40, 50): 30 and 40 were rated
	// but not liked, so they are valid wrong answers
	u1 := s.train.GetUserDict().Id("1")
	assert.Subset(t, []string{"30", "40", "50"}, ids(t, s, s.negatives[u1]))
}

func TestValidateDetectsLeakage(t *testing.T) {
	s, ratings := tinySet(t)
	// pretend the split held out user 2's EARLIER like (20, t=50) instead of the latest one
	i := slices.Index(s.users, s.train.GetUserDict().Id("2"))
	s.heldOut[i] = s.train.GetItemDict().Id("20")
	_, err := validate(s, ratings, tinyOpt)
	assert.Error(t, err)
}

func TestMetricsFromRankMatchGorseMetricFunctions(t *testing.T) {
	const k = 10
	target := mapset.NewSet[int32](999)
	for rank := 1; rank <= 15; rank++ {
		ranking := make([]int32, 0, 20)
		for i := int32(0); len(ranking) < 20; i++ {
			if len(ranking) == rank-1 {
				ranking = append(ranking, 999)
			}
			ranking = append(ranking, i)
		}
		ndcg, recall := metricsFromRank(rank, k)
		assert.InDelta(t, float64(cf.NDCG(target, ranking[:k])), ndcg, 1e-6, "rank %d", rank)
		assert.InDelta(t, float64(cf.Recall(target, ranking[:k])), recall, 1e-6, "rank %d", rank)
	}
	ndcg, _ := metricsFromRank(1, k)
	assert.Equal(t, 1.0, ndcg)
	ndcg, _ = metricsFromRank(3, k)
	assert.InDelta(t, 0.5, ndcg, 1e-9)
}

func TestPopularityTieDoesNotFavourHeldOutMovie(t *testing.T) {
	s := &evalSet{
		users:      []int32{0},
		heldOut:    []int32{7},
		negatives:  [][]int32{{3, 9}},
		popularity: make([]int, 10),
	}
	// all three candidates are equally popular: order by item index, so the
	// held-out movie (7) is second, not first
	r := rankByPopularity(s, 1)
	assert.Equal(t, 2, r[0].rank)
	assert.Equal(t, 0.0, r[0].rec)
}

func TestMcNemarExact(t *testing.T) {
	assert.Equal(t, 1.0, mcnemarExact(0, 0))
	assert.Equal(t, 1.0, mcnemarExact(5, 5))
	assert.InDelta(t, 2*math.Pow(0.5, 10), mcnemarExact(10, 0), 1e-12)
	// b=1, c=9: 2 * (C(10,0)+C(10,1)) / 2^10
	assert.InDelta(t, 2*11/1024.0, mcnemarExact(1, 9), 1e-12)
}
