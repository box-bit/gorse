// Lab #8 (Ondrej Müller) - offline quality evaluation of Gorse's
// click-through-rate ranker (model/ctr, AFM factorization machine) on the
// Frappe context-aware app-usage dataset.
//
// Protocol (see lab08-muller/LAB8_ANALYSIS.md):
//   - data: Gorse's built-in "frappe" dataset, loaded with the fork's own
//     ctr.LoadDataFromBuiltIn; the provided train/test files are used as they
//     are (no re-split), and the test rows are never used for training,
//     early stopping or model selection;
//   - model: ctr.NewAFM with Gorse's default hyperparameters; only NFactors is
//     changed between the two configurations (default 16 vs 32);
//   - training: AFM.Fit with early stopping OFF (Patience = 0), so every run
//     trains for the same fixed number of epochs and the test set cannot
//     influence the model;
//   - seeds: the weight initialization uses the global math/rand generator; the
//     go:debug directive below makes rand.Seed effective again (it is a no-op
//     by default since Go 1.24), so a seed fully determines a run;
//   - scoring: Gorse's own ctr.EvaluateClassification (AUC, precision, recall,
//     accuracy), plus an independent AUC recomputation from the raw scores
//     (tie-aware), a split of the test rows into "user-app pair seen in
//     training" vs "unseen pair", and the training-set AUC (overfitting gap).
//go:debug randseednop=0

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorse-io/gorse/model"
	"github.com/gorse-io/gorse/model/ctr"
	"github.com/samber/lo"
)

// Frappe (libFM format, as released by He & Chua 2017): every row has 10
// one-hot fields; field 1 is the user, field 2 the app (item), fields 3-10
// are the context (daytime, weekday, isweekend, homework, cost, weather,
// country, city). Feature ids are global, so the ranges below identify them.
const (
	userMin, userMax = 0, 956
	itemMin, itemMax = 957, 5038
	fieldsPerRow     = 10
)

type datasetStats struct {
	Name                 string            `json:"name"`
	Files                map[string]string `json:"sha256"`
	TrainRows            int               `json:"train_rows"`
	TrainPos             int               `json:"train_pos"`
	TrainNeg             int               `json:"train_neg"`
	TestRows             int               `json:"test_rows"`
	TestPos              int               `json:"test_pos"`
	TestNeg              int               `json:"test_neg"`
	Features             int               `json:"features"`
	TrainUsers           int               `json:"train_users"`
	TrainItems           int               `json:"train_items"`
	TestUsers            int               `json:"test_users"`
	TestItems            int               `json:"test_items"`
	TestUsersUnseen      int               `json:"test_users_not_in_train"`
	TestItemsUnseen      int               `json:"test_items_not_in_train"`
	TestRowsDupTrain     int               `json:"test_rows_identical_to_a_train_row"`
	TrainPosPairs        int               `json:"train_user_app_pairs_with_positive_rows"`
	TrainNegPairs        int               `json:"train_user_app_pairs_with_negative_rows"`
	TrainPairsBothLabels int               `json:"train_user_app_pairs_with_both_labels"`
	TestPosRepeatPair    int               `json:"test_positives_pair_positive_in_train"`
	TestPosNewPair       int               `json:"test_positives_pair_not_in_train"`
	TestNegPairInTrain   int               `json:"test_negatives_pair_in_train"`
}

type segment struct {
	Name string    `json:"name"`
	Rows int       `json:"rows"`
	AUC  aucResult `json:"auc"`
}

type runResult struct {
	Config       string           `json:"config"`
	NFactors     int              `json:"n_factors"`
	Seed         int64            `json:"seed"`
	Params       map[string]any   `json:"params"`
	TrainSeconds float64          `json:"train_seconds"`
	Gorse        ctr.Score        `json:"gorse_evaluate_classification"`
	Independent  aucResult        `json:"independent_auc"`
	Threshold    thresholdMetrics `json:"threshold_logit_gt_0"`
	TrainAUC     aucResult        `json:"train_auc"`
	Segments     []segment        `json:"segments"`
}

