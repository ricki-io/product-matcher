# Match quality benchmark

## Shared barcode across different garments and wearers

Compared with `5703969` on the same full catalogue, across all eight public stores, with five suggestions allowed per query.

| Check | Before | After |
|---|---|---|
| Men's T-shirt query that exposed the collision | Women's leggings first, T-shirt second | Leggings excluded, T-shirt first |
| 24 development queries, confirmed connections | 7 of 7 | 7 of 7 |
| Same queries, confirmed suggestions among decided pairs | 5 of 19 (26.3%) | 5 of 19 (26.3%) |
| 12 designated counterparts | 8 connected, 4 suggested in the top five | 8 connected, 4 suggested in the top five |
| 24 manufacturer-reference targets | 22 in the top five, 15 first | 22 in the top five, 15 first |

On 502 additional private titles, both versions returned the same 142 connections. One top-five list changed among 1,018 suggestions. For a women's leggings query, a tank top replaced a T-shirt. Both were the wrong garment. The demonstrated improvement is the original barcode collision.

For the 502-query comparison, exclude the motivating title and the private titles in all three label files. Order private identities by SHA-256 of `barcode-conflict-v1/{store_id}/{code}/{subcode}` and take the first 502 distinct titles. Compare the ordered public identities for each query. The 502-query sample has no exhaustive labels.

## Footwear suggestion benchmark

Both binaries used the same full import of the supplied CSVs, all eight public stores, the same review labels and a global limit of five. The baseline was commit `9e18aac`. The revised matcher excludes a text-only footwear suggestion when the public category and model suffix both identify a wearer that conflicts with the private title.

| Measure on 24 development queries | Baseline | With footwear check |
|---|---:|---:|
| Confirmed automatic connections | 7 | 7 |
| Confirmed / wrong suggestions | 5 / 18 | 5 / 14 |
| Uncertain / unjudged suggestions | 13 / 4 | 13 / 7 |
| Precision among decided suggestions | 5/23 (21.7%) | 5/19 (26.3%) |
| Products with a confirmed suggestion in the top five | 4/24 | 4/24 |

All four removed suggestions belonged to the query that motivated the rule. They were men's shoes ranked ahead of a women's offer in the requested size. That offer moved from fifth to first. Its colourway remains uncertain. Three previously unjudged offers entered the results. Both versions returned all 12 confirmed pairs in the reviewed pool. In the separate manufacturer-reference replay, both placed 22/24 designated offers in the top five and 15/24 first. In the counterpart audit, both connected eight designated pairs and suggested the other four in the top five.

A separate comparison used 502 private codes outside the three label files and the previous 502-query branch comparison. Eligible codes were ordered by SHA-256 of `footwear-audit-v1/` followed by the code. Three top-five lists changed. Five offers with the conflicting wearer were displaced, all from one public store. Five replacements took their places. At least two of those replacements had a different size from the private listing. Both versions returned the same 174 connections and 1,213 suggestions in total. The sample has no exhaustive labels. It confirms the specific wearer exclusions but cannot establish a gain in exact-variant precision.

### Replaying the benchmark

After importing the full supplied catalogue, run the following from the repository root with Python 3 and Go installed. It needs the label file `benchmark/reviewed.csv`, which quotes product names from the supplied catalogue and is therefore not in the repository.

```sh
python3 benchmark/evaluate.py
```

The script builds the CLI and runs 24 fixed private products against all eight public stores, with five suggestions allowed across stores. Use `--matcher /path/to/binary` to score another revision against the same labels.

## Historical development results

The table below ends at commit `35a1118`, before the rule for products without a size. Earlier columns identify development revisions by the rule they introduced.

| Measure | Baseline | Before the reused-barcode model check | Before the size veto | Title-size veto | `35a1118` |
|---|---:|---:|---:|---:|---:|
| Confirmed / wrong / uncertain automatic connections | 9 / 0 / 0 | 9 / 0 / 0 | 7 / 0 / 0 | 7 / 0 / 0 | 7 / 0 / 0 |
| Confirmed / wrong / uncertain suggestions | 3 / 84 / 15 | 3 / 26 / 13 | 5 / 25 / 13 | 5 / 21 / 13 | 5 / 18 / 13 |
| Suggestion precision among decided pairs | 3/87 (3.4%) | 3/29 (10.3%) | 5/30 (16.7%) | 5/26 (19.2%) | 5/23 (21.7%) |
| Products with a confirmed suggestion in the top five | 3/24 | 3/24 | 4/24 | 4/24 | 4/24 |
| Products receiving no suggestions | 2/24 | 11/24 | 11/24 | 11/24 | 11/24 |

The `35a1118` run also returned four unjudged suggestions (40 suggestions in total). The decided-pair percentage excludes these four and the 13 uncertain pairs. All five runs returned the 12 confirmed pairs in the reviewed pool. The reused-barcode check moved two confirmed listings into review because only the public titles specified the model version. More evidence is needed to estimate connection precision across stores or measure catalogue-wide recall.

### Why four suggestions were removed

I grouped each of the 25 wrong suggestions from the "Before the size veto" run by one primary mismatch. Eleven had a different size, five a different colour, five a different wearer or age group, and four a different garment, model or edition. All 25 qualified through brand and title. None ranked above a confirmed suggestion for the same query. The separately labelled reference targets below provide a separate check on the effect of tightening text eligibility.

When a public subtitle is empty, the matcher now checks a size written in a separate final title field, such as `(41 EU)` or `, XS`. A conflicting size in the private listing's size system excludes a text suggestion. Bare numbers can be model versions, and a list of sizes does not describe one variant. This rule leaves those cases unresolved.

