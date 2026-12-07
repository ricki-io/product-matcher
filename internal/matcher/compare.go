package matcher

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

type Decision string

const (
	Connection Decision = "connection"
	Suggestion Decision = "suggestion"
	Excluded   Decision = "excluded"
)

// BarcodeGroup summarises every active listing in one public store that
// carries one barcode. A barcode is only variant-level evidence when the group
// shows it; some stores copy one barcode across every size of a model.
type BarcodeGroup struct {
	Listings      int `json:"listings"`
	DistinctSizes int `json:"distinct_recognised_sizes"`
	UnknownSizes  int `json:"listings_with_unknown_size"`
	// StoreComplete is false when the store was imported with a row limit. A
	// barcode seen once in a sample may sit on six sizes in the full store, so
	// a partial group never supports an automatic connection.
	StoreComplete bool `json:"store_fully_imported"`
}

func NewBarcodeGroup(listings []Listing, storeComplete bool) BarcodeGroup {
	g := BarcodeGroup{Listings: len(listings), StoreComplete: storeComplete}
	sizes := map[string]bool{}
	for _, l := range listings {
		if label, ok := ParseSize(l.SubTitle).groupLabel(); ok {
			sizes[label] = true
		} else {
			g.UnknownSizes++
		}
	}
	g.DistinctSizes = len(sizes)
	return g
}

// A complete group passes the size check if it contains a single listing or
// all its listings share one recognised size. Compare checks the pair's size too.
func (g BarcodeGroup) passesSizeCheck() bool {
	if !g.StoreComplete {
		return false
	}
	return g.Listings == 1 || (g.Listings > 1 && g.DistinctSizes == 1 && g.UnknownSizes == 0)
}

func (g BarcodeGroup) describe() string {
	if g.Listings == 1 {
		return "it is on 1 listing in this store"
	}
	return fmt.Sprintf("it is on %d listings in this store (%d recognised sizes, %d with unknown size)",
		g.Listings, g.DistinctSizes, g.UnknownSizes)
}

// StoreEvidence is what Compare needs to know about the public store beyond
// the two listings themselves.
type StoreEvidence struct {
	// BarcodeGroup describes the store's listings that carry the shared
	// barcode. It is ignored when the two listings share none.
	BarcodeGroup BarcodeGroup
	// DistinctiveWords are the private title's words that are rare in this
	// store, typically the model name. A match made on text alone must share
	// at least one, so "chaussures" and "trail" cannot carry a suggestion by
	// themselves. nil means word rarity is not known and the rule is skipped.
	DistinctiveWords map[string]bool
}

// Evidence is everything Compare looked at, kept so a reviewer can audit it.
type Evidence struct {
	MatchedMPN            string          `json:"matched_mpn,omitempty"`
	SharedGTIN            string          `json:"shared_gtin,omitempty"`
	BarcodeProvenance     string          `json:"barcode_provenance,omitempty"`
	PrivateBarcodeKeys    []string        `json:"private_barcode_keys,omitempty"`
	PublicBarcodeKeys     []string        `json:"public_barcode_keys,omitempty"`
	BarcodeGroup          *BarcodeGroup   `json:"barcode_group,omitempty"`
	Size                  SizeOutcome     `json:"size"`
	ColourConflict        *ColourConflict `json:"colour_conflict,omitempty"`
	MatchedColourFamilies []string        `json:"matched_colour_families,omitempty"`
	PackConflict          *PackConflict   `json:"pack_conflict,omitempty"`
	Brand                 BrandOutcome    `json:"brand"`
	TitleSharedTokens     []string        `json:"title_shared_tokens"`
	TitleSimilarity       float64         `json:"title_similarity"`
	ModelNumberConflict   bool            `json:"model_number_conflict"`
	TitleNumbersDiffer    bool            `json:"title_numbers_differ"`
	CategoryOverlap       float64         `json:"category_overlap"`
}

type Result struct {
	Decision Decision `json:"decision"`
	Method   string   `json:"method"`
	Reasons  []string `json:"reasons"`
	Evidence Evidence `json:"evidence"`

	barcodeRank, sizeRank, brandRank int
}

const (
	MethodExplicitBarcode     = "explicit_barcode"
	MethodExplicitSizeDiffers = "explicit_barcode_size_differs"
	MethodInferredBarcode     = "inferred_barcode"
	MethodBrandTitle          = "brand_and_title"
	MethodNone                = "none"
)

var (
	sizeRanks  = map[SizeOutcome]int{SizeAgree: 2, SizeUnknownOutcome: 1}
	brandRanks = map[BrandOutcome]int{BrandMatch: 2, BrandInTitle: 1}
)

