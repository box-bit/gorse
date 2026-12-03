# Lab #8 (Müller) - Gorse CTR ranker on Frappe

Generated 2026-12-03T20:35:29Z. Commit `b7c6c8c899c75f5174d63464816b748006d513e0`.

## Data

| | train | test |
|---|---:|---:|
| rows | 202027 | 28860 |
| positive | 67604 | 9536 |
| negative | 134423 | 19324 |
| users | 954 | 811 |
| apps | 4082 | 4054 |

Test rows identical to a training row: 0. Test users not in training: 3, test apps not in training: 0.

User-app pairs in training: 15714 with positive rows, 134423 with negative rows, 0 with both labels. Test positives whose pair is already positive in training (repeat use, other context): 8344; test positives with a new pair: 1192; test negatives whose pair occurs in training: 0.

## Reference points without machine learning

| Ranking | AUC (ties 0.5) | AUC (Gorse convention, ties 0) | AUC repeat positives vs negatives | AUC new-pair positives vs negatives |
|---|---:|---:|---:|---:|
| random scores | 0.5009 | 0.5009 | 0.4998 | 0.5085 |
| pair lookup (used this app before?) | 0.9375 | 0.8750 | 1.0000 | 0.5000 |
| app popularity | 0.9258 | 0.9191 | 0.9493 | 0.7613 |
| pair lookup, then app popularity | 0.9702 | 0.9679 | 1.0000 | 0.7613 |

## Summary (mean over seeds)

| Config | NFactors | Seeds | AUC mean ± sd | AUC min..max | Precision | Recall | Accuracy | Train AUC | AUC repeat pos. | AUC new-pair pos. | Train s |
|---|---:|---:|---|---|---:|---:|---:|---:|---:|---:|---:|
| baseline (Gorse default) | 16 | 5 | 0.9554 ± 0.0009 | 0.9540..0.9562 | 0.9105 | 0.8206 | 0.9141 | 0.9726 | 0.9707 | 0.8482 | 46.2 |
| comparison | 32 | 5 | 0.9592 ± 0.0002 | 0.9589..0.9595 | 0.9160 | 0.8329 | 0.9195 | 0.9775 | 0.9746 | 0.8517 | 68.1 |

## Per run

| Config | NFactors | Seed | AUC (Gorse) | AUC (independent, ties 0.5) | Tie pairs | Precision | Recall | Accuracy | TP | FP | TN | FN | Train AUC | Train s |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| baseline (Gorse default) | 16 | 0 | 0.9540 | 0.9540 | 2 | 0.9074 | 0.8161 | 0.9117 | 7782 | 794 | 18530 | 1754 | 0.9708 | 46.3 |
| baseline (Gorse default) | 16 | 1 | 0.9562 | 0.9562 | 0 | 0.9132 | 0.8231 | 0.9157 | 7849 | 746 | 18578 | 1687 | 0.9736 | 46.0 |
| baseline (Gorse default) | 16 | 2 | 0.9558 | 0.9558 | 0 | 0.9105 | 0.8225 | 0.9146 | 7843 | 771 | 18553 | 1693 | 0.9732 | 46.1 |
| baseline (Gorse default) | 16 | 3 | 0.9554 | 0.9554 | 1 | 0.9103 | 0.8203 | 0.9139 | 7822 | 771 | 18553 | 1714 | 0.9727 | 46.4 |
| baseline (Gorse default) | 16 | 4 | 0.9556 | 0.9556 | 0 | 0.9109 | 0.8211 | 0.9143 | 7830 | 766 | 18558 | 1706 | 0.9726 | 46.2 |
| comparison | 32 | 0 | 0.9591 | 0.9591 | 2 | 0.9156 | 0.8338 | 0.9197 | 7951 | 733 | 18591 | 1585 | 0.9774 | 67.7 |
| comparison | 32 | 1 | 0.9591 | 0.9591 | 4 | 0.9150 | 0.8324 | 0.9191 | 7938 | 737 | 18587 | 1598 | 0.9772 | 67.3 |
| comparison | 32 | 2 | 0.9595 | 0.9595 | 2 | 0.9171 | 0.8331 | 0.9200 | 7944 | 718 | 18606 | 1592 | 0.9779 | 68.1 |
| comparison | 32 | 3 | 0.9589 | 0.9589 | 0 | 0.9155 | 0.8321 | 0.9192 | 7935 | 732 | 18592 | 1601 | 0.9773 | 69.1 |
| comparison | 32 | 4 | 0.9594 | 0.9594 | 0 | 0.9165 | 0.8332 | 0.9198 | 7945 | 724 | 18600 | 1591 | 0.9779 | 68.5 |

Repeat check (baseline, seed 0 trained twice): AUC 0.953963 vs 0.953963, identical = true.
