package matcher

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// SizeKind classifies what a subtitle says about the variant's size.
type SizeKind int

const (
	// SizeAbsent: the subtitle is empty. The listing states nothing.
	SizeAbsent SizeKind = iota
	// SizeOne: the listing states it comes in a single size (TU, Unique, One Size).
	SizeOne
	// SizeKnown: a size in a format this prototype understands.
	SizeKnown
	// SizeUnknown: there is text, but it is not a size format we can compare.
	SizeUnknown
)

type Size struct {
	Kind SizeKind
	// Value is the canonical form of a known size: "xl", "42.5", "43 1/3".
	Value string
	// Class separates size systems that must not be compared with each other:
	// "alpha" (S, M, XL), "eu" (16-59, shoes and clothing), "small" (under 16,
	// typically US or UK sizes) and "height" (60 and above, children's cm sizes).
	Class string
	// Embedded holds sizes found as whole tokens inside a longer subtitle such
	// as "Noir XS". They are weaker than a subtitle that is only a size.
	Embedded []Size
	Raw      string
}

func (s Size) String() string {
	switch s.Kind {
	case SizeAbsent:
		return "(none)"
	case SizeOne:
		return "one size"
	}
	return s.Raw
}

var (
	alphaRe = regexp.MustCompile(`^(\d)?(x{0,3})(s|m|l)$`)
	intRe   = regexp.MustCompile(`^(\d{1,3})$`)
	decRe   = regexp.MustCompile(`^(\d{1,3})\.(\d)$`)
	halfRe  = regexp.MustCompile(`^(\d{1,2})[ .]?1/2$`)
	thirdRe = regexp.MustCompile(`^(\d{1,2})[ .]?([12])/3$`)
	spaceRe = regexp.MustCompile(`\s+`)
)

var oneSizeWords = toSet("tu", "unique", "onesize", "tailleunique")

func ParseSize(subtitle string) Size {
	raw := strings.TrimSpace(subtitle)
	if raw == "" {
		return Size{Kind: SizeAbsent}
	}
	s := spaceRe.ReplaceAllString(strings.ReplaceAll(Fold(raw), ",", "."), " ")
	if sz, ok := parseLabelledSize(s); ok {
		sz.Raw = raw
		return sz
	}
	return Size{Kind: SizeUnknown, Raw: raw, Embedded: embeddedSizes(s)}
}

// A regional label identifies the numeric system. "Taille" only introduces the size.
func parseLabelledSize(s string) (Size, bool) {
	s = strings.TrimPrefix(s, "taille ")
	for _, system := range []string{"eu", "uk", "us"} {
		value, prefixed := strings.CutPrefix(s, system)
		if !prefixed {
			var suffixed bool
			value, suffixed = strings.CutSuffix(s, system)
			if !suffixed {
				continue
			}
		}
		sz, ok := parseWhole(strings.TrimSpace(value))
		if !ok || sz.Kind != SizeKnown || sz.Class == "alpha" {
			return Size{}, false
		}
		sz.Class = system
		return sz, true
	}
	return parseWhole(s)
}

// parseWhole parses a normalised string that is nothing but a size.
func parseWhole(s string) (Size, bool) {
	if oneSizeWords[strings.NewReplacer(" ", "", ".", "").Replace(s)] {
		return Size{Kind: SizeOne}, true
	}
	if m := alphaRe.FindStringSubmatch(s); m != nil {
		digit, xs, base := m[1], len(m[2]), m[3]
		n := xs
		if digit != "" {
			if xs != 1 {
				return Size{}, false
			}
			n, _ = strconv.Atoi(digit)
		}
		if base == "m" && n > 0 {
			return Size{}, false
		}
		v := base
		switch {
		case n == 1:
			v = "x" + base
		case n > 1:
			v = fmt.Sprintf("%dx%s", n, base)
		}
		return Size{Kind: SizeKnown, Value: v, Class: "alpha"}, true
	}
	if m := thirdRe.FindStringSubmatch(s); m != nil {
		return numeric(m[1], " "+m[2]+"/3"), true
	}
	if m := halfRe.FindStringSubmatch(s); m != nil {
		return numeric(m[1], ".5"), true
	}
	if m := decRe.FindStringSubmatch(s); m != nil {
		switch m[2] {
		case "0":
			return numeric(m[1], ""), true
		case "3":
			return numeric(m[1], " 1/3"), true
		case "6", "7":
			return numeric(m[1], " 2/3"), true
		}
		return numeric(m[1], "."+m[2]), true
	}
	if m := intRe.FindStringSubmatch(s); m != nil {
		return numeric(m[1], ""), true
	}
	return Size{}, false
}

