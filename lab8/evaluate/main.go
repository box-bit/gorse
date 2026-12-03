// Lab #8 - offline evaluation of the quality of Gorse's collaborative-filtering
// recommenders (BPR and ALS from model/cf) on MovieLens 100K.
//
// Protocol (see LAB8_ANALYSIS.md):
//   - relevant = a rating of at least -threshold stars (default 4); only those
//     ratings become positive feedback, as in a Gorse deployment where only
//     positive feedback types train the model;
//   - every user and item of u.data is registered, so the catalogue is complete;
//   - split with Gorse's own dataset.SplitLatest: the latest liked movie of each
//     user is held out, all earlier liked movies are training data;
//   - candidates = the held-out movie + -candidates movies sampled by Gorse's own
//     SampleUserNegatives (fixed seed 0, excludes the user's liked movies);
//   - scoring = Gorse's cf.Evaluate (NDCG, Recall, Precision at -k), plus an
//     independent recomputation from the rank of the held-out movie;
//   - BPR and ALS use Gorse's default hyperparameters, one training thread
//     (reproducible) and no early stopping, for seeds 0 .. -seeds-1; an item
//     popularity ranking is reported as a non-personalized reference.
package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	mapset "github.com/deckarep/golang-set/v2"
	"github.com/gorse-io/gorse/dataset"
	"github.com/gorse-io/gorse/model"
	"github.com/gorse-io/gorse/model/cf"
	"github.com/gorse-io/gorse/storage/data"
)

type options struct {
	dataPath   string
	outDir     string
	seeds      int
	topK       int
	candidates int
	threshold  int
}

// rating is one line of MovieLens u.data: user id, item id, rating, unix timestamp.
type rating struct {
	user, item string
	value      int
	timestamp  int64
}

func readRatings(r io.Reader) ([]rating, error) {
	var ratings []rating
	scanner := bufio.NewScanner(r)
	for line := 1; scanner.Scan(); line++ {
		fields := strings.Split(strings.TrimSpace(scanner.Text()), "\t")
		if len(fields) != 4 {
			return nil, fmt.Errorf("line %d: expected 4 tab-separated fields, got %d", line, len(fields))
		}
		value, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("line %d: rating: %w", line, err)
		}
		ts, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: timestamp: %w", line, err)
		}
		ratings = append(ratings, rating{user: fields[0], item: fields[1], value: value, timestamp: ts})
	}
	return ratings, scanner.Err()
}

// sortedIDs returns the distinct ids, ordered numerically when possible, so that
// the internal Gorse indices do not depend on the line order of the file.
func sortedIDs(ratings []rating, id func(rating) string) []string {
	set := map[string]struct{}{}
	for _, r := range ratings {
		set[id(r)] = struct{}{}
	}
	ids := make([]string, 0, len(set))
	for s := range set {
		ids = append(ids, s)
	}
	slices.SortFunc(ids, func(a, b string) int {
		x, errA := strconv.Atoi(a)
		y, errB := strconv.Atoi(b)
		if errA == nil && errB == nil {
			return cmp.Compare(x, y)
		}
		return strings.Compare(a, b)
	})
	return ids
}

// buildDataset registers every user and item and adds the ratings >= threshold
// as positive feedback with their real timestamps.
func buildDataset(ratings []rating, threshold int) *dataset.Dataset {
	users := sortedIDs(ratings, func(r rating) string { return r.user })
	items := sortedIDs(ratings, func(r rating) string { return r.item })
	ds := dataset.NewDataset(time.Unix(0, 0).UTC(), len(users), len(items))
	for _, u := range users {
		ds.AddUser(data.User{UserId: u})
	}
	for _, i := range items {
		ds.AddItem(data.Item{ItemId: i})
	}
	for _, r := range ratings {
		if r.value >= threshold {
			ds.AddFeedback(r.user, r.item, time.Unix(r.timestamp, 0).UTC())
		}
	}
	return ds
}

