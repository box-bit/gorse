# /// script
# requires-python = ">=3.11"
# dependencies = ["pandas", "matplotlib", "scipy"]
# ///
"""Lab 9 (R4) analysis: ML vs non-ML PRs in gorse-io/gorse, 2025.

Run from the repository root:  uv run lab9/analysis.py

Inputs (produced by pr_mining.py):
  prs.csv          25 randomly sampled production-changing PRs, manually labelled
  population.json  all 166 PRs merged in 2025 (author, merger, timestamps)
Outputs (in lab9/):
  results_cochange.csv      test co-change and merge time per label
  results_sensitivity.csv   ML vs non-ML under three treatments of math PRs
  results_merge_by_author.csv  merge time by author group, all 2025 PRs
  fig_cochange.png          Figure: test co-change rate, ML vs non-ML
  fig_merge_by_author.png   Figure: merge time by author group
"""

import json
from pathlib import Path

import matplotlib.pyplot as plt
from matplotlib.ticker import FuncFormatter
import pandas as pd
from scipy.stats import fisher_exact, mannwhitneyu

HERE = Path(__file__).resolve().parent
MAINTAINER = "zhenghaoz"
BOT = "app/copilot-swe-agent"

# Chart palette (validated reference categorical slots 1-2, light mode).
BLUE, ORANGE = "#257de0", "#f47230"
TEXT, TEXT_2, GRID = "#191919", "#666666", "#e6e6e6"

plt.rcParams.update({
    "font.size": 10, "axes.edgecolor": TEXT_2, "axes.labelcolor": TEXT,
    "xtick.color": TEXT_2, "ytick.color": TEXT_2, "axes.spines.top": False,
    "axes.spines.right": False, "axes.grid": True, "grid.color": GRID,
    "grid.linewidth": 0.8, "axes.axisbelow": True,
})


def iqr(s):
    return f"{s.quantile(0.25):.1f}-{s.quantile(0.75):.1f}"


# ---------------------------------------------------------------- sample ----
prs = pd.read_csv(HERE / "prs.csv")
prs["has_tests"] = prs["test_files"] > 0
order = ["ML", "non-ML", "mixed", "uncertain"]

per_label = (
    prs.groupby("label")
    .agg(prs=("pr", "size"), with_tests=("has_tests", "sum"),
         median_hours=("integration_hours", "median"),
         iqr_hours=("integration_hours", iqr),
         median_changed_lines=("changed_lines", "median"))
    .reindex(order)
)
per_label["cochange_pct"] = (100 * per_label.with_tests / per_label.prs).round(1)
per_label["median_hours"] = per_label["median_hours"].round(1)
per_label.to_csv(HERE / "results_cochange.csv")

# Sensitivity: where do the 5 "math support code" (uncertain) PRs belong?
scenarios = {
    "Math PRs excluded": {"uncertain": None},
    "Math PRs as ML": {"uncertain": "ML"},
    "Math PRs as non-ML": {"uncertain": "non-ML"},
}
sens_rows = []
for name, remap in scenarios.items():
    lab = prs["label"].replace(remap)
    rows = {}
    for group in ("ML", "non-ML"):
        g = prs[lab == group]
        rows[group] = (len(g), int(g.has_tests.sum()))
    (n_ml, t_ml), (n_non, t_non) = rows["ML"], rows["non-ML"]
    _, p = fisher_exact([[t_ml, n_ml - t_ml], [t_non, n_non - t_non]])
    sens_rows.append({
        "scenario": name,
        "ML_prs": n_ml, "ML_with_tests": t_ml, "ML_pct": round(100 * t_ml / n_ml, 1),
        "nonML_prs": n_non, "nonML_with_tests": t_non,
        "nonML_pct": round(100 * t_non / n_non, 1),
        "difference_pp": round(100 * (t_ml / n_ml - t_non / n_non), 1),
        "fisher_p": round(p, 3),
    })
sens = pd.DataFrame(sens_rows)
sens.to_csv(HERE / "results_sensitivity.csv", index=False)

ml_h = prs.loc[prs.label == "ML", "integration_hours"]
non_h = prs.loc[prs.label == "non-ML", "integration_hours"]
mw_label = mannwhitneyu(ml_h, non_h, alternative="two-sided")

# ------------------------------------------------------------ population ----
pop = pd.DataFrame(json.loads((HERE / "population.json").read_text()))
pop["author_login"] = pop["author"].map(lambda a: a["login"])
pop["merged_by"] = pop["mergedBy"].map(lambda m: (m or {}).get("login", ""))
pop["hours"] = (
    pd.to_datetime(pop.mergedAt) - pd.to_datetime(pop.createdAt)
).dt.total_seconds() / 3600
pop["author_group"] = pop["author_login"].map(
    lambda a: "Maintainer (self-merged)" if a == MAINTAINER
    else "Copilot agent" if a == BOT else "External contributors"
)
groups = ["Maintainer (self-merged)", "External contributors", "Copilot agent"]
by_author = (
    pop.groupby("author_group")
    .agg(prs=("number", "size"), median_hours=("hours", "median"),
         iqr_hours=("hours", iqr),
         merged_within_1h_pct=("hours", lambda h: round(100 * (h < 1).mean(), 1)),
         merged_by_maintainer=("merged_by", lambda m: int((m == MAINTAINER).sum())))
    .reindex(groups)
)
by_author["median_hours"] = by_author["median_hours"].round(2)
by_author.to_csv(HERE / "results_merge_by_author.csv")
mw_author = mannwhitneyu(
    pop.loc[pop.author_group == groups[0], "hours"],
    pop.loc[pop.author_group == groups[1], "hours"], alternative="two-sided",
)

