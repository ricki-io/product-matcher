# Product matching design

A price comparison is useful only when both offers refer to the same purchasable variant. The private catalogue supplies the reference. A public store can copy one barcode across every size or attach a valid barcode to the wrong product. This makes the evidence needed for a connection stricter than the evidence needed to put a candidate in front of a reviewer.

## Listing and match identity

A listing has a composite identity `(StoreID, Code, SubCode)` within its private or public environment. All three are strings. An empty subcode and leading zeros are meaningful, and a seller code is scoped to its store. A match links two such identities, so offers for different sizes, or offers from different stores, stay distinct.

The prototype streams active records into SQLite, keeping the first active row per identity. It stores title, subtitle, category tags, raw brand and colour values, barcode keys and values, applicable model reference, and public details used in review. Public brand and title words have a token index. Each store records whether a row limit truncated the import. The CLI emits both identities, method, reasons, evidence, creation time, source, and available public listing details including URL and update time. Re-running a match recomputes it from the imported snapshot.

### Identifier keys

Every barcode-like attribute is stored with its original key and raw value. A value counts as a barcode only if it is a valid GTIN (8, 12, 13 or 14 digits with a correct check digit), and it is compared in 14-digit form. The key decides how far the value is trusted.

| Attribute key | Treatment in the prototype | Reason |
|---|---|---|
| `EAN`, `EAN_` | **Explicit.** Can support a connection. | The source states it as the product's barcode. `EAN_` is the alternate spelling of the same field. |
| `UPC` | **Explicit.** A 12-digit UPC equals its 13-digit EAN form after padding. The record keeps the `UPC` key. | An alias of the same identifier. |
| `GOOGLE_EAN`, `SEARCH_BOX_EAN` | **Inferred.** A suggestion at most. | The brief describes these as promoted to EAN. The prototype ranks them below a barcode the store supplied, because the value comes from a secondary lookup and one wrong lookup would become a false connection. |
| `EAN_DEDUCTED` | **Inferred.** | Deduced for the public product and possibly wrong. |
| `EAN_FROM_REF` | **Inferred**, and it demotes the barcode it produced: the one whose digits open the reference, or every barcode on the listing when none can be tied to it. | It marks a derivation from the seller reference, not a second confirmation. |
| `EAN-FROM-HTML` | **Inferred**, and used only when the raw value is already a valid GTIN. | The prototype does not decode this key. An encoded value is stored raw and takes no part in matching. |
| `EAN_INVALID` | **Diagnostic.** Never matches. A valid GTIN listed here is also discarded under the listing's other barcode keys. | The pipeline has already rejected it. |
| `REF` (private), `MPN` (public) | One normalised model reference per listing, or none when a listing supplies several that disagree. It can raise an eligible text suggestion in the ranking. It never creates a match. | A reference is unique only within a seller or brand. |
| `ASIN`, `MPN_NORMALIZED`, `REF_NORMALIZED`, public `REF`, private `MPN` | Not imported. | `ASIN` is meaningful only among Amazon listings. The normalised variants repeat a reference the prototype already normalises itself. |
| `#brand#`, `#color#` | Every distinct spelling is kept. | Brand corroborates a barcode. Colour separates variants. |
| `#model#`, `#tag#`, `#year#`, `#format#`, `#condition#`, `#product_location#`, `#parent_code#` | Not imported. | Outside the features the exercise asked for. `#condition#` is the costly omission: a used or refurbished offer can connect to a new product. |

A value that appears under both an explicit and an inferred key stays inferred, because inferred values get copied into `EAN`. Two listings whose explicit barcodes are disjoint are excluded, whatever else agrees. Commercial fields (price, currency, URL) are carried to the reviewer and have no vote. `Active` filters rows at import, and `uDate` is reported as the listing's source update time.

### Connections and suggestions

The CLI emits one record per match. A connection and a suggestion have the same shape and differ in `decision`.