// evalSet holds everything that must be identical for every evaluated model.
type evalSet struct {
	train, test dataset.CFSplit
	negatives   [][]int32 // indexed by user index
	users       []int32   // users with a held-out movie
	heldOut     []int32   // held-out movie of users[i]
	popularity  []int     // liked count of each item in the training split
}

func newEvalSet(ds *dataset.Dataset, numCandidates int) *evalSet {
	train, test := ds.SplitLatest(math.MaxInt)
	s := &evalSet{train: train, test: test}
	// Sampled once (Gorse caches them in the test split): cf.Evaluate and our
	// own ranking below therefore use exactly the same candidates.
	s.negatives = test.SampleUserNegatives(train, numCandidates)
	for u, items := range test.GetUserFeedback() {
		if len(items) > 0 {
			s.users = append(s.users, int32(u))
			s.heldOut = append(s.heldOut, items[0])
		}
	}
	s.popularity = make([]int, train.CountItems())
	for i, users := range train.GetItemFeedback() {
		s.popularity[i] = len(users)
	}
	return s
}

// candidates returns the held-out movie followed by the sampled negatives, the
// same order cf.Evaluate uses.
func (s *evalSet) candidates(i int) []int32 {
	return append([]int32{s.heldOut[i]}, s.negatives[s.users[i]]...)
}

// userResult is the outcome for one user: the rank of the held-out movie among
// all candidates (1 = first) and the Gorse metric functions on the top-k list.
type userResult struct {
	rank      int
	ndcg, rec float64
}

// metricsFromRank recomputes NDCG@k and Recall@k from the rank alone. With one
// relevant item, IDCG = 1, so NDCG = 1/log2(rank+1) if rank <= k, else 0.
func metricsFromRank(rank, k int) (ndcg, recall float64) {
	if rank <= k {
		return 1 / math.Log2(float64(rank)+1), 1
	}
	return 0, 0
}

func positionOf(list []int32, item int32) int {
	if i := slices.Index(list, item); i >= 0 {
		return i + 1
	}
	return len(list) + 1
}

func scoreRanking(s *evalSet, i int, ranking []int32, k int) userResult {
	target := mapset.NewSet(s.heldOut[i])
	top := ranking[:min(k, len(ranking))]
	return userResult{
		rank: positionOf(ranking, s.heldOut[i]),
		ndcg: float64(cf.NDCG(target, top)),
		rec:  float64(cf.Recall(target, top)),
	}
}

func rankWithModel(m cf.MatrixFactorization, s *evalSet, k int) []userResult {
	results := make([]userResult, len(s.users))
	for i, u := range s.users {
		cands := s.candidates(i)
		results[i] = scoreRanking(s, i, cf.Rank(m, u, cands, len(cands)), k)
	}
	return results
}