The colour, model and source-attribute changes preserved all returned identities on these 24 queries. The final-title-size rule removed four wrong suggestions, two at rank one. All five confirmed suggestions kept their ranks, all seven confirmed connections survived, and no new pair entered the top five. The review queue fell from 43 to 39 pairs, with 11 products receiving no suggestions in each run. These figures describe the development set used to select the rule. They do not measure its performance on unseen products.

**How the labels were made.** An initial review of 61 pairs guided the earlier changes. For the original benchmark, active private listings in import order were shuffled with Python seed `329017`. The first 24 distinct titles were taken after excluding titles from the earlier review, the 502-product sample and the queries used in development examples. The matching rules at that stage were fixed before scoring this set. The review pooled and shuffled the candidate pairs from both revisions, then hid each pair’s rank and matching decision. The labels are provisional judgments based on the supplied catalogue. The 120 pair verdicts cite the deciding evidence or the unresolved detail. Two queries produced no results in either version and remain in the denominator. The employer supplied no answer key.

Future runs report a newly surfaced pair as *unjudged*. Add a verdict before treating a change in precision as an improvement. The top-five hit rate includes every sampled product, even when a corresponding public offer could not be established.

### Recovering a known variant by manufacturer reference

Some private references start with the manufacturer's part number and append local colour and size codes. The matcher gives an already eligible text suggestion priority when the complete public MPN matches that prefix, the supplied brands agree and both listings confirm the size. Barcode-backed suggestions keep priority. A reference can never create an automatic connection.

A targeted check against all eight stores used one private variant per distinct brand and MPN from the source scan (33 groups, shuffled with seed 741). All 33 designated public offers came from one public store. Of these, 24 had enough model, size and colour evidence for a same-variant judgment. Nine remained uncertain. Among the 24 confirmed offers, **17 reached the top five before and 22 after**. **Seven ranked first before and 15 after**. This measures retrieval of the designated offer. The sample was selected for reference overlap and does not estimate overall precision. The separate 24-product benchmark above produced the same counts with either ranking.

Replaying the current matcher with the reserved model anchor and pipe-delimited size also placed 22 of 24 confirmed reference targets in the first five and 15 first.

To replay the targeted check with the local label file and the full catalogue:

```sh
python3 benchmark/evaluate.py --reviews benchmark/reference-targets.csv --targets-only
```

### Independent search for missed counterparts

Rules were frozen before selecting 12 fresh private products. The search used brands outside the two earlier labelled samples and excluded titles in the 502-product coverage sample and known development examples. Eligible private codes were ordered by SHA-256 of `counterpart-1205/` followed by the code. Four products had an explicit barcode shared with a public listing, with a different public store selected each time. Four came from a catalogue-wide model-name search without requiring a barcode. Four had a public listing without a valid barcode whose brand, size and model phrase agreed. Each group covered four distinct brands.

The review used catalogue fields, including other stores’ explicit barcodes, model versions, colourways, intended wearers and neighbouring sizes. Searches spanned all eight public stores. The local label file records both composite identities and the deciding evidence. The 12 confirmed pairs were designated before running the matcher. Seven private products had at least one confirmed counterpart across five public stores. Five remained unresolved. These are provisional catalogue judgments. The sample favours searchable products and establishes neither exhaustive recall nor a population precision estimate.

| Stage reached by each designated pair | Original audit (title-size veto revision) | Footwear replay |
|---|---:|---:|
| Never retrieved | 1 | 0 |
| Compared and excluded | 0 | 0 |
| Suggested below rank five | 0 | 0 |
| Suggested in the top five | 4 | 4 |
| Automatically connected | 7 | 8 |

Two confirmed offers for one product had no valid public barcode. One ranked first. In the other store, the three rarest query words described the product type and colours. The target's indexed title and brand contained none of those words. The shared model word ranked fourth by rarity, outside the three retrieval anchors. This miss occurred before scoring. Reserving one of the three anchors for a model word retrieved the offer at rank seven. Reading the numeric size in its pipe-delimited subtitle for text comparisons moved it to rank one. The other confirmed suggestion for that private product ranked second. This case informed both changes, so the current replay measures a regression case; validation on new product families remains open.

To print the stage, rank or exclusion reason for every confirmed pair, replay the frozen local labels against the full import:

```sh
python3 benchmark/evaluate.py --reviews benchmark/independent-targets.csv --trace-targets
```

The trace runs the ordinary CLI with explanations and unlimited suggestions, so it can distinguish a comparison failure from a candidate that fell below the usual global limit of five. SHA-256 of the private label file is `fc4f069035e135261216bfa0112ed327b741c120f23113e9f29b2e125738e53d`.

## Observations on the supplied data

The full import read 1,717,072 public rows from eight stores and 52,267 private rows from one. It skipped 2,164 inactive public rows, 75 inactive private rows and 20,564 repeated public identities.

The full import with structured brand and colour attributes took 92 seconds locally and produced a 1.39 GB database. An earlier revision took 58 seconds and peaked at 1.4 GB of memory on an Apple M-series laptop.

In an earlier, unlabelled coverage check, the first imported private listing and every 104th listing thereafter were matched against all eight public stores, with a global limit of five. Both revisions compared 340,212 pairs across the same 502 products. The revised run took 76 seconds locally, including CLI startup for each query.

| Measure on 502 products | Baseline | Revised |
|---|---:|---:|
| Products with an automatic connection | 101 | 99 |
| Automatic connections | 182 | 164 |
| Products with at least one suggestion | 481 | 308 |
| Suggestions qualifying before the cap | 20,943 | 4,857 |
| Suggestions returned | 2,246 | 1,102 |
| Products with neither a connection nor a suggestion | 20 | 184 |

The stricter rules roughly halved the review queue. These 502 products have no exhaustive labels. The 164 additional empty results could include missed offers. Finding counterparts independently for a sample of those products would measure that cost.