type report struct {
	GeneratedAt string         `json:"generated_at"`
	Provenance  map[string]any `json:"provenance"`
	Dataset     datasetStats   `json:"dataset"`
	Protocol    map[string]any `json:"protocol"`
	Baselines   []baseline     `json:"baselines_without_ml"`
	Runs        []runResult    `json:"runs"`
	Summary     []summaryRow   `json:"summary"`
	Repeat      *repeatCheck   `json:"repeat_check,omitempty"`
}

type baseline struct {
	Name     string    `json:"name"`
	AUC      aucResult `json:"auc"`
	Segments []segment `json:"segments"`
}

type summaryRow struct {
	Config        string  `json:"config"`
	NFactors      int     `json:"n_factors"`
	Seeds         int     `json:"seeds"`
	AUCMean       float64 `json:"auc_mean"`
	AUCStd        float64 `json:"auc_std"`
	AUCMin        float64 `json:"auc_min"`
	AUCMax        float64 `json:"auc_max"`
	PrecisionMean float64 `json:"precision_mean"`
	RecallMean    float64 `json:"recall_mean"`
	AccuracyMean  float64 `json:"accuracy_mean"`
	TrainAUCMean  float64 `json:"train_auc_mean"`
	RepeatAUCMean float64 `json:"repeat_pos_auc_mean"`
	NewPosAUCMean float64 `json:"new_pos_auc_mean"`
	SecondsMean   float64 `json:"train_seconds_mean"`
}

type repeatCheck struct {
	Config    string  `json:"config"`
	Seed      int64   `json:"seed"`
	AUCFirst  float32 `json:"auc_first"`
	AUCSecond float32 `json:"auc_second"`
	Identical bool    `json:"identical"`
}

