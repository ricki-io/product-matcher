package catalog

import (
	"bufio"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"productmatcher/internal/matcher"
)

type ImportOptions struct {
	// PerStoreLimit keeps at most this many active rows per store; 0 keeps all.
	// A store cut short is recorded as incomplete.
	PerStoreLimit int
	// Log receives progress lines; nil is silent.
	Log io.Writer
}

type FileStats struct {
	Rows       int `json:"rows"`
	Imported   int `json:"imported"`
	Inactive   int `json:"skipped_inactive"`
	OverLimit  int `json:"skipped_over_store_limit"`
	Duplicates int `json:"skipped_duplicate_identity"`
	Malformed  int `json:"skipped_malformed"`
	Stores     int `json:"stores"`
}

type ImportStats struct {
	Private  FileStats `json:"private"`
	Public   FileStats `json:"public"`
	Barcodes int       `json:"barcode_attributes"`
	Tokens   int       `json:"search_tokens"`
	Sampled  bool      `json:"sampled"`
	Seconds  float64   `json:"seconds"`
}

const tokenBatch = 200

// Import streams the two CSV files into the database row by row; the CSVs are
// never held in memory. Everything is written in one transaction and the
// indexes are built at the end.
func (c *Catalog) Import(private, public io.Reader, opts ImportOptions) (ImportStats, error) {
	start := time.Now()
	var stats ImportStats
	logf := func(format string, args ...any) {
		if opts.Log != nil {
			fmt.Fprintf(opts.Log, format+"\n", args...)
		}
	}

	tx, err := c.db.Begin()
	if err != nil {
		return stats, err
	}
	defer tx.Rollback()

	im := &importer{tx: tx, limit: opts.PerStoreLimit, logf: logf}
	if err := im.prepare(); err != nil {
		return stats, err
	}
	if stats.Private, err = im.file(envPrivate, private); err != nil {
		return stats, fmt.Errorf("private catalogue: %w", err)
	}
	logf("private catalogue: %d listings from %d stores", stats.Private.Imported, stats.Private.Stores)
	if stats.Public, err = im.file(envPublic, public); err != nil {
		return stats, fmt.Errorf("public catalogue: %w", err)
	}
	if err := im.flushTokens(); err != nil {
		return stats, err
	}
	logf("public catalogue: %d listings from %d stores", stats.Public.Imported, stats.Public.Stores)
	stats.Barcodes, stats.Tokens = im.barcodes, im.tokens
	stats.Sampled = stats.Private.OverLimit+stats.Public.OverLimit > 0

	meta := map[string]string{
		"imported_at": time.Now().UTC().Format(time.RFC3339),
		"sampled":     fmt.Sprint(stats.Sampled),
	}
	for k, v := range meta {
		if _, err := tx.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)`, k, v); err != nil {
			return stats, err
		}
	}
	if err := tx.Commit(); err != nil {
		return stats, err
	}
	logf("building indexes")
	if _, err := c.db.Exec(indexes); err != nil {
		return stats, err
	}
	stats.Seconds = time.Since(start).Seconds()
	return stats, nil
}

type importer struct {
	tx    *sql.Tx
	limit int
	logf  func(string, ...any)

	insListing, insBarcode, insStore, insTokens *sql.Stmt
	tokenArgs                                   []any
	barcodes, tokens                            int
}

func (im *importer) prepare() (err error) {
	if im.insListing, err = im.tx.Prepare(`INSERT OR IGNORE INTO listings
		(env, store_id, code, subcode, title, subtitle, brand, category_tags, url, price, currency, updated_at, model_ref, source_attributes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return err
	}
	if im.insBarcode, err = im.tx.Prepare(`INSERT INTO barcodes (listing_id, key, raw, gtin) VALUES (?, ?, ?, ?)`); err != nil {
		return err
	}
	if im.insStore, err = im.tx.Prepare(`INSERT INTO stores (env, store_id, listings, complete) VALUES (?, ?, ?, ?)`); err != nil {
		return err
	}
	im.insTokens, err = im.tx.Prepare(tokenInsert(tokenBatch))
	return err
}

func tokenInsert(rows int) string {
	return `INSERT INTO tokens (token, store_id, listing_id) VALUES ` + strings.TrimSuffix(strings.Repeat("(?, ?, ?),", rows), ",")
}

func (im *importer) addToken(token, storeID string, listingID int64) error {
	im.tokenArgs = append(im.tokenArgs, token, storeID, listingID)
	im.tokens++
	if len(im.tokenArgs) == tokenBatch*3 {
		_, err := im.insTokens.Exec(im.tokenArgs...)
		im.tokenArgs = im.tokenArgs[:0]
		return err
	}
	return nil
}

func (im *importer) flushTokens() error {
	if len(im.tokenArgs) == 0 {
		return nil
	}
	_, err := im.tx.Exec(tokenInsert(len(im.tokenArgs)/3), im.tokenArgs...)
	im.tokenArgs = im.tokenArgs[:0]
	return err
}

