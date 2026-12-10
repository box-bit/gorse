import csv
import json
import random
import subprocess
import sys
from datetime import datetime
from pathlib import Path, PurePosixPath

# Adapt these rules to your repository before collecting the main sample.
# Gorse (gorse-io/gorse): every top-level Go package folder, verified against
# the paths touched by merged PRs in 2025 (base/ was renamed during 2025).
PRODUCTION_ROOTS = (
    "base/",
    "client/",
    "cmd/",
    "common/",
    "config/",
    "dataset/",
    "logics/",
    "master/",
    "model/",
    "protocol/",
    "server/",
    "storage/",
    "worker/",
)
SOURCE_SUFFIXES = {".py", ".pyx", ".go"}


def classify(path):
    p = PurePosixPath(path.lower())
    if p.suffix not in SOURCE_SUFFIXES:
        return "other"
    if (
        set(p.parts[:-1]) & {"test", "tests"}
        or p.name.startswith("test_")
        or p.name.endswith(("_test.py", "_test.go"))
    ):
        return "test"
    if path.lower().startswith(PRODUCTION_ROOTS):
        return "production"
    return "other"


# Usage: python pr_mining.py OWNER/REPO START END [SAMPLE_SIZE] [SEED]
# Draws a seeded simple random sample of SAMPLE_SIZE merged PRs that change
# production code (complete file list, at least one production file).
repo, start, end = sys.argv[1:4]
sample_size = int(sys.argv[4]) if len(sys.argv) > 4 else 25
seed = int(sys.argv[5]) if len(sys.argv) > 5 else 42
out = Path(__file__).resolve().parent
fields = (
    "number,title,body,url,author,mergedBy,createdAt,mergedAt,"
    "additions,deletions,changedFiles,files"
)


def gh(*args):
    return subprocess.check_output(["gh", *args])


# 1. Population: every PR merged in the period (light query, no file lists).
population = json.loads(
    gh(
        "pr", "list", "--repo", repo, "--state", "merged",
        "--search", f"merged:{start}..{end}",
        "--limit", "1000", "--json", "number,author,mergedBy,createdAt,mergedAt",
    )
)
if not population:
    raise SystemExit("No merged PRs returned; check the repository and period.")
population.sort(key=lambda pr: pr["number"])
(out / "population.json").write_text(json.dumps(population, indent=1))

# 2. Seeded random order over the population.
order = [pr["number"] for pr in population]
random.Random(seed).shuffle(order)


def fetch(number):
    pr = json.loads(gh("pr", "view", str(number), "--repo", repo, "--json", fields))
    paths = [f["path"] for f in (pr.get("files") or [])]
    if len(paths) < pr["changedFiles"]:
        # GraphQL caps the file list; fall back to the paginated REST endpoint.
        paths = gh(
            "api", "--paginate", f"repos/{repo}/pulls/{number}/files",
            "--jq", ".[].filename",
        ).decode().split()
    pr["paths"] = paths
    return pr


# 3. Walk the random order, keep production-changing PRs until the sample is full.
labels = {}
labels_file = out / "labels.csv"
if labels_file.exists():
    with labels_file.open(newline="", encoding="utf-8") as f:
        labels = {int(r["pr"]): r for r in csv.DictReader(f)}

draws, sampled, rows = [], [], []
for draw, number in enumerate(order, start=1):
    if len(rows) == sample_size:
        break
    pr = fetch(number)
    paths = pr["paths"]
    complete = len(paths) == pr["changedFiles"]
    production = [p for p in paths if classify(p) == "production"]
    tests = [p for p in paths if classify(p) == "test"]
    if not complete:
        reason = "excluded: incomplete file list"
    elif not production:
        reason = "excluded: no production files"
    else:
        reason = "sampled"
    draws.append({"draw": draw, "pr": number, "title": pr["title"],
                  "url": pr["url"], "result": reason})
    if reason != "sampled":
        continue
    sampled.append(pr)
    hours = datetime.fromisoformat(
        pr["mergedAt"].replace("Z", "+00:00")
    ) - datetime.fromisoformat(pr["createdAt"].replace("Z", "+00:00"))
    rows.append(
        {
            "pr": number,
            "url": pr["url"],
            "title": pr["title"],
            "description": (pr.get("body") or "").replace("\r\n", "\n").strip(),
            "label": labels.get(number, {}).get("label", ""),
            "reason": labels.get(number, {}).get("reason", ""),
            "author": pr["author"]["login"],
            "merged_by": (pr.get("mergedBy") or {}).get("login", ""),
            "merged_at": pr["mergedAt"],
            "integration_hours": hours.total_seconds() / 3600,
            "changed_lines": pr["additions"] + pr["deletions"],
            "production_files": len(production),
            "test_files": len(tests),
            "production_paths": "; ".join(production),
            "test_paths": "; ".join(tests),
        }
    )

(out / "prs.json").write_text(json.dumps(sampled, indent=1))
for name, data in (("draws.csv", draws), ("prs.csv", rows)):
    with (out / name).open("w", newline="", encoding="utf-8") as f:
        writer = csv.DictWriter(f, fieldnames=data[0].keys())
        writer.writeheader()
        writer.writerows(data)

print(f"Population: {len(population)} merged PRs ({start}..{end}), seed {seed}.")
print(f"Drawn: {len(draws)}; sampled (production-changing): {len(rows)}; "
      f"excluded: {len(draws) - len(rows)}.")
if len(rows) < sample_size:
    print(f"WARNING: population exhausted, only {len(rows)} eligible PRs.")
print("Saved population.json, draws.csv, prs.json and prs.csv.")