func numeric(whole, frac string) Size {
	n, _ := strconv.Atoi(whole)
	class := "height"
	switch {
	case n < 16:
		class = "small"
	case n < 60:
		class = "eu"
	}
	return Size{Kind: SizeKnown, Value: strconv.Itoa(n) + frac, Class: class}
}

// embeddedSizes looks for a size as a whole token inside a longer subtitle.
// Letter sizes and one-size markers are accepted anywhere ("Noir XS",
// "| Purple Dusk | TU |"). A number is only accepted when its format marks it
// as a size: a fraction ("49 1/3"), an "EU" suffix, or a pair in two size
// systems ("39 - 6"). Any other bare number in a longer subtitle could be
// anything, so it stays unknown.
func embeddedSizes(s string) []Size {
	// "39 - 6", "43 1/3 - 10.5": one size in two systems, EU first, then the
	// brand's own US or UK size. Only the EU number is read: whether "6" is
	// US or UK depends on the brand, so it cannot be compared across stores.
	// A range inside one system ("28 - 35") is not a size pair.
	if a, b, ok := strings.Cut(s, " - "); ok {
		sa, okA := parseWhole(strings.TrimSpace(a))
		sb, okB := parseWhole(strings.TrimSpace(b))
		if okA && okB && sa.Kind == SizeKnown && sb.Kind == SizeKnown && sa.Class == "eu" && sb.Class == "small" {
			return []Size{sa}
		}
	}
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '|' || r == '(' || r == ')' || r == ';'
	})
	var out []Size
	seen := map[string]bool{}
	add := func(sz Size) {
		key := sz.Class + ":" + sz.Value
		if !seen[key] {
			seen[key] = true
			out = append(out, sz)
		}
	}
	for i := 0; i < len(fields); i++ {
		if i+1 < len(fields) {
			if sz, ok := parseWhole(fields[i] + " " + fields[i+1]); ok && sz.Kind == SizeKnown && sz.Class != "alpha" {
				add(sz)
				i++
				continue
			}
		}
		sz, ok := parseWhole(fields[i])
		if !ok {
			continue
		}
		followedByEU := i+1 < len(fields) && fields[i+1] == "eu"
		isFraction := strings.Contains(fields[i], "/")
		if sz.Kind == SizeOne || sz.Class == "alpha" || followedByEU || isFraction {
			add(sz)
		}
	}
	return out
}

type SizeOutcome string

const (
	SizeAgree          SizeOutcome = "agree"
	SizeConflict       SizeOutcome = "conflict"
	SizeUnknownOutcome SizeOutcome = "unknown"
)