# --------------------------------------------------------------- figures ----
# Figure: test co-change rate, ML vs non-ML, under each math-PR treatment.
fig, ax = plt.subplots(figsize=(6.4, 3.6), dpi=200)
x = range(len(sens))
w = 0.36
for off, grp, col, color in ((-w / 2, "ML", "ML", BLUE),
                             (w / 2, "non-ML", "nonML", ORANGE)):
    xs = [i + off for i in x]
    ax.bar(xs, sens[f"{col}_pct"], width=w - 0.03, color=color, label=grp)
    for xi, pct, t, n in zip(xs, sens[f"{col}_pct"], sens[f"{col}_with_tests"],
                             sens[f"{col}_prs"]):
        ax.text(xi, pct + 2, f"{t}/{n}", ha="center", va="bottom",
                fontsize=8.5, color=TEXT)
ax.set_xticks(list(x), sens["scenario"])
ax.set_ylim(0, 115)
ax.set_yticks(range(0, 101, 25))
ax.set_ylabel("PRs that also change tests (%)")
ax.set_title("Test co-change rate of ML vs non-ML PRs", loc="left",
             color=TEXT, fontsize=11)
ax.legend(frameon=False, loc="lower right", bbox_to_anchor=(1, 1.0), ncol=2,
          fontsize=9)
ax.grid(axis="x", visible=False)
fig.text(0.01, 0.01, "Random sample of 25 production-changing PRs, gorse-io/gorse, "
         "2025 (seed 42). Labels: n with tests / n PRs.",
         fontsize=7.5, color=TEXT_2)
fig.tight_layout(rect=(0, 0.04, 1, 1))
fig.savefig(HERE / "fig_cochange.png")
plt.close(fig)

# Figure: merge time by author group, all 2025 PRs (log scale, every PR shown).
fig, ax = plt.subplots(figsize=(6.4, 3.6), dpi=200)
floor = 0.01  # hours; plot-only floor so PRs merged in under a minute show
for i, g in enumerate(groups):
    h = pop.loc[pop.author_group == g, "hours"].clip(lower=floor)
    jitter = [(k % 9 - 4) * 0.035 for k in range(len(h))]
    ax.scatter([i + j for j in jitter], h, s=14, color=BLUE, alpha=0.45,
               linewidths=0)
    med = h.median()
    ax.plot([i - 0.25, i + 0.25], [med, med], color=TEXT, linewidth=2)
    ax.text(i + 0.28, med, f"median {med:.1f} h", va="center", fontsize=8.5,
            color=TEXT)
ax.set_yscale("log")
ax.yaxis.set_major_formatter(FuncFormatter(lambda v, _: f"{v:g}"))
ax.set_xticks(range(len(groups)),
              [f"{g.replace(' ', chr(10), 1)}\nn = {by_author.loc[g, 'prs']}" for g in groups])
ax.set_xlim(-0.5, len(groups) - 0.1)
ax.set_ylabel("Hours from opening to merge (log)")
ax.set_title("Merge time of 2025 PRs by author group", loc="left",
             color=TEXT, fontsize=11)
ax.grid(axis="x", visible=False)
fig.text(0.01, 0.01, f"All {len(pop)} PRs merged in 2025 (gorse-io/gorse), every one "
         "merged by the maintainer. Values < 0.01 h drawn at 0.01 h.",
         fontsize=7.5, color=TEXT_2)
fig.tight_layout(rect=(0, 0.05, 1, 1))
fig.savefig(HERE / "fig_merge_by_author.png")
plt.close(fig)

# ---------------------------------------------------------------- report ----
pd.set_option("display.width", 140)
print("== Test co-change and merge time per label (sample, n=25) ==")
print(per_label.to_string(), "\n")
print("== Sensitivity: math PRs ==")
print(sens.to_string(index=False), "\n")
print(f"Merge hours ML vs non-ML (sample): Mann-Whitney U={mw_label.statistic:.1f}, "
      f"p={mw_label.pvalue:.3f}\n")
print(f"== Merge time by author group (population, n={len(pop)}) ==")
print(by_author.to_string(), "\n")
print(f"Maintainer vs external: Mann-Whitney U={mw_author.statistic:.1f}, "
      f"p={mw_author.pvalue:.4f}")
print("Sample authors:", prs["author"].value_counts().to_dict(),
      "| merged by:", prs["merged_by"].value_counts().to_dict())