func main() {
	factorsFlag := flag.String("factors", "16,32", "NFactors of the configurations to compare (first = baseline)")
	seeds := flag.Int("seeds", 3, "number of training seeds per configuration (0 .. seeds-1)")
	epochs := flag.Int("epochs", 0, "training epochs; 0 = Gorse default (50)")
	jobs := flag.Int("jobs", runtime.NumCPU(), "worker threads")
	repeat := flag.Bool("repeat-check", true, "train the first configuration with seed 0 a second time and check that the AUC is identical")
	outDir := flag.String("out", "lab08-results", "output directory for report.json and report.md")
	flag.Parse()

	var factors []int
	for _, s := range strings.Split(*factorsFlag, ",") {
		f, err := strconv.Atoi(strings.TrimSpace(s))
		must(err)
		factors = append(factors, f)
	}
	must(os.MkdirAll(*outDir, 0o755))

	rep := report{GeneratedAt: time.Now().UTC().Format(time.RFC3339), Provenance: provenance(*jobs)}

	// ---- data -------------------------------------------------------------
	train, test, err := ctr.LoadDataFromBuiltIn("frappe")
	must(err)
	rep.Dataset = describe(train, test)
	printJSON("dataset", rep.Dataset)
	repeatPair := positivePairs(train)

	defaultEpochs := 50 // AFM.SetParams default
	nEpochs := defaultEpochs
	if *epochs > 0 {
		nEpochs = *epochs
	}
	rep.Protocol = map[string]any{
		"model":              "ctr.NewAFM (factorization machine), Gorse defaults except NFactors",
		"configs_n_factors":  factors,
		"baseline_n_factors": factors[0],
		"epochs":             nEpochs,
		"early_stopping":     "off (FitConfig.Patience = 0)",
		"seeds":              fmt.Sprintf("0..%d", *seeds-1),
		"threshold":          "logit > 0 (probability > 0.5), as in ctr.Precision/Recall/Accuracy",
		"primary_metric":     "AUC over all test rows (n_pos x n_neg pairs)",
		"denominator":        fmt.Sprintf("%d test rows: %d positive x %d negative = %d pairs", rep.Dataset.TestRows, rep.Dataset.TestPos, rep.Dataset.TestNeg, rep.Dataset.TestPos*rep.Dataset.TestNeg),
		"jobs":               *jobs,
	}

	// ---- reference points without machine learning --------------------------
	// random: uniform random scores (fixed seed)
	// pair lookup: 1 if the user used this app in training (any context), else 0
	// app popularity: number of positive training rows of the app
	// lookup + popularity: pair lookup first, ties broken by app popularity
	rng := rand.New(rand.NewSource(12345))
	pop := appPopularity(train)
	named := map[string][]float32{}
	order := []string{"random scores", "pair lookup (used this app before?)", "app popularity", "pair lookup, then app popularity"}
	for i := 0; i < test.Count(); i++ {
		var lookup float32
		if repeatPair[pairOf(test, i)] {
			lookup = 1
		}
		p := float32(pop[test.ContextLabels[i][1].A])
		named[order[0]] = append(named[order[0]], rng.Float32())
		named[order[1]] = append(named[order[1]], lookup)
		named[order[2]] = append(named[order[2]], p)
		named[order[3]] = append(named[order[3]], lookup*1e6+p)
	}
	for _, name := range order {
		all, segs := scoreTest(test, named[name], repeatPair)
		rep.Baselines = append(rep.Baselines, baseline{Name: name, AUC: all, Segments: segs})
		fmt.Printf("RESULT baseline=%q auc=%.4f auc_strict=%.4f repeat_pos_auc=%.4f new_pos_auc=%.4f\n", name, all.AUC, all.AUCStrict, segs[0].AUC.AUC, segs[1].AUC.AUC)
	}

	// ---- training and evaluation -------------------------------------------
	for _, f := range factors {
		for s := int64(0); s < int64(*seeds); s++ {
			r := trainAndEvaluate(f, s, nEpochs, *jobs, train, test, repeatPair)
			if f == factors[0] {
				r.Config = "baseline (Gorse default)"
			} else {
				r.Config = "comparison"
			}
			rep.Runs = append(rep.Runs, r)
			fmt.Printf("RESULT config=%q factors=%d seed=%d gorse_auc=%.4f independent_auc=%.4f strict_auc=%.4f precision=%.4f recall=%.4f accuracy=%.4f train_auc=%.4f repeat_pos_auc=%.4f new_pos_auc=%.4f train_s=%.1f\n",
				r.Config, f, s, r.Gorse.AUC, r.Independent.AUC, r.Independent.AUCStrict, r.Gorse.Precision, r.Gorse.Recall, r.Gorse.Accuracy,
				r.TrainAUC.AUC, r.Segments[0].AUC.AUC, r.Segments[1].AUC.AUC, r.TrainSeconds)
			// self-check: our recomputation must agree with Gorse's evaluator
			if math.Abs(float64(r.Gorse.AUC)-r.Independent.AUCStrict) > 1e-3 {
				fail("AUC mismatch: Gorse %.6f vs independent (strict) %.6f", r.Gorse.AUC, r.Independent.AUCStrict)
			}
			if math.Abs(float64(r.Gorse.Precision)-r.Threshold.Precision) > 1e-4 ||
				math.Abs(float64(r.Gorse.Recall)-r.Threshold.Recall) > 1e-4 {
				fail("precision/recall mismatch: Gorse %v vs independent %+v", r.Gorse, r.Threshold)
			}
		}
	}
	if *repeat {
		r := trainAndEvaluate(factors[0], 0, nEpochs, *jobs, train, test, repeatPair)
		first := rep.Runs[0].Gorse.AUC
		rep.Repeat = &repeatCheck{Config: "baseline", Seed: 0, AUCFirst: first, AUCSecond: r.Gorse.AUC, Identical: first == r.Gorse.AUC}
		fmt.Printf("RESULT repeat-check factors=%d seed=0 auc_first=%.6f auc_second=%.6f identical=%v\n", factors[0], first, r.Gorse.AUC, rep.Repeat.Identical)
	}

	rep.Summary = summarize(rep.Runs, factors)
	for _, s := range rep.Summary {
		fmt.Printf("SUMMARY config=%q factors=%d seeds=%d auc=%.4f±%.4f [%.4f..%.4f] precision=%.4f recall=%.4f accuracy=%.4f train_auc=%.4f repeat_pos_auc=%.4f new_pos_auc=%.4f train_s=%.1f\n",
			s.Config, s.NFactors, s.Seeds, s.AUCMean, s.AUCStd, s.AUCMin, s.AUCMax, s.PrecisionMean, s.RecallMean, s.AccuracyMean, s.TrainAUCMean, s.RepeatAUCMean, s.NewPosAUCMean, s.SecondsMean)
	}

	b, err := json.MarshalIndent(rep, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, "report.json"), b, 0o644))
	must(os.WriteFile(filepath.Join(*outDir, "report.md"), []byte(markdown(rep)), 0o644))
	fmt.Println("wrote", filepath.Join(*outDir, "report.json"), "and report.md")
}

