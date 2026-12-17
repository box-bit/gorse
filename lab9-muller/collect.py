"""Lab 9, individual study: pull requests of gorse-io/gorse merged January-November 2026.

2024 was checked first (46 merged PRs). It had almost no ML PRs, so the period
was changed before any labelling. PRs into release branches are left out, because
they repeat changes that are also merged into master.

Run from the repository root:  python3 lab9-muller/collect.py
Uses only the public GitHub REST API (read only).

Outputs (in lab9-muller/):
  prs_2026.json    all merged PRs of the period with their file lists
  draws.csv        random order (fixed seed) and why each PR was kept or not
  label_sheet.csv  25 sampled PRs to label by hand. Never overwritten.
  reading.md       description and changed code files of the 25 PRs

The sheet and reading.md have no separate merge time, size or test columns, so
the labels are chosen without looking at the results.
"""
import csv
import json
import random
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HERE = Path(__file__).resolve().parent
API = "https://api.github.com"
REPO = "gorse-io/gorse"
START, END, SEED, SIZE = "2026-01-01", "2026-11-30", 2026, 25
CODE = (".go", ".c", ".s")
GENERATED = (".pb.go", "_string.go")


def get(path):
    req = urllib.request.Request(API + path, headers={"User-Agent": "pr-study"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.load(r)


def pages(path, key=None):
    out, page = [], 1
    while True:
        data = get(f"{path}{'&' if '?' in path else '?'}per_page=100&page={page}")
        items = data[key] if key else data
        out += items
        if len(items) < 100:
            return out
        page += 1


def kind(path):
    p = path.lower()
    if p.endswith("_test.go"):
        return "test"
    if p.endswith(CODE) and not p.endswith(GENERATED):
        return "code"
    return "other"


def load(number):
    pr = get(f"/repos/{REPO}/pulls/{number}")
    files = [f["filename"] for f in pages(f"/repos/{REPO}/pulls/{number}/files")]
    assert len(files) == pr["changed_files"], f"incomplete file list: {number}"
    return {
        "pr": number, "title": pr["title"], "url": pr["html_url"],
        "body": (pr["body"] or "").replace("\r\n", "\n").strip(),
        "base": pr["base"]["ref"], "author": pr["user"]["login"],
        "merged_by": (pr["merged_by"] or {}).get("login", ""),
        "created_at": pr["created_at"], "merged_at": pr["merged_at"],
        "additions": pr["additions"], "deletions": pr["deletions"],
        "files": files,
    }


def write(name, rows):
    with (HERE / name).open("w", newline="", encoding="utf-8") as f:
        w = csv.DictWriter(f, fieldnames=rows[0].keys())
        w.writeheader()
        w.writerows(rows)


query = f"repo:{REPO}+is:pr+is:merged+merged:{START}..{END}"
numbers = sorted(i["number"] for i in pages(f"/search/issues?q={query}", "items"))
with ThreadPoolExecutor(4) as pool:
    prs = list(pool.map(load, numbers))
(HERE / "prs_2026.json").write_text(json.dumps(prs, indent=1), encoding="utf-8")

order = prs[:]
random.Random(SEED).shuffle(order)
draws, sample = [], []
for i, pr in enumerate(order, 1):
    code = [f for f in pr["files"] if kind(f) == "code"]
    if pr["base"] != "master":
        result = "left out: not merged into master"
    elif not code:
        result = "left out: no program code changed"
    elif len(sample) == SIZE:
        result = "not needed: sample is full"
    else:
        result = "sampled"
        sample.append(pr)
    draws.append({"draw": i, "pr": pr["pr"], "title": pr["title"], "result": result})
write("draws.csv", draws)

sample.sort(key=lambda p: p["pr"])
md = ["# The 25 pull requests to label", ""]
for pr in sample:
    md += [f"## {pr['pr']}: {pr['title']}", "", pr["url"], "",
           pr["body"] or "(no description)", "", "Changed code files:", ""]
    md += [f"- {f}" for f in pr["files"] if kind(f) == "code"] + [""]
(HERE / "reading.md").write_text("\n".join(md), encoding="utf-8")
sheet = HERE / "label_sheet.csv"
if sheet.exists():
    print("label_sheet.csv exists, not changed")
else:
    write(sheet.name, [{"pr": p["pr"], "title": p["title"], "url": p["url"],
                        "label": "", "reason": ""} for p in sample])

print(f"{len(prs)} merged PRs, {len(sample)} sampled, "
      f"{sum(d['result'].startswith('left') for d in draws)} left out")
