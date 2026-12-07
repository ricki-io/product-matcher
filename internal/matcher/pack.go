package matcher

import (
	"regexp"
	"strconv"
	"strings"
)

// PackConflict compares counts expressed in the same unit. A pair is a
// saleable unit in its own right; a count of pieces cannot be compared to it.
type PackConflict struct {
	Private int    `json:"private"`
	Public  int    `json:"public"`
	Unit    string `json:"unit"`
}

type packQuantity struct {
	count int
	unit  string
}

const packPrefix = `(?:pack of|pack de|paquete de|lot de)`
const countNoun = `(?:pairs?|paires?|par|pares|units?|unites?|unidad(?:es)?|pieces?|piezas?)`

const countRange = `\b[0-9]+\s*(?:[-–—/]|to|or|ou|a|o)\s*[0-9]+\b`

var (
	packFields = regexp.MustCompile(`\s+[-–—]\s+|,\s+|[|();]`)
	packRange  = regexp.MustCompile(packPrefix + `\s+` + countRange + `|` + countRange + `(?:[ -]?pack|\s+` + countNoun + `)\b`)
	// Multiple options or nested bundles do not identify one sale quantity.
	ambiguousPack = regexp.MustCompile(`\b(?:or|ou|o)\b|\b[0-9]+\s*[x×]\s*(?:[0-9]+|pack|lot|paquete)`)
	// "Pack of 3 pairs" can be part of a title. A bare "3 pairs" must be
	// a separate field so an unrelated number in a model name stays harmless.
	explicitPack = regexp.MustCompile(`\b` + packPrefix + `\s+([1-9][0-9]{0,3})(?:\s+(` + countNoun + `))?$`)
	singlePack   = regexp.MustCompile(`\b(?:single|one|un|une|una)\s+(` + countNoun + `)$`)
	countedPack  = regexp.MustCompile(`^([1-9][0-9]{0,3})\s+(` + countNoun + `)$`)
	numberedPack = regexp.MustCompile(`(?:^|\s)([1-9][0-9]{0,3})[ -]pack$`)
)

func packUnit(word string) string {
	switch word {
	case "pair", "pairs", "paire", "paires", "par", "pares":
		return "pair"
	}
	return "item"
}

// "Lot de 3 paires de chaussettes" states the same unit as "3 pairs".
var namedContents = regexp.MustCompile(`\b(` + countNoun + `)\s+(?:of|de)\s+\p{L}`)

func parsePackField(field string) packQuantity {
	if bound := namedContents.FindStringSubmatchIndex(field); bound != nil {
		field = field[:bound[3]]
	}
	if m := singlePack.FindStringSubmatch(field); m != nil {
		return packQuantity{1, packUnit(m[1])}
	}
	m := explicitPack.FindStringSubmatch(field)
	if m == nil {
		m = countedPack.FindStringSubmatch(field)
	}
	if m != nil {
		count, _ := strconv.Atoi(m[1])
		return packQuantity{count, packUnit(m[2])}
	}
	if m := numberedPack.FindStringSubmatch(field); m != nil {
		count, _ := strconv.Atoi(m[1])
		return packQuantity{count, "item"}
	}
	return packQuantity{}
}

func statedPack(l Listing) packQuantity {
	var found packQuantity
	for _, text := range []string{l.Title, l.SubTitle} {
		text = Fold(text)
		if packRange.MatchString(text) || ambiguousPack.MatchString(text) {
			continue
		}
		for _, field := range packFields.Split(text, -1) {
			q := parsePackField(strings.TrimSpace(field))
			if q.count == 0 {
				continue
			}
			if found.count != 0 && found != q {
				return packQuantity{}
			}
			found = q
		}
	}
	return found
}

func conflictingPacks(private, public Listing) *PackConflict {
	a := statedPack(private)
	if a.count == 0 {
		return nil
	}
	b := statedPack(public)
	if a.unit != b.unit || a.count == b.count {
		return nil
	}
	return &PackConflict{Private: a.count, Public: b.count, Unit: a.unit}
}