// rankByPopularity orders candidates by training popularity; ties are broken by
// item index, which is independent of whether the item is the held-out one.
func rankByPopularity(s *evalSet, k int) []userResult {
	results := make([]userResult, len(s.users))
	for i := range s.users {
		ranking := slices.Clone(s.candidates(i))
		slices.SortFunc(ranking, func(a, b int32) int {
			if c := cmp.Compare(s.popularity[b], s.popularity[a]); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
		results[i] = scoreRanking(s, i, ranking, k)
	}
	return results
}

type metricSet struct {
	NDCG      float64 `json:"ndcg"`
	Recall    float64 `json:"recall"`
	Precision float64 `json:"precision,omitempty"`
}

type groupResult struct {
	Group  string  `json:"group"`
	Users  int     `json:"users"`
	NDCG   float64 `json:"ndcg"`
	Recall float64 `json:"recall"`
}

type runResult struct {
	Model       string         `json:"model"`
	Seed        int            `json:"seed"`
	Params      map[string]any `json:"params"`
	FitSeconds  float64        `json:"fit_seconds"`
	Users       int            `json:"users_evaluated"`
	Hits        int            `json:"hits_at_k"`
	FitScore    *metricSet     `json:"gorse_fit_score,omitempty"`
	Evaluate    *metricSet     `json:"gorse_cf_evaluate,omitempty"`
	PerUserMean metricSet      `json:"gorse_metric_functions_per_user_mean"`
	FromRank    metricSet      `json:"recomputed_from_rank"`
	MedianRank  float64        `json:"median_rank_of_held_out"`
	ByPopular   []groupResult  `json:"by_held_out_popularity_tercile"`
	perUser     []userResult
}

// terciles assigns every evaluated user to a third by the training popularity
// of the held-out movie; ties stay in the same group.
func terciles(s *evalSet) (group []int, labels []string) {
	pops := make([]int, len(s.users))
	for i := range s.users {
		pops[i] = s.popularity[s.heldOut[i]]
	}
	sorted := slices.Sorted(slices.Values(pops))
	q1, q2 := sorted[len(sorted)/3], sorted[2*len(sorted)/3]
	group = make([]int, len(pops))
	for i, p := range pops {
		switch {
		case p <= q1:
			group[i] = 0
		case p <= q2:
			group[i] = 1
		default:
			group[i] = 2
		}
	}
	labels = []string{
		fmt.Sprintf("least popular third (held-out movie liked by 0-%d training users)", q1),
		fmt.Sprintf("middle third (%d-%d)", q1+1, q2),
		fmt.Sprintf("most popular third (%d-%d)", q2+1, sorted[len(sorted)-1]),
	}
	return group, labels
}

func summarize(r *runResult, s *evalSet, k int, group []int, labels []string) {
	r.Users = len(r.perUser)
	ranks := make([]float64, len(r.perUser))
	sums := make([]groupResult, len(labels))
	for g := range sums {
		sums[g].Group = labels[g]
	}
	for i, u := range r.perUser {
		n, rec := metricsFromRank(u.rank, k)
		r.FromRank.NDCG += n
		r.FromRank.Recall += rec
		r.PerUserMean.NDCG += u.ndcg
		r.PerUserMean.Recall += u.rec
		if u.rank <= k {
			r.Hits++
		}
		ranks[i] = float64(u.rank)
		sums[group[i]].Users++
		sums[group[i]].NDCG += n
		sums[group[i]].Recall += rec
	}
	n := float64(r.Users)
	r.FromRank.NDCG /= n
	r.FromRank.Recall /= n
	r.PerUserMean.NDCG /= n
	r.PerUserMean.Recall /= n
	for g := range sums {
		sums[g].NDCG /= float64(sums[g].Users)
		sums[g].Recall /= float64(sums[g].Users)
	}
	r.ByPopular = sums
	slices.Sort(ranks)
	r.MedianRank = ranks[len(ranks)/2]
	if len(ranks)%2 == 0 {
		r.MedianRank = (ranks[len(ranks)/2-1] + ranks[len(ranks)/2]) / 2
	}
}

func newModel(name string, seed int) cf.MatrixFactorization {
	// Only the seed is set: every other hyperparameter is Gorse's default, as
	// for a fresh deployment (master.newCollaborativeFilteringModel with no params).
	params := model.Params{model.RandomState: int64(seed)}
	if name == "ALS" {
		return cf.NewALS(params)
	}
	return cf.NewBPR(params)
}

func runModel(name string, seed int, s *evalSet, opt options) runResult {
	m := newModel(name, seed)
	// Jobs=1: Gorse's multi-threaded SGD is not reproducible run to run.
	// Patience=0 (default): the test split is never used to stop training.
	// Verbose=MaxInt32: no intermediate evaluations, only the final one.
	cfg := cf.NewFitConfig().SetJobs(1).SetVerbose(math.MaxInt32)
	cfg.TopK, cfg.Candidates = opt.topK, opt.candidates
	start := time.Now()
	fit := m.Fit(context.Background(), s.train, s.test, cfg)
	fitSeconds := time.Since(start).Seconds()
	eval := cf.Evaluate(m, s.test, s.train, opt.topK, opt.candidates, 1, cf.NDCG, cf.Recall, cf.Precision)
	return runResult{
		Model:      name,
		Seed:       seed,
		Params:     paramsJSON(m.GetParams()),
		FitSeconds: fitSeconds,
		FitScore:   &metricSet{NDCG: float64(fit.NDCG), Recall: float64(fit.Recall), Precision: float64(fit.Precision)},
		Evaluate:   &metricSet{NDCG: float64(eval[0]), Recall: float64(eval[1]), Precision: float64(eval[2])},
		perUser:    rankWithModel(m, s, opt.topK),
	}
}

func paramsJSON(p model.Params) map[string]any {
	out := map[string]any{}
	for k, v := range p {
		out[string(k)] = v
	}
	return out
}

// mcnemarExact returns the exact two-sided McNemar p-value for b and c
// discordant pairs (binomial test of b against n=b+c, p=0.5).
func mcnemarExact(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1
	}
	lgN, _ := math.Lgamma(float64(n + 1))
	tail := 0.0
	for i := 0; i <= min(b, c); i++ {
		lgI, _ := math.Lgamma(float64(i + 1))
		lgNI, _ := math.Lgamma(float64(n - i + 1))
		tail += math.Exp(lgN - lgI - lgNI - float64(n)*math.Ln2)
	}
	return math.Min(1, 2*tail)
}

type pairedComparison struct {
	Seed       int     `json:"seed"`
	BothHit    int     `json:"both_hit"`
	OnlyBPR    int     `json:"only_bpr_hit"`
	OnlyALS    int     `json:"only_als_hit"`
	NeitherHit int     `json:"neither_hit"`
	PValue     float64 `json:"mcnemar_exact_p"`
}

func compare(bpr, als runResult, k int) pairedComparison {
	p := pairedComparison{Seed: bpr.Seed}
	for i := range bpr.perUser {
		b, a := bpr.perUser[i].rank <= k, als.perUser[i].rank <= k
		switch {
		case b && a:
			p.BothHit++
		case b:
			p.OnlyBPR++
		case a:
			p.OnlyALS++
		default:
			p.NeitherHit++
		}
	}
	p.PValue = mcnemarExact(p.OnlyBPR, p.OnlyALS)
	return p
}

type aggregate struct {
	Model                 string             `json:"model"`
	Runs                  int                `json:"runs"`
	NDCGMean, NDCGStd     float64            `json:"-"`
	NDCGMin, NDCGMax      float64            `json:"-"`
	RecallMean, RecallStd float64            `json:"-"`
	FitMean               float64            `json:"-"`
	Values                map[string]float64 `json:"values"`
}

func meanStd(xs []float64) (mean, std float64) {
	for _, x := range xs {
		mean += x
	}
	mean /= float64(len(xs))
	if len(xs) < 2 {
		return mean, 0
	}
	for _, x := range xs {
		std += (x - mean) * (x - mean)
	}
	return mean, math.Sqrt(std / float64(len(xs)-1))
}

func aggregateRuns(name string, runs []runResult) aggregate {
	var ndcg, rec, fit []float64
	for _, r := range runs {
		if r.Model == name {
			ndcg = append(ndcg, r.Evaluate.NDCG)
			rec = append(rec, r.Evaluate.Recall)
			fit = append(fit, r.FitSeconds)
		}
	}
	a := aggregate{Model: name, Runs: len(ndcg)}
	a.NDCGMean, a.NDCGStd = meanStd(ndcg)
	a.RecallMean, a.RecallStd = meanStd(rec)
	a.FitMean, _ = meanStd(fit)
	a.NDCGMin, a.NDCGMax = slices.Min(ndcg), slices.Max(ndcg)
	a.Values = map[string]float64{
		"ndcg_mean": a.NDCGMean, "ndcg_std": a.NDCGStd, "ndcg_min": a.NDCGMin, "ndcg_max": a.NDCGMax,
		"recall_mean": a.RecallMean, "recall_std": a.RecallStd, "fit_seconds_mean": a.FitMean,
	}
	return a
}

type dataStats struct {
	File                 string         `json:"file"`
	SHA256               string         `json:"sha256"`
	MD5                  string         `json:"md5"`
	Ratings              int            `json:"ratings"`
	PositiveRatings      int            `json:"positive_ratings"`
	Users                int            `json:"users"`
	Items                int            `json:"items"`
	ItemsWithPositive    int            `json:"items_with_a_positive_rating"`
	TrainFeedback        int            `json:"train_feedback"`
	TestFeedback         int            `json:"test_feedback"`
	UsersEvaluated       int            `json:"users_evaluated"`
	UsersWithoutPositive int            `json:"users_without_positive_rating"`
	MinTrainPerUser      int            `json:"min_train_feedback_per_evaluated_user"`
	ColdHeldOut          int            `json:"held_out_movies_with_no_training_like"`
	LatestTimestampTies  int            `json:"users_whose_latest_like_shares_its_second"`
	HeldOutStars         map[string]int `json:"held_out_star_distribution"`
	NegativesPerUser     int            `json:"negatives_per_user"`
	NegativesRatedLow    int            `json:"negatives_the_user_rated_below_threshold"`
	NegativesNeverRated  int            `json:"negatives_the_user_never_rated"`
	ChanceNDCG           float64        `json:"random_ranking_expected_ndcg"`
	ChanceRecall         float64        `json:"random_ranking_expected_recall"`
}

// validate checks the split and the candidates against the raw ratings and
// fails loudly on any leakage. It also collects the statistics reported.
func validate(s *evalSet, ratings []rating, opt options) (dataStats, error) {
	type key struct{ user, item string }
	byPair := map[key]rating{}
	for _, r := range ratings {
		byPair[key{r.user, r.item}] = r
	}
	st := dataStats{HeldOutStars: map[string]int{}, NegativesPerUser: opt.candidates, MinTrainPerUser: math.MaxInt}
	st.Ratings = len(ratings)
	for _, r := range ratings {
		if r.value >= opt.threshold {
			st.PositiveRatings++
		}
	}
	st.Users, st.Items = s.train.CountUsers(), s.train.CountItems()
	st.TrainFeedback, st.TestFeedback = s.train.CountFeedback(), s.test.CountFeedback()
	st.UsersEvaluated = len(s.users)
	st.UsersWithoutPositive = st.Users - st.UsersEvaluated
	for i, n := range s.popularity {
		if n > 0 || len(s.test.GetItemFeedback()[i]) > 0 {
			st.ItemsWithPositive++
		}
	}
	userDict, itemDict := s.train.GetUserDict(), s.train.GetItemDict()
	name := func(d *dataset.FreqDict, id int32) string {
		v, ok := d.String(id)
		if !ok {
			panic(fmt.Sprintf("unknown index %d", id))
		}
		return v
	}
	for i, u := range s.users {
		user := name(userDict, u)
		if n := len(s.test.GetUserFeedback()[u]); n != 1 {
			return st, fmt.Errorf("user %s has %d held-out movies, expected 1", user, n)
		}
		held := byPair[key{user, name(itemDict, s.heldOut[i])}]
		if held.value < opt.threshold {
			return st, fmt.Errorf("user %s: held-out movie %s rated %d < %d", user, held.item, held.value, opt.threshold)
		}
		st.HeldOutStars[strconv.Itoa(held.value)]++
		train := s.train.GetUserFeedback()[u]
		st.MinTrainPerUser = min(st.MinTrainPerUser, len(train))
		tied := false
		for _, it := range train {
			r := byPair[key{user, name(itemDict, it)}]
			if r.value < opt.threshold {
				return st, fmt.Errorf("user %s: training movie %s rated %d < %d", user, r.item, r.value, opt.threshold)
			}
			if it == s.heldOut[i] {
				return st, fmt.Errorf("user %s: held-out movie %s also in training", user, r.item)
			}
			if r.timestamp > held.timestamp {
				return st, fmt.Errorf("user %s: training like %s is later than the held-out like", user, r.item)
			}
			tied = tied || r.timestamp == held.timestamp
		}
		if tied {
			st.LatestTimestampTies++
		}
		if s.popularity[s.heldOut[i]] == 0 {
			st.ColdHeldOut++
		}
		negs := s.negatives[u]
		if len(negs) != opt.candidates || len(mapset.NewSet(negs...).Intersect(mapset.NewSet(append(train, s.heldOut[i])...)).ToSlice()) > 0 {
			return st, fmt.Errorf("user %s: %d negatives, or a negative is a liked movie", user, len(negs))
		}
		for _, it := range negs {
			if _, rated := byPair[key{user, name(itemDict, it)}]; rated {
				st.NegativesRatedLow++
			} else {
				st.NegativesNeverRated++
			}
		}
	}
	if st.UsersEvaluated == 0 {
		return st, fmt.Errorf("no user to evaluate")
	}
	// With the held-out movie at a uniformly random position among 1+N candidates.
	n := opt.candidates + 1
	for pos := 1; pos <= min(opt.topK, n); pos++ {
		st.ChanceNDCG += 1 / math.Log2(float64(pos)+1) / float64(n)
	}
	st.ChanceRecall = float64(min(opt.topK, n)) / float64(n)
	return st, nil
}

type provenance struct {
	Revision   string `json:"vcs_revision"`
	Modified   string `json:"vcs_modified"`
	VCSTime    string `json:"vcs_time"`
	Module     string `json:"module"`
	GoVersion  string `json:"go_version"`
	Platform   string `json:"platform"`
	NumCPU     int    `json:"num_cpu"`
	StartedUTC string `json:"started_utc"`
}

func readProvenance() provenance {
	p := provenance{GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH,
		NumCPU: runtime.NumCPU(), StartedUTC: time.Now().UTC().Format(time.RFC3339)}
	if info, ok := debug.ReadBuildInfo(); ok {
		p.Module = info.Main.Path
		for _, kv := range info.Settings {
			switch kv.Key {
			case "vcs.revision":
				p.Revision = kv.Value
			case "vcs.modified":
				p.Modified = kv.Value
			case "vcs.time":
				p.VCSTime = kv.Value
			}
		}
	}
	return p
}

type report struct {
	Provenance provenance         `json:"provenance"`
	Protocol   map[string]any     `json:"protocol"`
	Data       dataStats          `json:"data"`
	Aggregates []aggregate        `json:"aggregates"`
	Paired     []pairedComparison `json:"bpr_vs_als_paired_hits"`
	Runs       []runResult        `json:"runs"`
}

func main() {
	var opt options
	flag.StringVar(&opt.dataPath, "data", "", "path to MovieLens 100K u.data")
	flag.StringVar(&opt.outDir, "out", "lab8-results", "output directory")
	flag.IntVar(&opt.seeds, "seeds", 5, "number of seeds (0 .. seeds-1) per model")
	flag.IntVar(&opt.topK, "k", 10, "cut-off K of the top-K metrics")
	flag.IntVar(&opt.candidates, "candidates", 100, "sampled negatives per user")
	flag.IntVar(&opt.threshold, "threshold", 4, "minimum rating counted as relevant (liked)")
	flag.Parse()
	if opt.dataPath == "" {
		log.Fatal("-data is required")
	}
	if err := run(opt); err != nil {
		log.Fatal(err)
	}
}

func run(opt options) error {
	raw, err := os.ReadFile(opt.dataPath)
	if err != nil {
		return err
	}
	ratings, err := readRatings(strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	s := newEvalSet(buildDataset(ratings, opt.threshold), opt.candidates)
	stats, err := validate(s, ratings, opt)
	if err != nil {
		return fmt.Errorf("split validation failed: %w", err)
	}
	sha, md := sha256.Sum256(raw), md5.Sum(raw)
	stats.File, stats.SHA256, stats.MD5 = filepath.Base(opt.dataPath), hex.EncodeToString(sha[:]), hex.EncodeToString(md[:])
	group, labels := terciles(s)

	var runs []runResult
	pop := runResult{Model: "Popularity", Seed: -1, perUser: rankByPopularity(s, opt.topK)}
	summarize(&pop, s, opt.topK, group, labels)
	pop.Evaluate = &metricSet{NDCG: pop.PerUserMean.NDCG, Recall: pop.PerUserMean.Recall, Precision: pop.PerUserMean.Recall / float64(opt.topK)}
	runs = append(runs, pop)
	for _, name := range []string{"BPR", "ALS"} {
		for seed := range opt.seeds {
			r := runModel(name, seed, s, opt)
			summarize(&r, s, opt.topK, group, labels)
			if math.Abs(r.Evaluate.NDCG-r.FromRank.NDCG) > 1e-4 || math.Abs(r.Evaluate.Recall-r.FromRank.Recall) > 1e-4 {
				return fmt.Errorf("%s seed %d: cf.Evaluate (%v) disagrees with recomputation (%v)", name, seed, r.Evaluate, r.FromRank)
			}
			log.Printf("%s seed %d: NDCG@%d=%.4f Recall@%d=%.4f fit=%.1fs", name, seed, opt.topK, r.Evaluate.NDCG, opt.topK, r.Evaluate.Recall, r.FitSeconds)
			runs = append(runs, r)
		}
	}
	rep := report{
		Provenance: readProvenance(),
		Protocol: map[string]any{
			"split": "dataset.SplitLatest: latest liked movie per user held out", "relevance": fmt.Sprintf("rating >= %d", opt.threshold),
			"k": opt.topK, "negatives": opt.candidates, "negative_sampler": "Dataset.SampleUserNegatives (seed 0)",
			"seeds": opt.seeds, "fit_jobs": 1, "early_stopping_patience": 0,
			"hyperparameters": "Gorse defaults; BPR: factors 16, epochs 100, lr 0.05, reg 0.01, init std 0.001; ALS: factors 16, epochs 50, reg 0.06, alpha 0.001, init std 0.1",
		},
		Data: stats,
	}
	for _, name := range []string{"Popularity", "BPR", "ALS"} {
		rep.Aggregates = append(rep.Aggregates, aggregateRuns(name, runs))
	}
	for seed := range opt.seeds {
		rep.Paired = append(rep.Paired, compare(runs[1+seed], runs[1+opt.seeds+seed], opt.topK))
	}
	rep.Runs = runs
	return writeOutputs(opt, s, rep, group)
}

func writeOutputs(opt options, s *evalSet, rep report, group []int) error {
	if err := os.MkdirAll(opt.outDir, 0o755); err != nil {
		return err
	}
	js, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(opt.outDir, "results.json"), js, 0o644); err != nil {
		return err
	}
	if err = writePerUser(filepath.Join(opt.outDir, "per_user.csv"), s, rep.Runs, group); err != nil {
		return err
	}
	md := markdown(opt, rep)
	fmt.Print(md)
	return os.WriteFile(filepath.Join(opt.outDir, "summary.md"), []byte(md), 0o644)
}

func writePerUser(path string, s *evalSet, runs []runResult, group []int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"model", "seed", "user_id", "held_out_item_id", "held_out_train_popularity", "popularity_tercile", "rank_among_candidates", "ndcg_at_k", "recall_at_k"})
	for _, r := range runs {
		for i, u := range r.perUser {
			user, _ := s.train.GetUserDict().String(s.users[i])
			item, _ := s.train.GetItemDict().String(s.heldOut[i])
			_ = w.Write([]string{r.Model, strconv.Itoa(r.Seed), user, item, strconv.Itoa(s.popularity[s.heldOut[i]]),
				strconv.Itoa(group[i] + 1), strconv.Itoa(u.rank), strconv.FormatFloat(u.ndcg, 'f', 6, 64), strconv.FormatFloat(u.rec, 'f', 0, 64)})
		}
	}
	w.Flush()
	return w.Error()
}

