package catalog

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"productmatcher/internal/matcher"
)

// Source identifies what produced a connection or suggestion.
const Source = "product-matcher"

// Retrieval bounds. They limit work per store and are separate from the
// customer's suggestion limit.
const (
	TextCandidatesPerStore = 100
	// maxAnchors is how many rare words are used to pull text candidates.
	maxAnchors = 3
	// barcodeGroupCap bounds a pathological barcode shared by a huge group.
	barcodeGroupCap = 1000
)

// commonWordListings: a word found on more than this many listings of a store
// is common there. Common words are not used to pull text candidates, and a
// text-only suggestion cannot rest on them alone. A variable so tests can
// lower it for the tiny sample stores.
var commonWordListings = 2000

type Request struct {
	Private      matcher.Identity
	PublicStores []string
	Limit        int       // maximum suggestions across all stores; zero is unlimited
	Explain      bool      // include excluded pairs in the output
	Now          time.Time // creation timestamp; zero means time.Now
}

type ListingView struct {
	matcher.Identity
	Title      string                   `json:"title"`
	SubTitle   string                   `json:"subtitle"`
	Brand      string                   `json:"brand"`
	Attributes matcher.SourceAttributes `json:"source_attributes,omitzero"`
	Barcodes   []matcher.Barcode        `json:"barcodes"`
	URL        string                   `json:"url,omitempty"`
	Price      string                   `json:"price,omitempty"`
	Currency   string                   `json:"currency,omitempty"`
	UpdatedAt  string                   `json:"source_updated_at,omitempty"`
}

// Private and Public together are the match identity.
type MatchView struct {
	Private   matcher.Identity `json:"private"`
	Public    ListingView      `json:"public"`
	Decision  matcher.Decision `json:"decision"`
	Method    string           `json:"method"`
	Reasons   []string         `json:"reasons"`
	Evidence  matcher.Evidence `json:"evidence"`
	Source    string           `json:"source"`
	CreatedAt string           `json:"created_at"`
}

type StoreStats struct {
	StoreID           string `json:"store_id"`
	Listings          int    `json:"listings_in_store"`
	FullyImported     bool   `json:"fully_imported"`
	BarcodeCandidates int    `json:"candidates_by_barcode"`
	TextCandidates    int    `json:"candidates_by_text"`
	Compared          int    `json:"compared"`
}

type Output struct {
	Private          ListingView  `json:"private"`
	SuggestionLimit  int          `json:"suggestion_limit"`
	Stores           []StoreStats `json:"stores"`
	Connections      []MatchView  `json:"connections"`
	Suggestions      []MatchView  `json:"suggestions"`
	SuggestionsFound int          `json:"suggestions_before_limit"`
	ExcludedCount    int          `json:"excluded_count"`
	Excluded         []MatchView  `json:"excluded,omitempty"`
	Notes            []string     `json:"notes,omitempty"`
}

var ErrNotFound = errors.New("private product not found")

// Match finds connections and suggestions for one private product in the
// given public stores.
func (c *Catalog) Match(req Request) (*Output, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	created := now.UTC().Format(time.RFC3339)

	private, err := c.privateListing(req.Private)
	if err != nil {
		return nil, err
	}
	out := &Output{
		Private:         view(private),
		SuggestionLimit: req.Limit,
		Connections:     []MatchView{},
		Suggestions:     []MatchView{},
	}
	queryTokens := matcher.IndexTokens(private.Brand, private.Title)
	modelWords := matcher.TitleModelWords(private)
	var suggestions, excluded []matcher.Match

	for _, storeID := range dedupe(req.PublicStores) {
		st := StoreStats{StoreID: storeID}
		var complete int
		err := c.db.QueryRow(`SELECT listings, complete FROM stores WHERE env = ? AND store_id = ?`, envPublic, storeID).
			Scan(&st.Listings, &complete)
		if errors.Is(err, sql.ErrNoRows) {
			out.Notes = append(out.Notes, fmt.Sprintf("public store %s is not in the catalogue", storeID))
			out.Stores = append(out.Stores, st)
			continue
		} else if err != nil {
			return nil, err
		}
		st.FullyImported = complete == 1
		if !st.FullyImported {
			out.Notes = append(out.Notes, fmt.Sprintf(
				"public store %s was imported partially: barcode matches there are suggestions at most", storeID))
		}

		found, err := c.storeCandidates(private, queryTokens, modelWords, &st)
		if err != nil {
			return nil, err
		}

		for _, public := range found.listings {
			var group matcher.BarcodeGroup
			if shared, ok := matcher.FindSharedBarcode(private, public); ok {
				group = found.groups[shared.GTIN]
			}
			result := matcher.Compare(private, public, matcher.StoreEvidence{BarcodeGroup: group, DistinctiveWords: found.distinctive})
			m := matcher.Match{Private: private.Identity, Public: public, Result: result}
			st.Compared++
			switch m.Result.Decision {
			case matcher.Connection:
				out.Connections = append(out.Connections, matchView(m, created))
			case matcher.Suggestion:
				suggestions = append(suggestions, m)
			default:
				out.ExcludedCount++
				if req.Explain {
					excluded = append(excluded, m)
				}
			}
		}
		out.Stores = append(out.Stores, st)
	}

	out.finish(suggestions, excluded, created)
	return out, nil
}