// Compare decides what one private/public pair is. Contradictions are checked
// first, then the connection rule, then the suggestion rules. Exclusion is
// the default.
func Compare(private, public Listing, store StoreEvidence) Result {
	if len(private.Attributes.Brands) > 0 {
		private.Brand = private.Attributes.Brand()
	}
	if len(public.Attributes.Brands) > 0 {
		public.Brand = public.Attributes.Brand()
	}
	privateSize := ParseSize(private.SubTitle)
	shared, hasBarcode := FindSharedBarcode(private, public)
	pair := compareDetails(private, public, privateSize, hasBarcode)
	privateCodes, publicCodes := explicitGTINs(private), explicitGTINs(public)
	if len(privateCodes) > 0 && len(publicCodes) > 0 && !containsAny(toSet(privateCodes...), publicCodes) {
		return pair.result.exclude(fmt.Sprintf("explicit barcodes differ: %s / %s", strings.Join(privateCodes, ","), strings.Join(publicCodes, ",")))
	}

	conflicts := pair.variantConflicts(private, public, privateSize)
	pair.sizeless = statesNoSize(private) && statesNoSize(public)
	if !hasBarcode {
		return pair.compareText(private, public, store.DistinctiveWords, conflicts.reasons)
	}
	return pair.compareBarcode(shared, store, len(privateCodes) > 1 || len(publicCodes) > 1, conflicts)
}

type pairDetails struct {
	result                         Result
	title                          TitleEvidence
	brandText, titleText, sizeText string
	// sizeless: neither listing names a specific size anywhere, so there is
	// no variant for the size check to confirm.
	sizeless bool
}

func compareDetails(private, public Listing, privateSize Size, hasBarcode bool) pairDetails {
	size, sizeDetail := CompareSize(privateSize, ParseSize(public.SubTitle))
	if !hasBarcode && size == SizeUnknownOutcome && privateSize.Kind == SizeKnown && privateSize.Class == "eu" {
		if offerSize, ok := pipeOfferSize(public.SubTitle); ok {
			size, sizeDetail = CompareSize(privateSize, offerSize)
			sizeDetail += " (final public subtitle field)"
		}
	}
	brand := compareListingBrands(private, public)
	brandText := fmt.Sprintf("brand %s: %q / %q", brand, private.Brand, public.Brand)
	if brand == BrandAmbiguous {
		brandText = fmt.Sprintf("conflicting #brand# attributes (private %q, public %q)", private.Attributes.Brands, public.Attributes.Brands)
	}
	title := CompareTitle(private, public)

	res := Result{Method: MethodNone, Evidence: Evidence{
		Size:                size,
		Brand:               brand,
		TitleSharedTokens:   title.Shared,
		TitleSimilarity:     round2(title.Similarity),
		ModelNumberConflict: title.ModelNumberConflict,
		TitleNumbersDiffer:  title.NumbersDiffer,
		CategoryOverlap:     round2(CategoryOverlap(private.CategoryTags, public.CategoryTags)),
	}}
	if res.Evidence.TitleSharedTokens == nil {
		res.Evidence.TitleSharedTokens = []string{}
	}
	res.sizeRank, res.brandRank = sizeRanks[size], brandRanks[brand]

	titleText := "titles share no informative words"
	if len(title.Shared) > 0 {
		titleText = "titles share: " + strings.Join(title.Shared, ", ")
	}
	sizeText := fmt.Sprintf("size %s: %s", size, sizeDetail)

	return pairDetails{result: res, title: title, brandText: brandText, titleText: titleText, sizeText: sizeText}
}

func (res Result) exclude(reasons ...string) Result {
	res.Decision, res.Reasons = Excluded, reasons
	return res
}

func (p *pairDetails) variantConflicts(private, public Listing, privateSize Size) variantConflicts {
	conflicts := titleClassConflicts(p.title.privateWords, p.title.publicWords)
	if p.result.Evidence.Size != SizeConflict && titleSizeConflict(privateSize, public.Title) {
		conflicts.reasons = append(conflicts.reasons, "the size stated in the public title conflicts with the private size")
	}
	conflict, colours := compareColours(private, public)
	p.result.Evidence.MatchedColourFamilies = colours
	if conflict != nil {
		p.result.Evidence.ColourConflict = conflict
		conflicts.reasons = append(conflicts.reasons, fmt.Sprintf("stated colours differ (private %s, public %s)", conflict.Private, conflict.Public))
	}
	if conflict := conflictingPacks(private, public); conflict != nil {
		p.result.Evidence.PackConflict = conflict
		conflicts.reasons = append(conflicts.reasons, fmt.Sprintf("pack quantities differ (%s): private %d, public %d", conflict.Unit, conflict.Private, conflict.Public))
	}
	return conflicts
}