// CompareSize compares two parsed subtitles.
//
//   - agree: both listings state the same size, in any supported notation, or
//     the same unrecognised text made only of numbers and letter sizes.
//   - conflict: both state a size in the same system and the sizes differ.
//   - unknown: everything else, including a size missing on one side. Missing
//     evidence is never read as agreement.
func CompareSize(a, b Size) (SizeOutcome, string) {
	desc := fmt.Sprintf("%s / %s", a, b)
	switch {
	case a.Kind == SizeAbsent && b.Kind == SizeAbsent:
		return SizeUnknownOutcome, "neither listing states a size"
	case a.Kind == SizeAbsent || b.Kind == SizeAbsent:
		return SizeUnknownOutcome, "size missing on one side: " + desc
	case a.Kind == SizeOne && b.Kind == SizeOne:
		return SizeAgree, "both are one-size"
	case a.Kind == SizeKnown && b.Kind == SizeKnown:
		if a.Class == b.Class && a.Value == b.Value {
			return SizeAgree, desc
		}
		if a.Class == b.Class {
			return SizeConflict, desc
		}
		return SizeUnknownOutcome, "different size systems: " + desc
	case a.Kind == SizeUnknown && b.Kind == SizeUnknown:
		if compact(a.Raw) != compact(b.Raw) {
			return SizeUnknownOutcome, "unrecognised size text: " + desc
		}
		// The same text on both sides only confirms a size if it reads as one.
		// "9/10A" or "L/XL" does; "Noir" confirms a colour and says nothing
		// about the size.
		if looksLikeSize(a.Raw) {
			return SizeAgree, desc
		}
		return SizeUnknownOutcome, "same text on both sides, but it does not state a size: " + desc
	case a.Kind == SizeUnknown:
		return compareEmbedded(b, a, desc)
	case b.Kind == SizeUnknown:
		return compareEmbedded(a, b, desc)
	}
	// One size against a specific size: the stores describe the variant differently.
	return SizeUnknownOutcome, "one-size against a specific size: " + desc
}

// compareEmbedded compares a clean size with a longer subtitle that contains
// size tokens. Only a subtitle that names one size in the clean size's system
// can confirm it: "M XL" or "FR : M (Taille Fabricant : 2XL)" names two, and
// neither is known to be the variant.
func compareEmbedded(clean, long Size, desc string) (SizeOutcome, string) {
	var sameSystem []Size
	for _, e := range long.Embedded {
		if e.Kind == clean.Kind && e.Class == clean.Class {
			sameSystem = append(sameSystem, e)
		}
	}
	if len(sameSystem) > 1 {
		return SizeUnknownOutcome, "several sizes in one subtitle: " + desc
	}
	if len(sameSystem) == 1 && sameSystem[0].Value == clean.Value {
		return SizeAgree, desc
	}
	if len(long.Embedded) == 1 && clean.Kind == SizeKnown && long.Embedded[0].Kind == SizeKnown && long.Embedded[0].Class == clean.Class {
		return SizeConflict, desc
	}
	return SizeUnknownOutcome, "unrecognised size text: " + desc
}

func compact(s string) string {
	return strings.Join(splitWords(Fold(s)), "")
}

// looksLikeSize reports whether an unrecognised subtitle is made only of
// numbers, letter sizes and single-letter unit marks: "39-41", "9/10A",
// "9/10 A", "30/32", "L/XL". A subtitle with any other word in it ("Noir",
// "Black 001") is not treated as a size.
func looksLikeSize(raw string) bool {
	words := splitWords(Fold(raw))
	for _, w := range words {
		if len(w) == 1 || strings.ContainsAny(w, "0123456789") {
			continue
		}
		if sz, ok := parseWhole(w); !ok || sz.Class != "alpha" {
			return false
		}
	}
	return len(words) > 0
}

// groupLabel is the size as counted inside a barcode group. Only a size the
// listing itself states in a recognised format counts.
func (s Size) groupLabel() (string, bool) {
	switch s.Kind {
	case SizeKnown:
		return s.Class + ":" + s.Value, true
	case SizeOne:
		return "one", true
	}
	return "", false
}

// Some feeds encode the shade and offer size in two pipe-delimited fields.
// A plain numeric final field only contributes to text suggestions when the
// trusted listing also has a comparable EU size.
var shadeField = regexp.MustCompile(`^[\p{L}][\p{L} /'-]*$`)

func pipeOfferSize(subtitle string) (Size, bool) {
	fields := strings.Split(strings.TrimSpace(subtitle), "|")
	if len(fields) != 4 || fields[0] != "" || fields[3] != "" {
		return Size{}, false
	}
	shade := strings.TrimSpace(fields[1])
	if !shadeField.MatchString(shade) || len(embeddedSizes(Fold(shade))) > 0 {
		return Size{}, false
	}
	size := ParseSize(fields[2])
	return size, size.Kind == SizeKnown && size.Class == "eu"
}