| Field | Content |
|---|---|
| `private` | `store_id`, `code`, `subcode` of the private listing. |
| `public` | `store_id`, `code`, `subcode` of the public listing, with its title, subtitle, brand, source attributes, raw barcodes with their keys, URL, price, currency and `source_updated_at`. Together with `private` this is the six-part match identity. |
| `decision` | `connection` or `suggestion`. With `--explain`, excluded pairs are listed as `excluded`. |
| `method` | `explicit_barcode`, `explicit_barcode_size_differs`, `inferred_barcode` or `brand_and_title`. |
| `reasons`, `evidence` | The sentences a reviewer reads and the structured values behind them: shared GTIN, its provenance and keys, barcode group, size, brand, colour and pack outcomes, shared title words. |
| `source`, `created_at` | What produced the match (`product-matcher`) and when. |

The prototype stores none of this, and it takes the followed stores from `--public-stores`. A service would resolve them from the customer's account. The lifecycle below is the design for that service and is not implemented.

| State | Entered when | Effect |
|---|---|---|
| Suggestion, open | The matcher finds a plausible pair below the connection rule. | Shown to a reviewer, within the suggestion limit. |
| Suggestion, accepted | A reviewer confirms it. | A connection is created with origin `manual`. |
| Suggestion, rejected | A reviewer declines it. | The six-part identity is suppressed until its evidence changes. |
| Suggestion, expired | A title, subtitle, identifier, brand or colour changes on either listing, or either becomes inactive. | The pair is evaluated again and may return as a new suggestion. |
| Connection, active | Created manually, by a deterministic rule, or by the matcher (origin `manual`, `rule` or `automatic`). | Feeds price comparison. |
| Connection, under review | The evidence behind an `automatic` connection no longer holds, for example the barcode changed or its group is no longer unique. | Withheld from reporting until re-evaluated. A `manual` connection is flagged and kept. |

Each stored record would carry the six-part identity as its key, the state, the origin, an evidence version, and the creation, update and decision timestamps with the reviewer. The evidence version makes a rejection hold only while the evidence is unchanged.

## Retrieving candidates

For each requested public store, the matcher takes the union of two indexed searches and compares each candidate once.

| Search | Procedure | Trade-off |
|---|---|---|
| Barcode | For each valid private GTIN, fetch up to 1,000 listings carrying it in that store. Summarise their recognised sizes and count unknowns. | Reaching 1,000 marks that group incomplete, even at exactly 1,000. A truncated group or partially imported store cannot justify an automatic connection through that barcode. |
| Text | Select up to three private brand/title tokens found on 1–2,000 listings in the store. Start with the rarest; if none looks like a model word, replace the last with the rarest eligible model word. Retrieve offers containing any of them, rank by shared token count, break ties by public identity, and compare the first 100. | An offer must contain a selected word. A store using another name for the model can still be missed. |

After comparison, all connections are returned. Suggestions are ranked once across the selected stores, then capped at the requested limit, normally five. This lets two strong candidates from one store outrank weaker candidates from another.

## Deciding whether a pair matches

The pure `Compare` function takes the two listings and store evidence. A valid barcode has 8, 12, 13 or 14 digits and passes its check digit. The matcher compares it in 14-digit form and preserves the raw values for explanation. Explicit EAN/UPC and inferred identifiers retain their source keys. A value copied from an inferred key to an explicit one remains inferred. An invalid marker disqualifies that value. Disjoint explicit barcode sets exclude the pair.