func (p pairDetails) brandConfirmed() bool {
	brand := p.result.Evidence.Brand
	return brand == BrandMatch || brand == BrandInTitle
}

func (p pairDetails) compareText(private, public Listing, distinctive map[string]bool, conflicts []string) Result {
	res := p.result
	size := res.Evidence.Size
	switch {
	case size == SizeConflict:
		return res.exclude(p.sizeText, "no shared barcode to weigh against the size conflict")
	case p.title.ModelNumberConflict:
		return res.exclude("model numbers in the titles differ", p.titleText)
	case !p.brandConfirmed():
		return res.exclude(p.brandText, "no shared barcode")
	case len(p.title.Shared) < 2:
		return res.exclude(p.titleText, "no shared barcode and fewer than two shared title words")
	case distinctive != nil && !containsAny(distinctive, p.title.Shared):
		return res.exclude(p.titleText, "no shared barcode and the shared title words are all common in this store")
	}
	if len(conflicts) != 0 {
		return res.exclude(conflicts...)
	}
	if footwearWearerConflict(p.title.privateWords, private.CategoryTags, public) {
		return res.exclude("the public footwear category and M/W title suffix indicate a different wearer from the private title")
	}
	if strings.TrimSpace(public.SubTitle) == "" && finalTitleSizeConflict(ParseSize(private.SubTitle), public.Title) {
		return res.exclude("the final size field in the public title conflicts with the private size")
	}
	if distinctive != nil {
		anchored, complete := modelSupport(p.title, distinctive)
		if !anchored || (size != SizeAgree && !complete) {
			return res.exclude(p.titleText, "insufficient model evidence for a text-only suggestion")
		}
	}
	res.Decision, res.Method = Suggestion, MethodBrandTitle
	res.Reasons = []string{"no shared barcode", p.brandText, p.titleText, p.sizeText}
	if size == SizeAgree && sharesModelRef(private, public) {
		res.Evidence.MatchedMPN = public.ModelRef
		res.Reasons = append(res.Reasons, fmt.Sprintf("public MPN %s matches the start of private REF %s under the same brand", public.ModelRef, private.ModelRef))
	}
	return res
}

func (p pairDetails) compareBarcode(shared SharedBarcode, store StoreEvidence, multipleExplicit bool, conflicts variantConflicts) Result {
	res := p.result
	size, brand := res.Evidence.Size, res.Evidence.Brand
	group := store.BarcodeGroup
	res.Evidence.SharedGTIN = shared.GTIN
	res.Evidence.BarcodeProvenance = shared.Provenance.String()
	res.Evidence.PrivateBarcodeKeys = shared.PrivateKeys
	res.Evidence.PublicBarcodeKeys = shared.PublicKeys
	res.Evidence.BarcodeGroup = &group
	barcodeText := fmt.Sprintf("shared %s barcode %s (private %s, public %s); %s",
		shared.Provenance, shared.GTIN, strings.Join(shared.PrivateKeys, "+"), strings.Join(shared.PublicKeys, "+"), group.describe())
	if conflicts.typeAndWearer {
		return res.exclude(append([]string{barcodeText}, conflicts.reasons...)...)
	}
	blockers := conflicts.reasons

	explicit := shared.Provenance == ProvExplicit
	groupSizeOK := group.passesSizeCheck()
	var modelBlocker string
	if explicit && groupSizeOK {
		switch {
		case group.Listings == 1 && modelWordsDisagree(p.title):
			modelBlocker = "both titles name a model but share no model words"
		case group.Listings > 1 && !titlesConfirmModel(p.title, store.DistinctiveWords):
			modelBlocker = "the store reuses this barcode and the titles do not confirm the same model"
		}
	}
	switch {
	case explicit && groupSizeOK && modelBlocker == "":
		res.barcodeRank = 3
	case explicit:
		res.barcodeRank = 2
	default:
		res.barcodeRank = 1
	}

	// One row may aggregate the barcodes of several purchasable sizes.
	if multipleExplicit {
		reason := "the listing carries multiple distinct explicit barcodes"
		if size != SizeAgree {
			return res.exclude(barcodeText, reason, p.sizeText)
		}
		blockers = append(blockers, reason)
	}

	// A barcode shared by two listings that agree on nothing else is a
	// collision or a data error, not a match.
	if !p.brandConfirmed() && len(p.title.Shared) == 0 {
		return res.exclude(barcodeText, p.brandText, p.titleText, "a barcode alone does not override unrelated products")
	}

	// Only an explicit barcode that sits on a single listing survives a size
	// conflict, as a flagged suggestion.
	if size == SizeConflict {
		if explicit && group.StoreComplete && group.Listings == 1 && brand == BrandMatch && len(p.title.Shared) > 0 {
			res.Decision, res.Method = Suggestion, MethodExplicitSizeDiffers
			res.Reasons = []string{barcodeText, p.brandText, p.titleText, p.sizeText,
				"flagged: the barcode agrees but the stated sizes differ, a person should check"}
			res.Reasons = append(res.Reasons, blockers...)
			return res
		}
		return res.exclude(barcodeText, p.sizeText, "an inferred or repeated barcode cannot outweigh a size conflict")
	}

	blockers = p.connectionBlockers(blockers, explicit, group, modelBlocker)
	res.Reasons = []string{barcodeText, p.brandText, p.titleText, p.sizeText}
	if explicit {
		res.Method = MethodExplicitBarcode
	} else {
		res.Method = MethodInferredBarcode
	}
	if len(blockers) == 0 {
		if size != SizeAgree {
			res.Reasons = append(res.Reasons, "connected without a size: neither listing names a specific size, and the explicit barcode is on a single listing of a fully imported store")
		}
		res.Decision = Connection
		return res
	}
	res.Decision = Suggestion
	res.Reasons = append(res.Reasons, "not connected: "+strings.Join(blockers, "; "))
	return res
}

