# /// script
# requires-python = ">=3.11"
# dependencies = ["scipy", "matplotlib"]
# ///
"""Lab 9, individual study: analysis. The rules were fixed before labelling.

Run from the repository root, after label_sheet.csv is filled in:
  uv run lab9-muller/analyze.py

Q1 Do ML PRs change tests as often as non-ML PRs?   (Fisher exact test)
Q2 Do ML PRs take longer to merge?                  (Mann-Whitney U test)
Q3 Do bigger PRs take longer to merge?              (Spearman, all eligible PRs)
"mixed" and "uncertain" are left out of the main comparison, then counted as ML
and as non-ML to see if the answer changes. Two debatable labels (1387, 1197) are
also switched as an extra check, chosen before any result was seen.
Writes results.json, fig_tests.png, fig_merge_time.png and fig_size.png.
"""
import csv
import json
from datetime import datetime
from pathlib import Path
from statistics import median

from scipy.stats import fisher_exact, mannwhitneyu, spearmanr

HERE = Path(__file__).resolve().parent
LABELS = {"ml": "ML", "non-ml": "non-ML", "mixed": "mixed", "uncertain": "uncertain"}
CODE, GENERATED = (".go", ".c", ".s"), (".pb.go", "_string.go")


def is_test(f):
    return f.lower().endswith("_test.go")


def is_code(f):
    f = f.lower()
    return f.endswith(CODE) and not f.endswith(GENERATED) and not is_test(f)


prs = {p["pr"]: p for p in json.loads((HERE / "prs_2026.json").read_text("utf-8"))}
for p in prs.values():
    p["hours"] = (datetime.fromisoformat(p["merged_at"])
                  - datetime.fromisoformat(p["created_at"])).total_seconds() / 3600
    p["size"] = p["additions"] + p["deletions"]
    p["tests"] = any(is_test(f) for f in p["files"])

problems, no_reason, sample = [], [], []
with (HERE / "label_sheet.csv").open(newline="", encoding="utf-8-sig") as f:
    for r in csv.DictReader(f):
        label = LABELS.get(r["label"].strip().lower())
        if not label:
            problems.append(f"{r['pr']}: label is '{r['label']}'")
        if not r["reason"].strip():
            no_reason.append(r["pr"])
        sample.append(prs[int(r["pr"])] | {"label": label})
if problems:
    raise SystemExit("Please finish label_sheet.csv first:\n" + "\n".join(problems))

if no_reason:
    print(f"Warning: {len(no_reason)} labels have no written reason")


def describe(g):
    return {"prs": len(g), "with_tests": sum(p["tests"] for p in g),
            "median_hours": round(median(p["hours"] for p in g), 2) if g else None,
            "median_size": median(p["size"] for p in g) if g else None}


def compare(ml, non):
    out = {"ML": describe(ml), "non-ML": describe(non)}
    if ml and non:
        a, b = out["ML"], out["non-ML"]
        out["fisher_p"] = round(fisher_exact(
            [[a["with_tests"], a["prs"] - a["with_tests"]],
             [b["with_tests"], b["prs"] - b["with_tests"]]])[1], 3)
        out["merge_time_p"] = round(mannwhitneyu(
            [p["hours"] for p in ml], [p["hours"] for p in non]).pvalue, 3)
    return out


def group(*labels):
    return [p for p in sample if p["label"] in labels]


eligible = [p for p in prs.values()
            if p["base"] == "master" and any(map(is_code, p["files"]))]
rho = spearmanr([p["size"] for p in eligible], [p["hours"] for p in eligible])
results = {
    "labels": {k: len(group(k)) for k in LABELS.values()},
    "main": compare(group("ML"), group("non-ML")),
    "unclear_as_ML": compare(group("ML", "mixed", "uncertain"), group("non-ML")),
    "unclear_as_nonML": compare(group("ML"), group("non-ML", "mixed", "uncertain")),
    "debatable_switched": compare(
        [p for p in group("ML") if p["pr"] != 1387] + [prs[1197]],
        group("non-ML") + [prs[1387]]),
    "size_vs_merge_time": {"prs": len(eligible), "spearman_rho": round(rho.statistic, 3),
                           "p": round(rho.pvalue, 4)},
}
(HERE / "results.json").write_text(json.dumps(results, indent=2))
print(json.dumps(results, indent=2))

# ---------------------------------------------------------------- figures ----
import matplotlib  # noqa: E402
matplotlib.use("Agg")
import matplotlib.pyplot as plt  # noqa: E402

BLUE, ORANGE = "#257de0", "#f47230"
plt.rcParams.update({"font.size": 11, "axes.spines.top": False,
                     "axes.spines.right": False, "axes.axisbelow": True})


def save(fig, name):
    fig.tight_layout()
    fig.savefig(HERE / name)
    plt.close(fig)


fig, ax = plt.subplots(figsize=(7.2, 3.9), dpi=180)
names = {"main": "Unclear PRs left out", "unclear_as_ML": "Unclear PRs as ML",
         "unclear_as_nonML": "Unclear PRs as non-ML"}
for off, g, color in ((-0.18, "ML", BLUE), (0.18, "non-ML", ORANGE)):
    for i, k in enumerate(names):
        d = results[k][g]
        pct = 100 * d["with_tests"] / d["prs"]
        ax.bar(i + off, pct, width=0.33, color=color, label=g if i == 0 else None)
        ax.text(i + off, pct + 2, f"{d['with_tests']} of {d['prs']}", ha="center")
ax.set_xticks(range(3), names.values())
ax.set_ylim(0, 112)
ax.set_yticks(range(0, 101, 25))
ax.set_ylabel("PRs that also change tests (%)")
ax.grid(axis="y", color="#e6e6e6")
ax.legend(frameon=False, ncol=2, loc="lower center", bbox_to_anchor=(0.5, 1))
save(fig, "fig_tests.png")

fig, ax = plt.subplots(figsize=(7.2, 3.9), dpi=180)
for i, (g, color) in enumerate((("ML", BLUE), ("non-ML", ORANGE))):
    hs = sorted(p["hours"] for p in group(g))
    ax.scatter([i + 0.05 * (j % 5 - 2) for j in range(len(hs))], hs, color=color,
               alpha=0.7, s=45)
    ax.hlines(median(hs), i - 0.25, i + 0.25, color="#191919", lw=2.5)
    ax.text(i + 0.28, median(hs), f"median {median(hs):.1f} h", va="center")
ax.set_xticks([0, 1], ["ML", "non-ML"])
ax.set_xlim(-0.5, 1.8)
ax.set_yscale("log")
ax.yaxis.set_major_formatter(lambda v, _: f"{v:g}")
ax.set_ylabel("Hours from opening to merge")
ax.grid(axis="y", color="#e6e6e6")
save(fig, "fig_merge_time.png")

fig, ax = plt.subplots(figsize=(7.2, 3.9), dpi=180)
ax.scatter([max(p["size"], 1) for p in eligible], [p["hours"] for p in eligible],
           color=BLUE, alpha=0.5, s=28, linewidths=0)
ax.set_xscale("log")
ax.set_yscale("log")
for axis in (ax.xaxis, ax.yaxis):
    axis.set_major_formatter(lambda v, _: f"{v:g}")
ax.set_xlabel("Size: added plus deleted lines")
ax.set_ylabel("Hours from opening to merge")
ax.grid(color="#e6e6e6")
save(fig, "fig_size.png")