| Outcome | Evidence |
|---|---|
| Connection | The pair shares an explicit barcode, with a single explicit GTIN per listing, compatible supplied brands, confirmed size, shared title evidence and no recognised variant contradiction. When both titles name models, offers with a unique barcode must share a model-like word. Reused barcodes require every group member to state the same recognised size and the titles to corroborate the model more strictly. A product that names no specific size on either side (an empty or one-size subtitle and no size at the end of the title) connects without a confirmed size. Its barcode must then sit on a single listing of a fully imported store, and the titles must share a word that is not a generic type, colour, audience or descriptive word. |
| Barcode suggestion | A shared inferred code, incomplete group, uncertain model or other missing corroboration can justify review. A size conflict survives only for a unique explicit barcode in a complete group with matching supplied brands and a shared title word. |
| Text suggestion | Compatible brand evidence, at least two shared title words, and a distinctive shared model word are required. If size is unconfirmed, all private model words must occur in the public title. A recognised variant contradiction excludes the pair. |
| Exclusion | If the titles clearly disagree on both product type and intended wearer, the pair is excluded even with a shared barcode. The explanation retains the barcode and both conflicts. A shared barcode without supporting brand or title evidence, contradictory explicit GTINs, or insufficient text evidence can also end the comparison. |

**Variants.** Subtitle parsing handles common apparel sizes, fractional shoe sizes and explicit size systems. Missing size remains unknown. With an empty public subtitle, an unambiguous size in a separate final title field can veto a text suggestion. For text suggestions, a public subtitle of the form `| shade | 40.5 |` can supply a comparable EU size when the private listing has one. This interpretation can rank or exclude text suggestions. Barcode decisions use the existing subtitle evidence. Conflicting model numbers, product types and intended wearers can also block a connection.

For text-only footwear suggestions, a final standalone `M` or `W` can indicate the wearer when the public footwear category corroborates it. The matcher excludes the offer if the private title explicitly names the opposite wearer. Unisex wording, ambiguous categories and explicit size or width labels disable this check.

**Pack quantities.** The matcher checks titles and subtitles for explicit sale counts such as “single pair”, “pack of 3 pairs” and “lot de 3 paires”. A conflict in comparable units blocks an automatic connection and excludes a text-only suggestion. The review evidence records both counts and the unit. Missing counts, alternate pack sizes and incomparable units supply no pack veto.

**Brand and colour.** Distinct `#brand#` and `#color#` entries survive import in stable order. When a listing supplies several brand spellings, the matcher checks their compatibility within and across listings. For example, a shared short brand cannot confirm a connection if the longer brand names disagree. Disjoint recognised colour attributes can establish a conflict even when titles omit them. An apparel size such as `L/XL` preserves colour evidence elsewhere in the listing. Unknown shades and incomplete multicolour descriptions often leave the comparison unresolved.

**Language coverage.** The title vocabulary covers common French and English words, with partial Italian coverage for colours. The matcher applies all dictionaries to every listing so a French title and an Italian colour attribute can contribute together. A store's country alone cannot establish the language of either field. Unrecognised words can hide variant conflicts or be mistaken for model names.

To extend the vocabulary, add a language JSON file under `internal/matcher/vocabulary/` and rebuild the CLI. Reuse an existing class name for translations of the same concept. Each alias is a single word, and aliases that fold to the same spelling must agree within a category. Re-import the catalogue if you change the stopwords used to build the search index. Size formats and pack expressions have separate parsing rules. [French dictionary](internal/matcher/vocabulary/fr.json)

**Ranking.** Barcode strength comes first. Among eligible text suggestions, a public MPN matching the start of the private REF gains priority under the same supplied brand and a confirmed size. With equal size, brand and title evidence, a suggestion ranks higher if both listings declare the same complete set of recognised colour families. For example, `rouge et blanc` and `bianco e rosso` agree. The result records those families in `matched_colour_families`. Category overlap and public identity break remaining ties. Price and stock serve the eventual comparison and have no vote in identity.

## Operating at catalogue scale

The prototype is one SQLite file queried for one private product at a time. The supplied sample of 1.7 million public rows imported in 92 seconds into 1.39 GB. The same layout for the 547 million active public listings would be about 320 times larger: roughly 440 GB in one file and eight hours to load at the same rate. Storage and retrieval have to change. The pairwise `Compare` function does no I/O and can run unchanged inside any worker.