func (p pairDetails) connectionBlockers(blockers []string, explicit bool, group BarcodeGroup, modelBlocker string) []string {
	if !explicit {
		blockers = append(blockers, "the barcode is inferred, not supplied by the store")
	}
	if !group.StoreComplete {
		blockers = append(blockers, "the store was imported partially, so the barcode cannot be shown to be unique")
	} else if !group.passesSizeCheck() {
		blockers = append(blockers, "the barcode is repeated across listings that do not all state the same size")
	} else if modelBlocker != "" {
		blockers = append(blockers, modelBlocker)
	}
	if p.result.Evidence.Brand != BrandMatch {
		blockers = append(blockers, "the brand is not confirmed by a supplied brand")
	}
	if len(p.title.Shared) == 0 {
		blockers = append(blockers, "the titles share no informative words")
	}
	switch {
	case p.title.ModelNumberConflict:
		blockers = append(blockers, "model numbers in the titles differ")
	case p.title.NumbersDiffer:
		// A shared number, often the size, must not hide "8" against "9".
		blockers = append(blockers, "each title has a number the other lacks, so the model may differ")
	}
	// A product sold in one form has no size to confirm. The barcode must
	// then identify a single listing, and the titles must share more than
	// generic words, because nothing else separates it from a sibling product.
	switch {
	case p.result.Evidence.Size == SizeAgree:
	case !p.sizeless:
		blockers = append(blockers, "the size is not confirmed on both sides")
	case group.Listings != 1:
		blockers = append(blockers, "neither listing names a specific size and the barcode is on several listings")
	case !slices.ContainsFunc(p.title.Shared, isTitleModelWord):
		blockers = append(blockers, "neither listing names a specific size and the titles share only generic words")
	}
	return blockers
}

type Match struct {
	Private Identity
	Public  Listing
	Result  Result
}

// SortSuggestions orders suggestions strongest first. The public identity
// breaks ties so the order is deterministic.
//
// Title similarity comes before the brand's source: a listing that repeats
// the whole title but states its brand only in the title is a better
// suggestion than one with a brand attribute and two words in common.
func SortSuggestions(ms []Match) {
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := ms[i].Result, ms[j].Result
		switch {
		case a.barcodeRank != b.barcodeRank:
			return a.barcodeRank > b.barcodeRank
		case (a.Evidence.MatchedMPN != "") != (b.Evidence.MatchedMPN != ""):
			return a.Evidence.MatchedMPN != ""
		case a.sizeRank != b.sizeRank:
			return a.sizeRank > b.sizeRank
		case (a.brandRank > 0) != (b.brandRank > 0):
			return a.brandRank > 0
		case a.Evidence.TitleSimilarity != b.Evidence.TitleSimilarity:
			return a.Evidence.TitleSimilarity > b.Evidence.TitleSimilarity
		case a.brandRank != b.brandRank:
			return a.brandRank > b.brandRank
		case (len(a.Evidence.MatchedColourFamilies) > 0) != (len(b.Evidence.MatchedColourFamilies) > 0):
			return len(a.Evidence.MatchedColourFamilies) > 0
		case a.Evidence.CategoryOverlap != b.Evidence.CategoryOverlap:
			return a.Evidence.CategoryOverlap > b.Evidence.CategoryOverlap
		}
		return ms[i].Public.Identity.Less(ms[j].Public.Identity)
	})
}

func containsAny(set map[string]bool, xs []string) bool {
	for _, x := range xs {
		if set[x] {
			return true
		}
	}
	return false
}

func round2(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}