var requiredColumns = []string{"StoreID", "Code", "SubCode", "Title", "SubTitle", "Attributes", "CategoryTags", "Active"}

func (im *importer) file(env string, r io.Reader) (FileStats, error) {
	var st FileStats
	cr := csv.NewReader(bufio.NewReaderSize(r, 1<<20))
	cr.FieldsPerRecord = -1 // counted per row so one bad row does not stop the import
	cr.LazyQuotes = true
	cr.ReuseRecord = true

	header, err := cr.Read()
	if err != nil {
		return st, fmt.Errorf("reading header: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimPrefix(strings.TrimSpace(h), "\xef\xbb\xbf")] = i
	}
	for _, name := range requiredColumns {
		if _, ok := col[name]; !ok {
			return st, fmt.Errorf("missing column %s", name)
		}
	}
	refKey := "MPN"
	if env == envPrivate {
		refKey = "REF"
	}
	width := len(header)
	get := func(row []string, name string) string {
		if i, ok := col[name]; ok {
			return row[i]
		}
		return ""
	}

	type storeCount struct{ imported, overLimit int }
	stores := map[string]*storeCount{}

	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				st.Rows++
				st.Malformed++
				continue
			}
			return st, err
		}
		st.Rows++
		if len(row) != width {
			st.Malformed++
			continue
		}
		if strings.TrimSpace(get(row, "Active")) != "1" {
			st.Inactive++
			continue
		}
		storeID := get(row, "StoreID")
		sc := stores[storeID]
		if sc == nil {
			sc = &storeCount{}
			stores[storeID] = sc
		}
		if im.limit > 0 && sc.imported >= im.limit {
			sc.overLimit++
			st.OverLimit++
			continue
		}

		title := html.UnescapeString(get(row, "Title"))
		attrs, barcodes, modelRef := parseAttributes(get(row, "Attributes"), refKey)
		rawAttrs, err := json.Marshal(attrs)
		if err != nil {
			return st, err
		}
		brand := attrs.Brand()
		res, err := im.insListing.Exec(env, storeID, get(row, "Code"), get(row, "SubCode"),
			title, get(row, "SubTitle"), brand, get(row, "CategoryTags"),
			get(row, "URL"), get(row, "Price"), get(row, "Currency"), get(row, "uDate"), modelRef, string(rawAttrs))
		if err != nil {
			return st, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			st.Duplicates++
			continue
		}
		id, err := res.LastInsertId()
		if err != nil {
			return st, err
		}
		sc.imported++
		st.Imported++

		for _, b := range barcodes {
			var gtin any
			if matcher.KeyProvenance(b.Key) != matcher.ProvNone {
				if g, ok := matcher.NormalizeGTIN(b.Raw); ok {
					gtin = g
				}
			}
			if _, err := im.insBarcode.Exec(id, b.Key, b.Raw, gtin); err != nil {
				return st, err
			}
			im.barcodes++
		}
		if env == envPublic {
			for _, tok := range matcher.IndexTokens(brand, title) {
				if err := im.addToken(tok, storeID, id); err != nil {
					return st, err
				}
			}
		}
		if st.Imported%250000 == 0 {
			im.logf("  %s: %d listings so far", env, st.Imported)
		}
	}

	ids := make([]string, 0, len(stores))
	for id := range stores {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sc := stores[id]
		if _, err := im.insStore.Exec(env, id, sc.imported, sc.overLimit == 0); err != nil {
			return st, err
		}
	}
	st.Stores = len(stores)
	return st, nil
}

// parseAttributes reads the serialised attributes, "key=>value[|]key=>value".
// A listing whose references disagree gets none: they cannot identify a
// single model.
func parseAttributes(s, refKey string) (attrs matcher.SourceAttributes, barcodes []matcher.Barcode, modelRef string) {
	var refs []string
	for _, part := range strings.Split(s, "[|]") {
		key, value, ok := strings.Cut(part, "=>")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case key == "#brand#" && value != "":
			attrs.Brands = append(attrs.Brands, value)
		case key == "#color#" && value != "":
			attrs.Colours = append(attrs.Colours, value)
		case key == refKey && value != "":
			refs = append(refs, matcher.NormalizeModelRef(value))
		case matcher.IsBarcodeKey(key) && value != "":
			barcodes = append(barcodes, matcher.Barcode{Key: key, Raw: value})
		}
	}
	if len(slices.Compact(refs)) == 1 {
		modelRef = refs[0]
	}
	slices.Sort(attrs.Brands)
	attrs.Brands = slices.Compact(attrs.Brands)
	slices.Sort(attrs.Colours)
	attrs.Colours = slices.Compact(attrs.Colours)
	return attrs, barcodes, modelRef
}
