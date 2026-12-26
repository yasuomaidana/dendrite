## Reasons and follow-ups

The targets were not lowered, and nothing was tuned on the gold set. The one thing chosen on it is each rung's cutoff, and F1 is reported on rows that had no part in that choice.

**The labels are not reviewed (DEN-1112).** They were mined automatically: the gold helper is the first helper a test calls. The hand review of 30 rows that the research brief asks for has not been done, so every number here measures agreement with those automatic labels. The review comes before work on the three missed targets.

**Recall@25 (DEN-1109).** The miss comes from the one large repository: the two small ones have at most 23 helpers, so the vectors return them all. In 74 of the 120 bound rows the step and the gold helper have no word in common. Of the 41 lost rows, 18 have `WriteFile` or `New` as gold: setup that a test's name does not mention. How much of the miss is the labels' fault is unknown, see below.

**P@1 (DEN-1110).** With 41 rows lost before the reranker, 0.658 was the most it could reach. In 27 more rows the gold helper is behind the 10 candidates it reads, and in 42 it is outranked. The generic fixture `project` is the gold of 26 rows and never comes first.

**F1 and the cutoffs (DEN-1111).** The confidence does not tell the two decisions apart: on the local rung a row with a helper is surer than a row without one in 45.6% of the pairs, where chance is 50%. The sweep therefore ends at 0.00, which means reuse every time.

**None of the cutoffs in `thresholds.json` is a production default.** The file says so itself with `"production": false`; `"calibrated": true` there only says that the sweep ran. On the cukereuse pairs the local and degraded cutoffs accept every pair as a duplicate, or nearly so (recall 1.000, precision below 0.49). No code reads the file: `dendrite test plan` uses the strict defaults of `pkg/testintel/bind`, which are 0.80 for the local and gateway rungs and 0.90 for the degraded one. That the gateway sweep also ended at 0.80, on 30 rows, does not confirm that default.

**The degraded rung after DEN-1133.** The rule splitter's checks are no longer searched twice. The rung was measured again on 2026-12-26 with a build before and one after the change, on the same checkouts (573, 3 and 23 helpers). Both gave the same numbers, for binding and for both stages together: Recall@25 0.275, P@1 0.067, MRR@5 0.121, macro F1 0.486, REUSE F1 0.759, and a cutoff of 0.07 (cukereuse precision 0.489, recall 1.000). The cutoff in `thresholds.json` therefore stays. A later correction, for a check whose first letter lowers to one that does not fold back (İ), was measured the same way and gave these numbers again; no gold row or pair has such a letter. This says little about the change itself: only 4 of the 160 gold rows are written as checks, and the cutoff is chosen on the gold steps as they are written, which the splitter does not touch. The tables above are still those of the full run.

**F1 has two readings.** The ticket names one REUSE/CREATE_NEW F1. The report shows the F1 of REUSE alone and the mean of both decisions; both miss the bar, and neither beats always answering REUSE by a useful margin.

## What the gateway numbers rest on

The paid stage stopped at its $0.05 limit, so this is a small sample and not a full measurement:

| Part | Measured | Asked | Full set |
| --- | --- | --- | --- |
| Binding, and the 0.80 cutoff | 30 rows, 22 of them bound | 30 | 160 |
| cukereuse pairs | 30 | 30 | 1,020 |
| Step writing | 25 rows | 30 | 160 |
| Both stages together | 0 rows | 30 | 160 |

Its Recall@25 of 0.273 is 6 of 22 rows and its P@1 of 0.136 is 3 of 22. With so few rows a share is only known to about 20 points either way: enough to see that the targets are far off, not enough to rank the gateway against the other rungs or to trust its cutoff. The cost is an estimate, because the gateway reports none.

## Not measured

**End-to-end cost of MCP authoring against CLI + HAR (DEN-1108).** The execution facade is there, but `k6` is not installed on the development machine, nothing in Dendrite drives the synapse-test endpoint through the gateway yet, and `dendrite test run` does not record a HAR. The CLI path calls no model, so its token cost is zero by design; that is not a measurement.

**`qwen3:4b` as a step writer.** One trivial prompt got no answer in 110 seconds on a busy machine, so it was left out.

## Limits

- The gateway rung is a prototype inside the evaluation: `pkg/testintel/bind` has no gateway rung yet (DEN-1106).
- With default settings the sidecar has no reranker, so `dendrite test plan` runs on the degraded rung (DEN-1107). The local rung here turns the reranker on.
- **Timings are from a busy machine.** Other work ran throughout. The final run started when the load average fell below 8 and ended with 36 to 56 on 8 cores; most of the local binding was timed in an earlier run that ended at a load of 157. Read the latencies as what was seen, not as a benchmark.
- The local step writers measured 60 of the 160 rows, spread over all languages and repositories. All 60 answers were valid for both models, which puts the true validity above 95% with 95% confidence. Valid means that the answer follows the schema, not that the steps are right.