func (out *Output) finish(suggestions, excluded []matcher.Match, created string) {
	sort.Slice(out.Connections, func(i, j int) bool {
		return out.Connections[i].Public.Identity.Less(out.Connections[j].Public.Identity)
	})

	// The limit applies once, across all stores. Connections do not use it.
	matcher.SortSuggestions(suggestions)
	out.SuggestionsFound = len(suggestions)
	if out.SuggestionLimit > 0 && len(suggestions) > out.SuggestionLimit {
		suggestions = suggestions[:out.SuggestionLimit]
	}
	for _, m := range suggestions {
		out.Suggestions = append(out.Suggestions, matchView(m, created))
	}

	sort.Slice(excluded, func(i, j int) bool { return excluded[i].Public.Identity.Less(excluded[j].Public.Identity) })
	for _, m := range excluded {
		out.Excluded = append(out.Excluded, matchView(m, created))
	}
}

type storeCandidates struct {
	listings    map[int64]matcher.Listing
	groups      map[string]matcher.BarcodeGroup
	distinctive map[string]bool
}

func (c *Catalog) storeCandidates(private matcher.Listing, queryTokens []string, modelWords map[string]bool, st *StoreStats) (storeCandidates, error) {
	found := storeCandidates{
		listings:    make(map[int64]matcher.Listing),
		groups:      make(map[string]matcher.BarcodeGroup),
		distinctive: make(map[string]bool),
	}
	for gtin := range private.GTINs() {
		listings, err := c.loadListings(`l.id IN (
			SELECT DISTINCT b.listing_id FROM barcodes b JOIN listings l ON l.id = b.listing_id
			WHERE b.gtin = ? AND l.env = ? AND l.store_id = ? ORDER BY b.listing_id LIMIT ?
		)`, gtin, envPublic, st.StoreID, barcodeGroupCap)
		if err != nil {
			return found, err
		}
		// A listing that also flags the value EAN_INVALID does not hold the
		// barcode, so it stays a candidate but is not a member of the group.
		members := make([]matcher.Listing, 0, len(listings))
		for id, listing := range listings {
			found.listings[id] = listing
			if _, holds := listing.GTINs()[gtin]; holds {
				members = append(members, listing)
			}
		}
		found.groups[gtin] = matcher.NewBarcodeGroup(members, st.FullyImported && len(listings) < barcodeGroupCap)
	}
	st.BarcodeCandidates = len(found.listings)
	counts, err := c.wordCounts(st.StoreID, queryTokens)
	if err != nil {
		return found, err
	}
	for _, word := range matcher.TitleTokens(private.Title) {
		if n := counts[word]; n > 0 && n <= commonWordListings {
			found.distinctive[word] = true
		}
	}
	ids, err := c.textCandidates(st.StoreID, queryTokens, counts, modelWords)
	if err != nil {
		return found, err
	}
	var missing []any
	for _, id := range ids {
		if _, exists := found.listings[id]; !exists {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		listings, err := c.loadListings("l.id IN ("+placeholders(len(missing))+")", missing...)
		if err != nil {
			return found, err
		}
		for id, listing := range listings {
			found.listings[id] = listing
		}
		st.TextCandidates = len(listings)
	}
	return found, nil
}

// searchAnchors keeps the rarest eligible words in this store. Reserve the
// last slot for a model word if the initial selection only describes variants.
func searchAnchors(queryTokens []string, counts map[string]int, modelWords map[string]bool) []string {
	var words []string
	for _, word := range queryTokens {
		if n := counts[word]; n > 0 && n <= commonWordListings {
			words = append(words, word)
		}
	}
	sort.Slice(words, func(i, j int) bool {
		if counts[words[i]] != counts[words[j]] {
			return counts[words[i]] < counts[words[j]]
		}
		return words[i] < words[j]
	})
	if len(words) <= maxAnchors {
		return words
	}
	anchors := words[:maxAnchors]
	for _, word := range anchors {
		if modelWords[word] {
			return anchors
		}
	}
	for _, word := range words[maxAnchors:] {
		if modelWords[word] {
			anchors[maxAnchors-1] = word
			break
		}
	}
	return anchors
}

// textCandidates orders anchor hits by total shared words, then public identity.
func (c *Catalog) textCandidates(storeID string, queryTokens []string, counts map[string]int, modelWords map[string]bool) ([]int64, error) {
	anchors := searchAnchors(queryTokens, counts, modelWords)
	if len(anchors) == 0 {
		return nil, nil
	}
	args := []any{storeID}
	for _, anchor := range anchors {
		args = append(args, anchor)
	}
	rows, err := c.db.Query(`SELECT id, store_id, code, subcode, title, brand FROM listings
		WHERE id IN (SELECT listing_id FROM tokens WHERE store_id = ? AND token IN (`+
		placeholders(len(args)-1)+`))`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type scored struct {
		id     int64
		shared int
		ident  matcher.Identity
	}
	query := map[string]bool{}
	for _, t := range queryTokens {
		query[t] = true
	}
	var ranked []scored
	for rows.Next() {
		var s scored
		var title, brand string
		if err := rows.Scan(&s.id, &s.ident.StoreID, &s.ident.Code, &s.ident.SubCode, &title, &brand); err != nil {
			return nil, err
		}
		for _, t := range matcher.IndexTokens(brand, title) {
			if query[t] {
				s.shared++
			}
		}
		ranked = append(ranked, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].shared != ranked[j].shared {
			return ranked[i].shared > ranked[j].shared
		}
		return ranked[i].ident.Less(ranked[j].ident)
	})
	if len(ranked) > TextCandidatesPerStore {
		ranked = ranked[:TextCandidatesPerStore]
	}
	out := make([]int64, len(ranked))
	for i, s := range ranked {
		out[i] = s.id
	}
	return out, nil
}

// wordCounts returns, for each word, on how many listings of the store it
// appears. Counting stops just past commonWordListings: beyond that all we
// need to know is that the word is common.
func (c *Catalog) wordCounts(storeID string, words []string) (map[string]int, error) {
	counts := make(map[string]int, len(words))
	for _, w := range words {
		var n int
		err := c.db.QueryRow(`SELECT COUNT(*) FROM (SELECT 1 FROM tokens WHERE token = ? AND store_id = ? LIMIT ?)`,
			w, storeID, commonWordListings+1).Scan(&n)
		if err != nil {
			return nil, err
		}
		counts[w] = n
	}
	return counts, nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func (c *Catalog) privateListing(id matcher.Identity) (matcher.Listing, error) {
	// Enumerate private stores so SQLite can use the full listing identity index.
	where := "l.env = ? AND l.code = ? AND l.subcode = ?"
	args := []any{envPrivate, id.Code, id.SubCode}
	if id.StoreID == "" {
		where += " AND l.store_id IN (SELECT store_id FROM stores WHERE env = ?)"
		args = append(args, envPrivate)
	} else {
		where += " AND l.store_id = ?"
		args = append(args, id.StoreID)
	}
	listings, err := c.loadListings(where, args...)
	if err != nil {
		return matcher.Listing{}, err
	}
	if len(listings) > 1 {
		return matcher.Listing{}, fmt.Errorf("code %q and subcode %q match multiple private stores; specify --private-store", id.Code, id.SubCode)
	}
	for _, listing := range listings {
		return listing, nil
	}
	return matcher.Listing{}, fmt.Errorf("%w: store %q, code %q, subcode %q", ErrNotFound, id.StoreID, id.Code, id.SubCode)
}

// loadListings reads each listing with all its original barcode attributes in import order.
func (c *Catalog) loadListings(where string, args ...any) (map[int64]matcher.Listing, error) {
	rows, err := c.db.Query(`SELECT l.id, l.store_id, l.code, l.subcode, l.title, l.subtitle, l.brand,
        l.category_tags, l.url, l.price, l.currency, l.updated_at, l.model_ref, l.source_attributes, b.key, b.raw
		FROM listings l LEFT JOIN barcodes b ON b.listing_id = l.id
		WHERE `+where+` ORDER BY l.id, b.rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	listings := make(map[int64]matcher.Listing)
	for rows.Next() {
		var l matcher.Listing
		var id int64
		var key, raw sql.NullString
		var attributes string
		if err := rows.Scan(&id, &l.StoreID, &l.Code, &l.SubCode, &l.Title, &l.SubTitle, &l.Brand,
			&l.CategoryTags, &l.URL, &l.Price, &l.Currency, &l.UpdatedAt, &l.ModelRef, &attributes, &key, &raw); err != nil {
			return nil, err
		}
		if previous, exists := listings[id]; exists {
			l.Attributes = previous.Attributes
		} else if err := json.Unmarshal([]byte(attributes), &l.Attributes); err != nil {
			return nil, fmt.Errorf("listing %d source attributes: %w", id, err)
		}
		if key.Valid {
			l.Barcodes = append(listings[id].Barcodes, matcher.Barcode{Key: key.String, Raw: raw.String})
		}
		listings[id] = l
	}
	return listings, rows.Err()
}

func view(l matcher.Listing) ListingView {
	barcodes := l.Barcodes
	if barcodes == nil {
		barcodes = []matcher.Barcode{}
	}
	return ListingView{
		Identity: l.Identity, Title: l.Title, SubTitle: l.SubTitle, Brand: l.Brand, Attributes: l.Attributes, Barcodes: barcodes,
		URL: l.URL, Price: l.Price, Currency: l.Currency, UpdatedAt: l.UpdatedAt,
	}
}

func matchView(m matcher.Match, created string) MatchView {
	return MatchView{
		Private: m.Private, Public: view(m.Public),
		Decision: m.Result.Decision, Method: m.Result.Method, Reasons: m.Result.Reasons, Evidence: m.Result.Evidence,
		Source: Source, CreatedAt: created,
	}
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
