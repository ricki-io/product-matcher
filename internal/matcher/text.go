package matcher

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

var accents = map[rune]string{
	'à': "a", 'â': "a", 'ä': "a", 'á': "a", 'ã': "a", 'å': "a",
	'ç': "c",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e",
	'î': "i", 'ï': "i", 'í': "i", 'ì': "i",
	'ô': "o", 'ö': "o", 'ó': "o", 'õ': "o", 'ò': "o",
	'ù': "u", 'û': "u", 'ü': "u", 'ú': "u",
	'ÿ': "y", 'ñ': "n", 'œ': "oe", 'æ': "ae", 'ß': "ss",
}

// Fold lowercases a string and removes the accents common in the catalogue
// languages, so "Randonnée" and "randonnee" compare equal.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if rep, ok := accents[r]; ok {
			b.WriteString(rep)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// TitleTokens returns the informative words of a title: accent-folded, without
// stopwords, keeping numbers because they are often model numbers.
func TitleTokens(title string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range splitWords(Fold(title)) {
		if seen[w] || stopwords[w] || (len(w) < 2 && !isDigits(w)) {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// brandTokens splits a brand into words. Apostrophes are removed, not split
// on, so "OVERSTIM'S" and "OVERSTIMS" are the same word.
func brandTokens(brand string) []string {
	s := strings.NewReplacer("'", "", "’", "", "`", "").Replace(Fold(brand))
	return splitWords(s)
}

// Generic brand words carry no brand identity: "Brooks Running" and "On Running"
// must not look related because of them.
func distinctiveBrandTokens(brand string) []string {
	all := brandTokens(brand)
	var out []string
	for _, t := range all {
		if !genericBrandWords[t] {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}

// IndexTokens are the words a listing is searchable by: brand and title
// together, because some stores only state the brand inside the title.
func IndexTokens(brand, title string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range append(brandTokens(brand), TitleTokens(title)...) {
		if len(w) < 2 || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// Brand returns a representative only if every supplied spelling is compatible
// with every other. Token containment is not transitive, so comparing only
// to the first spelling could hide two incompatible brands.
func (a SourceAttributes) Brand() string {
	for i, raw := range a.Brands {
		for _, other := range a.Brands[:i] {
			if CompareBrand(html.UnescapeString(raw), html.UnescapeString(other), "") != BrandMatch {
				return ""
			}
		}
	}
	if len(a.Brands) == 0 {
		return ""
	}
	return html.UnescapeString(a.Brands[0])
}

type BrandOutcome string

const (
	// BrandMatch: both listings supply a brand and one equals or contains the other.
	BrandMatch BrandOutcome = "match"
	// BrandInTitle: the public listing has no brand attribute but its title contains the private brand.
	BrandInTitle BrandOutcome = "found_in_title"
	// BrandUnequal: both supply a brand and neither contains the other.
	BrandUnequal BrandOutcome = "unequal"
	// BrandMissing: there is no brand to compare.
	BrandMissing   BrandOutcome = "missing"
	BrandAmbiguous BrandOutcome = "ambiguous"
)

// A short brand spelling can match two incompatible longer names. When a
// feed supplies several spellings, require them to agree across the pair.
func compareListingBrands(private, public Listing) BrandOutcome {
	if (private.Brand == "" && len(private.Attributes.Brands) > 1) || (public.Brand == "" && len(public.Attributes.Brands) > 1) {
		return BrandAmbiguous
	}
	outcome := CompareBrand(private.Brand, public.Brand, public.Title)
	if private.Brand == "" || public.Brand == "" || (len(private.Attributes.Brands) <= 1 && len(public.Attributes.Brands) <= 1) {
		return outcome
	}
	rightNames := brandSpellings(public)
	for _, left := range brandSpellings(private) {
		for _, right := range rightNames {
			if CompareBrand(left, right, "") != outcome {
				return BrandAmbiguous
			}
		}
	}
	return outcome
}

func brandSpellings(listing Listing) []string {
	if len(listing.Attributes.Brands) < 2 {
		return []string{listing.Brand}
	}
	names := make([]string, len(listing.Attributes.Brands))
	for i, raw := range listing.Attributes.Brands {
		names[i] = html.UnescapeString(raw)
	}
	return names
}

// CompareBrand compares the supplied brands. Whole-token containment counts as
// a match ("Hoka" / "Hoka One One"). Anything else with both brands present is
// unequal: without an alias table an unknown alias and a real contradiction
// look the same, so neither may support an automatic connection.
func CompareBrand(privateBrand, publicBrand, publicTitle string) BrandOutcome {
	a := distinctiveBrandTokens(privateBrand)
	if len(a) == 0 {
		return BrandMissing
	}
	b := distinctiveBrandTokens(publicBrand)
	if len(b) == 0 {
		if containsAll(toSet(splitWords(Fold(publicTitle))...), a) {
			return BrandInTitle
		}
		return BrandMissing
	}
	if strings.Join(a, "") == strings.Join(b, "") || containsAll(toSet(a...), b) || containsAll(toSet(b...), a) {
		return BrandMatch
	}
	return BrandUnequal
}

// TitleEvidence compares two titles once brand words are removed.
type TitleEvidence struct {
	privateWords []string
	publicWords  []string
	Shared       []string
	Similarity   float64 // Jaccard over informative tokens
	// ModelNumberConflict: both titles contain numbers and share none
	// ("Cross 12" / "Cross 4"). Clear enough to exclude a text-only pair.
	ModelNumberConflict bool
	// NumbersDiffer: each title contains a number the other lacks, even if
	// they also share one ("Clifton 8 EU 42" / "Clifton 9 EU 42"). Weaker,
	// because the extra numbers may be a year or a volume, but enough to stop
	// an automatic connection.
	NumbersDiffer bool
}

var numberRe = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

// CompareTitle compares titles after removing both brands' words, which are
// usually present in the public title and absent from the private one.
func CompareTitle(private, public Listing) TitleEvidence {
	drop := toSet(append(brandTokens(private.Brand), brandTokens(public.Brand)...)...)
	a := without(TitleTokens(private.Title), drop)
	b := without(TitleTokens(public.Title), drop)
	bset := toSet(b...)
	ev := TitleEvidence{privateWords: a, publicWords: b}
	for _, t := range a {
		if bset[t] {
			ev.Shared = append(ev.Shared, t)
		}
	}
	if union := len(a) + len(b) - len(ev.Shared); union > 0 {
		ev.Similarity = float64(len(ev.Shared)) / float64(union)
	}
	na, nb := titleNumbers(private.Title), titleNumbers(public.Title)
	onlyA, onlyB := countMissing(na, nb), countMissing(nb, na)
	ev.NumbersDiffer = onlyA > 0 && onlyB > 0
	ev.ModelNumberConflict = ev.NumbersDiffer && onlyA == len(na)
	return ev
}

// countMissing counts the members of a that b lacks.
func countMissing(a, b map[string]bool) int {
	n := 0
	for x := range a {
		if !b[x] {
			n++
		}
	}
	return n
}

// titleNumbers extracts numbers such as 4, 2.0 or 27,5 in a comparable form.
func titleNumbers(title string) map[string]bool {
	out := map[string]bool{}
	for _, n := range numberRe.FindAllString(title, -1) {
		n = strings.ReplaceAll(n, ",", ".")
		if strings.Contains(n, ".") {
			n = strings.TrimRight(strings.TrimRight(n, "0"), ".")
		}
		out[n] = true
	}
	return out
}

// CategoryOverlap is the Jaccard similarity of the words in two tag lists.
func CategoryOverlap(a, b string) float64 {
	ta, tb := TitleTokens(a), TitleTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	bset := toSet(tb...)
	shared := 0
	for _, t := range ta {
		if bset[t] {
			shared++
		}
	}
	return float64(shared) / float64(len(ta)+len(tb)-shared)
}

func toSet(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func containsAll(set map[string]bool, xs []string) bool {
	for _, x := range xs {
		if !set[x] {
			return false
		}
	}
	return len(xs) > 0
}

func without(xs []string, drop map[string]bool) []string {
	var out []string
	for _, x := range xs {
		if !drop[x] {
			out = append(out, x)
		}
	}
	return out
}