func trainAndEvaluate(nFactors int, seed int64, nEpochs, jobs int, train, test *ctr.Dataset, repeatPair map[[2]int32]bool) runResult {
	//nolint:staticcheck // rand.Seed is deliberately used: Gorse's nn package draws from the global generator.
	rand.Seed(seed)
	params := model.Params{model.NFactors: nFactors, model.NEpochs: nEpochs}
	m := ctr.NewAFM(params)
	cfg := ctr.NewFitConfig().SetJobs(jobs).SetVerbose(nEpochs).SetPatience(0)
	start := time.Now()
	m.Fit(context.Background(), train, test, cfg)
	elapsed := time.Since(start).Seconds()

	r := runResult{NFactors: nFactors, Seed: seed, TrainSeconds: elapsed, Params: map[string]any{}}
	for k, v := range m.GetParams() {
		r.Params[string(k)] = v
	}
	// Gorse's own evaluator - the numbers a running Gorse master would report.
	r.Gorse = ctr.EvaluateClassification(m, test, jobs)

	// Raw scores for the independent checks and the segment analysis.
	testScores := predict(m, test, jobs)
	r.Independent, r.Segments = scoreTest(test, testScores, repeatPair)
	var pos, neg []float32
	for i, s := range testScores {
		if test.GetTarget(i) > 0 {
			pos = append(pos, s)
		} else {
			neg = append(neg, s)
		}
	}
	r.Threshold = computeThreshold(pos, neg)
	trainScores := predict(m, train, jobs)
	var tp, tn []float32
	for i, s := range trainScores {
		if train.GetTarget(i) > 0 {
			tp = append(tp, s)
		} else {
			tn = append(tn, s)
		}
	}
	r.TrainAUC = computeAUC(tp, tn)
	return r
}

// predict returns the model's raw score (logit) for every row, using the same
// batch inference path as ctr.EvaluateClassification.
func predict(m *ctr.AFM, d *ctr.Dataset, jobs int) []float32 {
	x := make([]lo.Tuple2[[]int32, []float32], d.Count())
	e := make([][][]uint16, d.Count())
	for i := 0; i < d.Count(); i++ {
		indices, values, embeddings, _ := d.Get(i)
		x[i] = lo.Tuple2[[]int32, []float32]{A: indices, B: values}
		e[i] = embeddings
	}
	return m.BatchInternalPredict(x, e, jobs)
}