**Workload.** 32.4 million private products with a mean of 13 rivals give about 420 million (private product, rival store) lookups for one full pass, and the brief counts 775 million connections still missing beside 53 million existing ones. On the sample the prototype compared about 85 candidate pairs per lookup (340,212 pairs for 502 products in eight stores, in 76 seconds including CLI start-up). At that rate a full pass is about 36 billion comparisons, in the order of 2,200 hours for one such process. That is a batch job for a cluster. Day-to-day work has to be incremental. These are extrapolations from one small sample.

| Concern | Prototype | At the brief's volumes |
|---|---|---|
| Listings and identifiers | SQLite tables | Parquet files on object storage, partitioned by store, as the batch source. PostgreSQL hash-partitioned by store for point reads by `(StoreID, Code, SubCode)`. |
| Barcode candidates | Index on GTIN. The barcode group is counted per query and capped at 1,000 listings. | A Spark job joins private and public identifiers on `(rival store, GTIN-14)`. A preceding group-by on `(store, GTIN)` writes each group's listing count and size summary, so the uniqueness check becomes a lookup. |
| Text candidates | Token table. Up to three rare words select at most 100 listings per store. | An OpenSearch index of the public listings, routed by store so a query reads one shard, with BM25 scoring in place of the rare-word heuristic. Multilingual embeddings with an approximate nearest-neighbour index would follow, for titles that share no words across languages. |
| Change handling | Re-import everything | Kafka topics carry listing changes from the crawler and import pipeline, keyed by store. Go workers consume them and call `Compare`. |
| Matches | JSON on standard output | PostgreSQL partitioned by private store, keyed by the six-part match identity. The table holds the 53 million connections plus at most 10 suggestions for each of 32.4 million private products, so no more than about 324 million suggestion rows. |
| Suggestion limit | One in-memory sort | Each rival store returns its best few. A merge across the customer's rivals, up to 225, keeps the global top 5 to 10. |

**Exact matches first.** The barcode join is a single distributed hash join and needs no text search. Text retrieval then runs only for the (product, rival store) pairs that still lack a connection. The brief counts 775 million of them today. Those pairs are processed by private store and rival, so one worker loads one rival's indexes at a time.

**Incremental work.** A content hash over the fields that matter for identity (title, subtitle, identifiers, brand, colour) decides whether a changed listing needs matching again. A public change re-evaluates the private products that share its GTIN or already link to it. A change inside a barcode group re-evaluates every member, because a newly reused barcode can invalidate a connection. Price and stock updates flow through existing connections without matching.

**Skew.** The median public store has 12,000 listings and the largest 17.5 million. Missing connections per rival average 18,659 and reach 1.19 million. Work is therefore sized by pair count: a large (private store, rival) pair is split into chunks, the largest stores get dedicated index shards, and the Spark join uses adaptive skew handling for barcodes that one store reuses heavily. The prototype's rule that a word on more than 2,000 listings is common must become a share of the store's listings, since 2,000 is a sixth of the median store and a negligible part of the largest.

**Inactive listings.** The 1.18 billion total includes inactive listings. They leave the indexes and keep their match history, so a listing that returns can be re-evaluated against its earlier decisions.

## Validation and next steps

The synthetic fixtures exercise the complete import and match path. The private evaluation records connection quality, the burden on the reviewer and the stage at which a known counterpart was lost. Seven confirmed connections on the development sample are too few to establish operational precision. One previously missed offer exposed a retrieval limit. Replaying that case after changing the anchors and subtitle interpretation now places it first. [Benchmark method and results](BENCHMARK.md)

The rule that connects products without a size was added after these measurements and has only synthetic tests behind it. It needs the same labelled review before it is trusted on a real catalogue.

Evaluate the new retrieval and size rules on fresh product families, including stores with different subtitle formats. Before enabling automatic connections in a new store, sample connections for independent review and track precision by store and method. Expand size-system, colour and bundle-format coverage using reviewed errors, and monitor suggestion acceptance and rank alongside connection precision.
