package matcher

import (
	"regexp"
	"slices"
	"strings"
)

func oneClass(words []string, classes map[string]string) string {
	var class string
	for _, w := range words {
		if c := classes[w]; c != "" {
			if class != "" && class != c {
				return ""
			}
			class = c
		}
	}
	return class
}

type variantConflicts struct {
	reasons       []string
	typeAndWearer bool
}

func titleClassConflicts(a, b []string) variantConflicts {
	var conflicts variantConflicts
	check := func(label string, classes map[string]string) bool {
		left, right := oneClass(a, classes), oneClass(b, classes)
		if left != "" && right != "" && left != right {
			conflicts.reasons = append(conflicts.reasons, label+": "+left+" / "+right)
			return true
		}
		return false
	}
	check("different age groups", ageGroups)
	var wearerConflict bool
	if !containsAny(unisexWords, a) && !containsAny(unisexWords, b) {
		wearerConflict = check("different intended wearers", genderLabels)
	}
	typeConflict := check("different product types", productTypes)
	conflicts.typeAndWearer = typeConflict && wearerConflict
	return conflicts
}

// Some shoe catalogues suffix model names with M or W. Treat the suffix as
// wearer evidence only when the public footwear category corroborates it.
func footwearWearerConflict(privateWords []string, privateCategories string, public Listing) bool {
	title := splitWords(Fold(public.Title))
	if len(title) < 2 {
		return false
	}
	var wearer string
	switch title[len(title)-1] {
	case "m":
		wearer = "men"
	case "w":
		wearer = "women"
	default:
		return false
	}
	switch title[len(title)-2] {
	case "size", "taille", "width", "largeur", "m", "w":
		return false
	}

	category := TitleTokens(public.CategoryTags)
	if oneClass(category, productTypes) != "shoe" || oneClass(category, genderLabels) != wearer {
		return false
	}
	if containsAny(unisexWords, privateWords) || containsAny(unisexWords, title) ||
		containsAny(unisexWords, category) || containsAny(unisexWords, TitleTokens(privateCategories)) {
		return false
	}
	// A full wearer label in the public title takes precedence over a suffix.
	for _, word := range title {
		if label := genderLabels[word]; label != "" && label != wearer {
			return false
		}
	}
	privateWearer := oneClass(privateWords, genderLabels)
	return privateWearer != "" && privateWearer != wearer
}

// Require a model-like word among the store's distinctive shared words. When
// size is unconfirmed, a partial model name is too weak to put before a reviewer.
func modelSupport(title TitleEvidence, distinctive map[string]bool) (anchored, complete bool) {
	shared := toSet(title.Shared...)
	complete = true
	for _, w := range title.privateWords {
		if productTypes[w] != "" || ageGroups[w] != "" || colourFamilies[w] != "" || descriptiveWords[w] || isDigits(w) {
			continue
		}
		if !shared[w] {
			complete = false
		} else if distinctive[w] {
			anchored = true
		}
	}
	return anchored, complete
}

func isVariantWord(word string) bool {
	return productTypes[word] != "" || ageGroups[word] != "" || genderLabels[word] != "" ||
		unisexWords[word] || colourFamilies[word] != ""
}

func isModelWord(word string) bool {
	return !isVariantWord(word) && !descriptiveWords[word] && !isDigits(word) &&
		!alphaRe.MatchString(word) && !oneSizeWords[word]
}

// A region label can accompany a numeric size and carries no model identity.
func isTitleModelWord(word string) bool {
	return word != "eu" && word != "us" && word != "uk" && isModelWord(word)
}

// TitleModelWords supplies potential search anchors, excluding brand words.
func TitleModelWords(l Listing) map[string]bool {
	words := map[string]bool{}
	for _, word := range without(TitleTokens(l.Title), toSet(brandTokens(l.Brand)...)) {
		if isTitleModelWord(word) {
			words[word] = true
		}
	}
	return words
}

// For a barcode seen once, a missing model is inconclusive. Two titles that
// both name a model but share only words such as "shoes" or "XL" need review.
func modelWordsDisagree(title TitleEvidence) bool {
	return !slices.ContainsFunc(title.Shared, isTitleModelWord) &&
		slices.ContainsFunc(title.privateWords, isTitleModelWord) && slices.ContainsFunc(title.publicWords, isTitleModelWord)
}