// describe counts rows, labels, users and apps, and checks the field layout
// and the overlap between the training and test files.
func describe(train, test *ctr.Dataset) datasetStats {
	st := datasetStats{Name: "frappe (Gorse built-in, libFM format)", Files: map[string]string{}}
	trainPath, testPath, err := model.LocateBuiltInDataset("frappe", model.FormatLibFM)
	must(err)
	st.Files["train.libfm"] = sha256File(trainPath)
	st.Files["test.libfm"] = sha256File(testPath)
	st.TrainRows, st.TestRows = train.Count(), test.Count()
	st.Features = int(train.GetIndex().Len())
	count := func(d *ctr.Dataset) (pos, neg int, users, items map[int32]bool) {
		users, items = map[int32]bool{}, map[int32]bool{}
		for i := 0; i < d.Count(); i++ {
			x := d.ContextLabels[i]
			if len(x) != fieldsPerRow || x[0].A < userMin || x[0].A > userMax || x[1].A < itemMin || x[1].A > itemMax {
				fail("row %d does not have the expected Frappe layout: %v", i, x)
			}
			users[x[0].A], items[x[1].A] = true, true
			if d.GetTarget(i) > 0 {
				pos++
			} else {
				neg++
			}
		}
		return
	}
	var trU, trI, teU, teI map[int32]bool
	st.TrainPos, st.TrainNeg, trU, trI = count(train)
	st.TestPos, st.TestNeg, teU, teI = count(test)
	st.TrainUsers, st.TrainItems, st.TestUsers, st.TestItems = len(trU), len(trI), len(teU), len(teI)
	for u := range teU {
		if !trU[u] {
			st.TestUsersUnseen++
		}
	}
	for i := range teI {
		if !trI[i] {
			st.TestItemsUnseen++
		}
	}
	rowKey := func(x []lo.Tuple2[int32, float32]) string {
		ids := make([]string, len(x))
		for i, f := range x {
			ids[i] = strconv.Itoa(int(f.A))
		}
		sort.Strings(ids)
		return strings.Join(ids, " ")
	}
	trainRows := map[string]bool{}
	for i := 0; i < train.Count(); i++ {
		trainRows[rowKey(train.ContextLabels[i])] = true
	}
	// label consistency of user-app pairs inside the training file
	posPairs, negPairs := positivePairs(train), map[[2]int32]bool{}
	for i := 0; i < train.Count(); i++ {
		if train.GetTarget(i) <= 0 {
			negPairs[pairOf(train, i)] = true
		}
	}
	st.TrainPosPairs, st.TrainNegPairs = len(posPairs), len(negPairs)
	for p := range negPairs {
		if posPairs[p] {
			st.TrainPairsBothLabels++
		}
	}
	for i := 0; i < test.Count(); i++ {
		x := test.ContextLabels[i]
		if trainRows[rowKey(x)] {
			st.TestRowsDupTrain++
		}
		p := pairOf(test, i)
		switch {
		case test.GetTarget(i) > 0 && posPairs[p]:
			st.TestPosRepeatPair++
		case test.GetTarget(i) > 0:
			st.TestPosNewPair++
		case posPairs[p] || negPairs[p]:
			st.TestNegPairInTrain++
		}
	}
	return st
}

// positivePairs returns the user-app pairs that have at least one positive
// row in d ("the user has used this app before").
func positivePairs(d *ctr.Dataset) map[[2]int32]bool {
	m := map[[2]int32]bool{}
	for i := 0; i < d.Count(); i++ {
		if d.GetTarget(i) > 0 {
			x := d.ContextLabels[i]
			m[[2]int32{x[0].A, x[1].A}] = true
		}
	}
	return m
}

// appPopularity returns, per app feature id, the number of positive training rows.
func appPopularity(d *ctr.Dataset) map[int32]int {
	m := map[int32]int{}
	for i := 0; i < d.Count(); i++ {
		if d.GetTarget(i) > 0 {
			m[d.ContextLabels[i][1].A]++
		}
	}
	return m
}

func pairOf(d *ctr.Dataset, i int) [2]int32 {
	x := d.ContextLabels[i]
	return [2]int32{x[0].A, x[1].A}
}

// scoreTest evaluates one score per test row: the AUC over all test rows, and
// the AUC of each group of positives against ALL negatives:
//   - "repeat" positives: the user-app pair was already positive in training
//     (the user used this app before, in another context);
//   - "new" positives: the user-app pair never occurs in training.
func scoreTest(test *ctr.Dataset, scores []float32, repeatPair map[[2]int32]bool) (all aucResult, segs []segment) {
	var pos, neg, repPos, newPos []float32
	var negRepeat int
	for i, s := range scores {
		rep := repeatPair[pairOf(test, i)]
		if test.GetTarget(i) > 0 {
			pos = append(pos, s)
			if rep {
				repPos = append(repPos, s)
			} else {
				newPos = append(newPos, s)
			}
		} else {
			neg = append(neg, s)
			if rep {
				negRepeat++
			}
		}
	}
	if negRepeat > 0 {
		fail("%d negative test rows have a user-app pair that is positive in training; segment definition invalid", negRepeat)
	}
	return computeAUC(pos, neg), []segment{
		{Name: "repeat positives (pair positive in training) vs all negatives", Rows: len(repPos) + len(neg), AUC: computeAUC(repPos, neg)},
		{Name: "new-pair positives (pair not in training) vs all negatives", Rows: len(newPos) + len(neg), AUC: computeAUC(newPos, neg)},
	}
}

