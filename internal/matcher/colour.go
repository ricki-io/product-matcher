package matcher

import (
	"cmp"
	"html"
	"regexp"
	"slices"
	"strings"
)

var slashLabels = regexp.MustCompile(`\d?\p{L}+(?:\s*/\s*\d?\p{L}+)+`)

// A slash between words can introduce another shade. Abstain if any of
// those words is unfamiliar, unless the entire label is an alpha size
// range such as L/XL. Numeric fractions in shoe sizes are unaffected.
func hasUnknownSlashLabel(text string) bool {
	if !strings.Contains(text, "/") {
		return false
	}
	for _, list := range slashLabels.FindAllString(text, -1) {
		allColours, allSizes := true, true
		for part := range strings.SplitSeq(list, "/") {
			part = strings.TrimSpace(part)
			allColours = allColours && colourFamilies[part] != ""
			size, ok := parseWhole(part)
			allSizes = allSizes && ok && size.Class == "alpha"
		}
		if !allColours && !allSizes {
			return true
		}
	}
	return false
}

// statedColours returns the colour families a listing names, or nil when it
// is multicolour or uses a shade we cannot read. The brand's own words are
// skipped: Black Diamond is not a black product.
func statedColours(listing Listing, brand string) []string {
	brandWords := splitWords(Fold(brand))
	var colours []string
	for _, field := range []string{listing.Title, listing.SubTitle} {
		field = Fold(field)
		if hasUnknownSlashLabel(field) {
			return nil
		}
		words := splitWords(field)
		for len(words) > 0 {
			if len(brandWords) > 0 && len(words) >= len(brandWords) && slices.Equal(words[:len(brandWords)], brandWords) {
				words = words[len(brandWords):]
				continue
			}
			word := words[0]
			words = words[1:]
			if multicolourWords[word] {
				return nil
			}
			if family := colourFamilies[word]; family != "" {
				colours = appendUnique(colours, family)
			}
		}
	}
	slices.Sort(colours)
	return colours
}

// ColourConflict holds the colours each side states when they contradict.
type ColourConflict struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

// A shorter description can omit an accent colour. Flag a contradiction only
// when both listings name a family absent from the other listing.
func compareColours(private, public Listing) (conflict *ColourConflict, matchedAttributes []string) {
	// A public listing may state its brand only in the title.
	left := statedColours(private, private.Brand)
	right := statedColours(public, cmp.Or(public.Brand, private.Brand))
	l, r := toSet(left...), toSet(right...)
	if countMissing(l, r) > 0 && countMissing(r, l) > 0 {
		return &ColourConflict{Private: strings.Join(left, "/"), Public: strings.Join(right, "/")}, nil
	}

	// Compare each source separately. Combining all colours first can hide a
	// direct contradiction between two explicit attributes behind title words.
	privateAttr := attributeColours(private.Attributes.Colours)
	publicAttr := attributeColours(public.Attributes.Colours)
	for _, pair := range [][2][]string{{privateAttr, publicAttr}, {privateAttr, right}, {left, publicAttr}} {
		a, b := pair[0], pair[1]
		if len(a) > 0 && len(b) > 0 && !containsAny(toSet(a...), b) {
			return &ColourConflict{Private: strings.Join(a, "/"), Public: strings.Join(b, "/")}, nil
		}
	}
	if len(privateAttr) > 0 && slices.Equal(privateAttr, publicAttr) {
		return nil, privateAttr
	}
	return nil, nil
}

// A structured palette is comparable only when every shade is recognised.
// Unknown values stay visible in the source attributes for review.
func attributeColours(raw []string) []string {
	var colours []string
	for _, value := range raw {
		words := splitWords(Fold(html.UnescapeString(value)))
		if len(words) == 0 {
			return nil
		}
		hasColour := false
		for _, word := range words {
			if colourJoiners[word] {
				continue
			}
			family := colourFamilies[word]
			if family == "" {
				return nil
			}
			colours = appendUnique(colours, family)
			hasColour = true
		}
		if !hasColour {
			return nil
		}
	}
	slices.Sort(colours)
	return colours
}