func markdown(opt options, rep report) string {
	var b strings.Builder
	d, p, k := rep.Data, rep.Provenance, opt.topK
	fmt.Fprintf(&b, "## Lab 8 - Gorse recommendation quality (MovieLens 100K)\n\n")
	fmt.Fprintf(&b, "- Source revision: `%s` (modified: %s), %s, %s, %d CPUs\n", p.Revision, p.Modified, p.GoVersion, p.Platform, p.NumCPU)
	fmt.Fprintf(&b, "- Data: `%s` md5 `%s`; %d ratings, %d liked (>= %d stars); %d users, %d movies\n", d.File, d.MD5, d.Ratings, d.PositiveRatings, opt.threshold, d.Users, d.Items)
	fmt.Fprintf(&b, "- Split: %d training likes, %d held-out likes (latest per user); %d users evaluated, %d without any like excluded\n", d.TrainFeedback, d.TestFeedback, d.UsersEvaluated, d.UsersWithoutPositive)
	fmt.Fprintf(&b, "- Candidates per user: 1 held-out + %d sampled negatives (%d never rated, %d rated below %d stars in total)\n", opt.candidates, d.NegativesNeverRated, d.NegativesRatedLow, opt.threshold)
	fmt.Fprintf(&b, "- Random ranking would score NDCG@%d = %.4f, Recall@%d = %.4f\n\n", k, d.ChanceNDCG, k, d.ChanceRecall)
	fmt.Fprintf(&b, "| Model | Runs | NDCG@%d mean ± sd [min, max] | Recall@%d mean ± sd | Mean fit time (s, 1 thread) |\n|---|---:|---|---|---:|\n", k, k)
	for _, a := range rep.Aggregates {
		fmt.Fprintf(&b, "| %s | %d | %.4f ± %.4f [%.4f, %.4f] | %.4f ± %.4f | %.1f |\n", a.Model, a.Runs, a.NDCGMean, a.NDCGStd, a.NDCGMin, a.NDCGMax, a.RecallMean, a.RecallStd, a.FitMean)
	}
	fmt.Fprintf(&b, "\n### Per run (cf.Evaluate; recomputed from rank must match)\n\n| Model | Seed | NDCG@%d | Recall@%d | Precision@%d | Hits | Median rank /%d | Recomputed NDCG | Fit s |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|\n", k, k, k, opt.candidates+1)
	for _, r := range rep.Runs {
		fmt.Fprintf(&b, "| %s | %d | %.4f | %.4f | %.4f | %d/%d | %.0f | %.4f | %.1f |\n", r.Model, r.Seed, r.Evaluate.NDCG, r.Evaluate.Recall, r.Evaluate.Precision, r.Hits, r.Users, r.MedianRank, r.FromRank.NDCG, r.FitSeconds)
	}
	fmt.Fprintf(&b, "\n### BPR vs ALS on the same users (hit = held-out movie in top %d)\n\n| Seed | Both hit | Only BPR | Only ALS | Neither | McNemar exact p |\n|---:|---:|---:|---:|---:|---:|\n", k)
	for _, c := range rep.Paired {
		fmt.Fprintf(&b, "| %d | %d | %d | %d | %d | %.3g |\n", c.Seed, c.BothHit, c.OnlyBPR, c.OnlyALS, c.NeitherHit, c.PValue)
	}
	fmt.Fprintf(&b, "\n### Recall@%d by popularity of the held-out movie (mean over seeds)\n\n| Group | Users |", k)
	for _, a := range rep.Aggregates {
		fmt.Fprintf(&b, " %s |", a.Model)
	}
	fmt.Fprintf(&b, "\n|---|---:|%s\n", strings.Repeat("---:|", len(rep.Aggregates)))
	for g, grp := range rep.Runs[0].ByPopular {
		fmt.Fprintf(&b, "| %s | %d |", grp.Group, grp.Users)
		for _, a := range rep.Aggregates {
			var xs []float64
			for _, r := range rep.Runs {
				if r.Model == a.Model {
					xs = append(xs, r.ByPopular[g].Recall)
				}
			}
			m, _ := meanStd(xs)
			fmt.Fprintf(&b, " %.4f |", m)
		}
		b.WriteString("\n")
	}
	return b.String()
}