func summarize(runs []runResult, factors []int) []summaryRow {
	var out []summaryRow
	for _, f := range factors {
		var rs []runResult
		for _, r := range runs {
			if r.NFactors == f {
				rs = append(rs, r)
			}
		}
		if len(rs) == 0 {
			continue
		}
		auc := lo.Map(rs, func(r runResult, _ int) float64 { return float64(r.Gorse.AUC) })
		mean, std := meanStd(auc)
		avg := func(g func(r runResult) float64) float64 {
			m, _ := meanStd(lo.Map(rs, func(r runResult, _ int) float64 { return g(r) }))
			return m
		}
		out = append(out, summaryRow{
			Config: rs[0].Config, NFactors: f, Seeds: len(rs),
			AUCMean: mean, AUCStd: std, AUCMin: lo.Min(auc), AUCMax: lo.Max(auc),
			PrecisionMean: avg(func(r runResult) float64 { return float64(r.Gorse.Precision) }),
			RecallMean:    avg(func(r runResult) float64 { return float64(r.Gorse.Recall) }),
			AccuracyMean:  avg(func(r runResult) float64 { return float64(r.Gorse.Accuracy) }),
			TrainAUCMean:  avg(func(r runResult) float64 { return r.TrainAUC.AUC }),
			RepeatAUCMean: avg(func(r runResult) float64 { return r.Segments[0].AUC.AUC }),
			NewPosAUCMean: avg(func(r runResult) float64 { return r.Segments[1].AUC.AUC }),
			SecondsMean:   avg(func(r runResult) float64 { return r.TrainSeconds }),
		})
	}
	return out
}

// meanStd returns the mean and the sample standard deviation (n-1).
func meanStd(xs []float64) (float64, float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	mean := sum / float64(len(xs))
	if len(xs) < 2 {
		return mean, 0
	}
	var ss float64
	for _, x := range xs {
		ss += (x - mean) * (x - mean)
	}
	return mean, math.Sqrt(ss / float64(len(xs)-1))
}