// A reused barcode needs independent title evidence. Ignore differences in
// type, audience and colour wording (checked separately), but require both
// titles to agree on the remaining words, including model suffixes and numbers.
func titlesConfirmModel(title TitleEvidence, distinctive map[string]bool) bool {
	shared := toSet(title.Shared...)
	hasModelWord := false
	for _, words := range [][]string{title.privateWords, title.publicWords} {
		for _, word := range words {
			if isVariantWord(word) {
				continue
			}
			if !shared[word] {
				return false
			}
			if isModelWord(word) && (distinctive == nil || distinctive[word]) {
				hasModelWord = true
			}
		}
	}
	return hasModelWord
}

// Some feeds put "Homme L" or "Size XL" at the end of a title. Use that
// narrow convention only to flag a contradiction; it cannot confirm a size.
var titleAlphaSize = regexp.MustCompile(`(?:^|\s)(?:taille|size|homme|femme|enfant)\s+(xxxl|xxl|xl|xs|xxs|s|m|l)$`)

func titleSizeConflict(privateSize Size, publicTitle string) bool {
	m := titleAlphaSize.FindStringSubmatch(strings.TrimSpace(Fold(publicTitle)))
	if len(m) == 0 {
		return false
	}
	outcome, _ := CompareSize(privateSize, ParseSize(m[1]))
	return outcome == SizeConflict
}

// Some stores append a separate offer-size field to the product name. Read
// only a whole final field, so a model number or a partial range cannot become
// a size. An unlabelled number could be a model version. An alpha size or a
// number with a regional label is less ambiguous.
var titleFields = regexp.MustCompile(`,\s+|\s+-\s+|\s+in\s+|\(`)

func finalTitleSize(title string) (Size, bool) {
	fields := titleFields.Split(Fold(title), -1)
	if len(fields) < 2 {
		return Size{}, false
	}
	last := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(fields[len(fields)-1]), ")"))
	size := ParseSize(last)
	if size.Kind != SizeKnown {
		return Size{}, false
	}
	if bare, ok := parseWhole(strings.ReplaceAll(last, ",", ".")); ok && bare.Class != "alpha" {
		return Size{}, false
	}
	// A list or range of sizes does not identify a single offer size.
	for _, field := range fields[:len(fields)-1] {
		words := strings.Fields(strings.Trim(field, " )"))
		for n := 1; n <= min(2, len(words)); n++ {
			previous := ParseSize(strings.Join(words[len(words)-n:], " "))
			if previous.Kind == SizeKnown && previous.Class == size.Class {
				return Size{}, false
			}
		}
	}
	return size, true
}

func finalTitleSizeConflict(private Size, title string) bool {
	size, ok := finalTitleSize(title)
	if !ok {
		return false
	}
	outcome, _ := CompareSize(private, size)
	return outcome == SizeConflict
}

// statesNoSize reports whether a listing names no specific size: its subtitle
// is empty or says one-size, and its title does not end in a size either.
func statesNoSize(l Listing) bool {
	if kind := ParseSize(l.SubTitle).Kind; kind != SizeAbsent && kind != SizeOne {
		return false
	}
	if _, ok := finalTitleSize(l.Title); ok {
		return false
	}
	return !titleAlphaSize.MatchString(strings.TrimSpace(Fold(l.Title)))
}

// In the private feed REF can append local colour and size codes, so the
// complete public MPN must open it, under the same supplied brand.
func sharesModelRef(private, public Listing) bool {
	return public.ModelRef != "" && private.Brand != "" &&
		strings.EqualFold(private.Brand, public.Brand) &&
		strings.HasPrefix(private.ModelRef, public.ModelRef)
}

// NormalizeModelRef accepts compact alphanumeric style codes containing both
// letters and digits. Pure numbers, URLs, HTML and composite lists are rejected.
func NormalizeModelRef(raw string) string {
	var code strings.Builder
	var letter, digit bool
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= 'a' && r <= 'z':
			r -= 'a' - 'A'
			letter = true
		case r >= 'A' && r <= 'Z':
			letter = true
		case r >= '0' && r <= '9':
			digit = true
		case r == '-' || r == ' ':
			continue
		default:
			return ""
		}
		code.WriteRune(r)
	}
	if !letter || !digit || code.Len() < 6 || code.Len() > 40 {
		return ""
	}
	return code.String()
}
