## Lab 8 - Gorse recommendation quality (MovieLens 100K)

- Source revision: `124ced52a267081357cdf9fb158436b364992baf` (modified: false), go1.26.11, linux/amd64, 4 CPUs
- Data: `u.data` md5 `6e47046882bad158b0efbb84cd5cb987`; 100000 ratings, 55375 liked (>= 4 stars); 943 users, 1682 movies
- Split: 54433 training likes, 942 held-out likes (latest per user); 942 users evaluated, 1 without any like excluded
- Candidates per user: 1 held-out + 100 sampled negatives (91435 never rated, 2765 rated below 4 stars in total)
- Random ranking would score NDCG@10 = 0.0450, Recall@10 = 0.0990

| Model | Runs | NDCG@10 mean ± sd [min, max] | Recall@10 mean ± sd | Mean fit time (s, 1 thread) |
|---|---:|---|---|---:|
| Popularity | 1 | 0.2470 ± 0.0000 [0.2470, 0.2470] | 0.4427 ± 0.0000 | 0.0 |
| BPR | 5 | 0.3825 ± 0.0055 [0.3756, 0.3895] | 0.6641 ± 0.0108 | 1.0 |
| ALS | 5 | 0.2910 ± 0.0100 [0.2752, 0.2993] | 0.5677 ± 0.0047 | 0.6 |

### Per run (cf.Evaluate; recomputed from rank must match)

| Model | Seed | NDCG@10 | Recall@10 | Precision@10 | Hits | Median rank /101 | Recomputed NDCG | Fit s |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Popularity | -1 | 0.2470 | 0.4427 | 0.0443 | 417/942 | 13 | 0.2470 | 0.0 |
| BPR | 0 | 0.3895 | 0.6688 | 0.0669 | 630/942 | 6 | 0.3895 | 1.1 |
| BPR | 1 | 0.3840 | 0.6783 | 0.0678 | 639/942 | 6 | 0.3840 | 1.0 |
| BPR | 2 | 0.3756 | 0.6518 | 0.0652 | 614/942 | 6 | 0.3756 | 1.0 |
| BPR | 3 | 0.3785 | 0.6667 | 0.0667 | 628/942 | 6 | 0.3785 | 1.1 |
| BPR | 4 | 0.3850 | 0.6550 | 0.0655 | 617/942 | 6 | 0.3850 | 1.0 |
| ALS | 0 | 0.2993 | 0.5722 | 0.0572 | 539/942 | 8 | 0.2993 | 0.6 |
| ALS | 1 | 0.2985 | 0.5711 | 0.0571 | 538/942 | 8 | 0.2985 | 0.6 |
| ALS | 2 | 0.2942 | 0.5658 | 0.0566 | 533/942 | 9 | 0.2942 | 0.6 |
| ALS | 3 | 0.2877 | 0.5690 | 0.0569 | 536/942 | 9 | 0.2877 | 0.6 |
| ALS | 4 | 0.2752 | 0.5605 | 0.0561 | 528/942 | 9 | 0.2752 | 0.6 |

### BPR vs ALS on the same users (hit = held-out movie in top 10)

| Seed | Both hit | Only BPR | Only ALS | Neither | McNemar exact p |
|---:|---:|---:|---:|---:|---:|
| 0 | 481 | 149 | 58 | 254 | 2.03e-10 |
| 1 | 477 | 162 | 61 | 242 | 9.42e-12 |
| 2 | 471 | 143 | 62 | 266 | 1.51e-08 |
| 3 | 474 | 154 | 62 | 252 | 3.23e-10 |
| 4 | 465 | 152 | 63 | 262 | 1.14e-09 |

### Recall@10 by popularity of the held-out movie (mean over seeds)

| Group | Users | Popularity | BPR | ALS |
|---|---:|---:|---:|---:|
| least popular third (held-out movie liked by 0-41 training users) | 316 | 0.0000 | 0.3899 | 0.2778 |
| middle third (42-125) | 319 | 0.3448 | 0.7223 | 0.6433 |
| most popular third (126-495) | 307 | 1.0000 | 0.8860 | 0.7876 |