func markdown(rep report) string {
	var b strings.Builder
	d := rep.Dataset
	fmt.Fprintf(&b, "# Lab #8 (Müller) - Gorse CTR ranker on Frappe\n\nGenerated %s. Commit `%v`.\n\n", rep.GeneratedAt, rep.Provenance["vcs.revision"])
	fmt.Fprintf(&b, "## Data\n\n| | train | test |\n|---|---:|---:|\n| rows | %d | %d |\n| positive | %d | %d |\n| negative | %d | %d |\n| users | %d | %d |\n| apps | %d | %d |\n\n",
		d.TrainRows, d.TestRows, d.TrainPos, d.TestPos, d.TrainNeg, d.TestNeg, d.TrainUsers, d.TestUsers, d.TrainItems, d.TestItems)
	fmt.Fprintf(&b, "Test rows identical to a training row: %d. Test users not in training: %d, test apps not in training: %d.\n\n", d.TestRowsDupTrain, d.TestUsersUnseen, d.TestItemsUnseen)
	fmt.Fprintf(&b, "User-app pairs in training: %d with positive rows, %d with negative rows, %d with both labels. Test positives whose pair is already positive in training (repeat use, other context): %d; test positives with a new pair: %d; test negatives whose pair occurs in training: %d.\n\n",
		d.TrainPosPairs, d.TrainNegPairs, d.TrainPairsBothLabels, d.TestPosRepeatPair, d.TestPosNewPair, d.TestNegPairInTrain)
	b.WriteString("## Reference points without machine learning\n\n| Ranking | AUC (ties 0.5) | AUC (Gorse convention, ties 0) | AUC repeat positives vs negatives | AUC new-pair positives vs negatives |\n|---|---:|---:|---:|---:|\n")
	for _, bl := range rep.Baselines {
		fmt.Fprintf(&b, "| %s | %.4f | %.4f | %.4f | %.4f |\n", bl.Name, bl.AUC.AUC, bl.AUC.AUCStrict, bl.Segments[0].AUC.AUC, bl.Segments[1].AUC.AUC)
	}
	b.WriteString("\n")
	b.WriteString("## Summary (mean over seeds)\n\n| Config | NFactors | Seeds | AUC mean ± sd | AUC min..max | Precision | Recall | Accuracy | Train AUC | AUC repeat pos. | AUC new-pair pos. | Train s |\n|---|---:|---:|---|---|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, s := range rep.Summary {
		fmt.Fprintf(&b, "| %s | %d | %d | %.4f ± %.4f | %.4f..%.4f | %.4f | %.4f | %.4f | %.4f | %.4f | %.4f | %.1f |\n",
			s.Config, s.NFactors, s.Seeds, s.AUCMean, s.AUCStd, s.AUCMin, s.AUCMax, s.PrecisionMean, s.RecallMean, s.AccuracyMean, s.TrainAUCMean, s.RepeatAUCMean, s.NewPosAUCMean, s.SecondsMean)
	}
	b.WriteString("\n## Per run\n\n| Config | NFactors | Seed | AUC (Gorse) | AUC (independent, ties 0.5) | Tie pairs | Precision | Recall | Accuracy | TP | FP | TN | FN | Train AUC | Train s |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range rep.Runs {
		fmt.Fprintf(&b, "| %s | %d | %d | %.4f | %.4f | %.0f | %.4f | %.4f | %.4f | %d | %d | %d | %d | %.4f | %.1f |\n",
			r.Config, r.NFactors, r.Seed, r.Gorse.AUC, r.Independent.AUC, r.Independent.TiePairs, r.Gorse.Precision, r.Gorse.Recall, r.Gorse.Accuracy,
			r.Threshold.TP, r.Threshold.FP, r.Threshold.TN, r.Threshold.FN, r.TrainAUC.AUC, r.TrainSeconds)
	}
	if rep.Repeat != nil {
		fmt.Fprintf(&b, "\nRepeat check (baseline, seed 0 trained twice): AUC %.6f vs %.6f, identical = %v.\n", rep.Repeat.AUCFirst, rep.Repeat.AUCSecond, rep.Repeat.Identical)
	}
	return b.String()
}

func provenance(jobs int) map[string]any {
	p := map[string]any{"go": runtime.Version(), "goos": runtime.GOOS, "goarch": runtime.GOARCH, "num_cpu": runtime.NumCPU(), "jobs": jobs}
	if bi, ok := debug.ReadBuildInfo(); ok {
		p["module"] = bi.Main.Path
		for _, s := range bi.Settings {
			if strings.HasPrefix(s.Key, "vcs.") || s.Key == "DefaultGODEBUG" {
				p[s.Key] = s.Value
			}
		}
	}
	if sha := os.Getenv("GITHUB_SHA"); sha != "" {
		p["github_sha"] = sha
		p["github_run"] = os.Getenv("GITHUB_SERVER_URL") + "/" + os.Getenv("GITHUB_REPOSITORY") + "/actions/runs/" + os.Getenv("GITHUB_RUN_ID")
	}
	printJSON("provenance", p)
	return p
}

func sha256File(path string) string {
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	must(err)
	return hex.EncodeToString(h.Sum(nil))
}

func printJSON(label string, v any) {
	b, _ := json.Marshal(v)
	fmt.Printf("%s %s\n", strings.ToUpper(label), b)
}

func must(err error) {
	if err != nil {
		fail("%v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "ERROR "+format+"\n", args...)
	os.Exit(1)
}
