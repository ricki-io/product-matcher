# Product matcher

Given one private product and its selected public stores, this Go CLI finds offers for the same purchasable variant. It returns automatic **connections** and a ranked list of **suggestions** for review.

The CLI imports and matches catalogue data locally without sending any data to external APIs.

## Run on the supplied data

### 0. Start Docker and build the image

Start Docker Desktop (or Docker Engine on Linux) and run these commands from the repository root.

```sh
docker build -t product-matcher .
```

### 1. Import the supplied ZIP into SQLite

Place the supplied ZIP at **`data/use-case-data.zip`** relative to the repository root. Keep it zipped. If it’s in your Downloads folder, run the two commands below. Otherwise, adjust the source path in the `cp` command.

```sh
mkdir -p data
cp ~/Downloads/use-case-data.zip data/use-case-data.zip
```

Once the ZIP is in place, run the import from the repository root.

```sh
docker run --rm -v "$PWD/data:/work" product-matcher import \
  --zip /work/use-case-data.zip --db /work/catalogue.db
```

The import prints the private and public listing counts and writes `data/catalogue.db` on your machine. Reuse that file for each match. To rebuild it from a new archive, add `--replace` to the import command.

### 2. Match one private code

```sh
docker run --rm -v "$PWD/data:/work:ro" product-matcher match \
  --db /work/catalogue.db --code c54d9d6c --public-stores 28843,26992
```

With the supplied ZIP, this returns one automatic match in `connections` for store `28843` and an empty `suggestions` list.

For another lookup, use the `Code` of an active row in the private CSV and comma-separated `StoreID` values from the public CSV. If the private row has a `SubCode`, pass it with `--subcode`. If the same code and subcode appear in multiple private stores, pass the private row's `StoreID` with `--private-store`.

By default, the matcher returns up to five suggestions for review across all selected stores. Use `--limit N` to change that limit (`0` returns them all) or `--explain` to see why candidates were excluded.

### Optional demo with synthetic data

The image also includes a small fixture catalogue. After step 0, you can run this check without the supplied ZIP.

```sh
docker run --rm product-matcher match --code GLOVE-XL --public-stores 20,30 --explain
```

Expect one connection and three suggestions. To run the full test suite locally with Go 1.26 or later, use `go test ./...`.

## Assumptions and measured quality

The private listing is the reference. A public barcode can be wrong or shared across variants. An automatic connection requires compatible product evidence and a confirmed size. A product that names no specific size on either side can connect without one, if its explicit barcode is on a single listing of the store and the titles share more than generic words. A plausible pair with missing or contradictory evidence can go to review. Unknown size systems, incomplete model names and missing identifiers limit coverage.

The matcher recognises French and English title cues and some Italian colour names. In other languages it can miss differences in colour, product type or intended wearer.

On 24 development queries, the catalogue labels confirmed all seven connections. Of 39 suggestions, five were confirmed, 14 were wrong, 13 were uncertain and seven were unjudged. The footwear check removed four known wrong suggestions from one query. A separate audit identified 12 counterpart pairs before running the earlier matcher. One retrieval miss informed the current rules. On replay, eight pairs connected and four appeared in the top five. These small samples use provisional catalogue judgments. [Benchmark method and results](BENCHMARK.md) · [Design and trade-offs](DESIGN.md)

If you have the local review labels, run `python3 benchmark/evaluate.py --db data/catalogue.db` to score the import from step 1.

## Known limitations

**Connections**

- Precision for products connected without a size still needs a dedicated labelled sample.
- A size is read from the subtitle or from a separate final field of the title. A size written elsewhere, such as mid-title or in the SubCode, is not seen, so such a listing counts as stating no size.
- A product with a size connects only when both listings state it in a format the matcher recognises. Other pairs stay suggestions.
- With an explicit barcode found on one listing, a difference the vocabulary does not know cannot block a connection. Unrecognised colour names and gender words outside French and English are examples.
- `#condition#` is not read. A used or refurbished offer can connect to a new product.
- GTINs with a restricted-circulation prefix (02, 04, 20 to 29) are assigned by each store for its own use. The matcher treats them like global barcodes.
- One private product can connect to several listings of the same store when that store lists the variant more than once.

**Suggestions**

- A store that already has a connection still competes for suggestion slots. Equal suggestions are ordered by store ID, so one store can fill most of the limit.
- Text retrieval needs a shared word found on at most 2,000 listings of the store, and compares at most 100 candidates per store. A store that names the model differently is missed. The fixed threshold does not suit very small or very large stores.
- On the 24-query development sample, 14 of 19 decided suggestions were wrong.

**Data handling**

- When an identity appears on several active rows, the first row is kept, not the most recently updated one.
- `EAN-FROM-HTML` values are not decoded. `ASIN`, `#model#` and the other attributes listed in the [identifier table](DESIGN.md#identifier-keys) are not imported.
- Inactive listings are skipped at import and keep no history.

**Scope**

- Match results are printed to stdout. Accepting, rejecting and expiring suggestions is future work. [Suggestion lifecycle](DESIGN.md#connections-and-suggestions)
- The followed stores are passed with `--public-stores`. Nothing resolves them from a customer account.
- The quality figures come from small samples with provisional labels. Seven confirmed connections do not establish connection precision.
- The prototype runs on one machine against one SQLite file. [DESIGN.md](DESIGN.md#operating-at-catalogue-scale) describes how it would change at the full volumes.

## What I'd build next

1. **Measure connection precision.** Label a sample of connections per store and per method, including products without a size. Connection precision is the main quality target and the current evidence is too thin to state it.
2. **Close the cheapest sources of false connections.** Read `#condition#`, and treat restricted-circulation GTINs as seller-scoped evidence that can suggest and cannot connect.
3. **Keep the newest row per identity.** The import keeps the first active row it reads, so a later row with a corrected title or barcode is lost.
4. **Store matches and their lifecycle.** Persist the six-part match identity with state, origin and evidence version, so a rejection holds until the evidence changes and a changed listing expires its suggestions.
5. **Share the suggestion limit across stores.** Skip or demote stores that already have a connection, and interleave stores when suggestions tie.
6. **Replace the rare-word retrieval.** Use a search index with relevance scoring per store, then multilingual embeddings for titles that share no words. This addresses the weakest measured number, suggestion precision.
7. **Use more identifiers as candidate sources.** Decode `EAN-FROM-HTML`, retrieve by MPN within a compatible brand, and use ASIN among Amazon listings.
8. **Move the barcode path to a batch join.** It is the first step of the scale plan in DESIGN.md and needs no text search.

## Time spent

About three hours of my own time.
