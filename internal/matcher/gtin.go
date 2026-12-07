package matcher

import (
	"slices"
	"strings"
)

// Provenance says how much a barcode attribute key can be trusted.
type Provenance int

const (
	// ProvNone: the key is diagnostic only (EAN_INVALID) and is never evidence.
	ProvNone Provenance = iota
	// ProvInferred: the value was derived or scraped from a secondary source.
	ProvInferred
	// ProvExplicit: the source supplied the value as its barcode.
	ProvExplicit
)

func (p Provenance) String() string {
	switch p {
	case ProvExplicit:
		return "explicit"
	case ProvInferred:
		return "inferred"
	}
	return "none"
}

// barcodeKeys lists the attribute keys treated as barcodes, following the
// attribute glossary in the brief. REF, MPN and ASIN are deliberately absent:
// they are seller- or catalogue-scoped and are not used as identity here.
var barcodeKeys = map[string]Provenance{
	"EAN":            ProvExplicit,
	"EAN_":           ProvExplicit,
	"UPC":            ProvExplicit,
	"GOOGLE_EAN":     ProvInferred,
	"SEARCH_BOX_EAN": ProvInferred,
	"EAN_DEDUCTED":   ProvInferred,
	"EAN_FROM_REF":   ProvInferred,
	"EAN-FROM-HTML":  ProvInferred,
	"EAN_INVALID":    ProvNone,
}

func canonicalKey(key string) string {
	return strings.ToUpper(strings.TrimSpace(key))
}

func IsBarcodeKey(key string) bool {
	_, ok := barcodeKeys[canonicalKey(key)]
	return ok
}

func KeyProvenance(key string) Provenance {
	return barcodeKeys[canonicalKey(key)]
}

// NormalizeGTIN validates a GTIN-8/12/13/14 check digit and returns the value
// left-padded to 14 digits, the form used for every comparison.
func NormalizeGTIN(raw string) (string, bool) {
	d := strings.TrimSpace(raw)
	switch len(d) {
	case 8, 12, 13, 14:
	default:
		return "", false
	}
	sum, nonZero := 0, false
	for _, c := range d {
		if c < '0' || c > '9' {
			return "", false
		}
		if c != '0' {
			nonZero = true
		}
	}
	if !nonZero {
		return "", false
	}
	d = strings.Repeat("0", 14-len(d)) + d
	for i := 0; i < 13; i++ {
		n := int(d[i] - '0')
		if i%2 == 0 {
			n *= 3
		}
		sum += n
	}
	if (10-sum%10)%10 != int(d[13]-'0') {
		return "", false
	}
	return d, true
}

// GTINEvidence is one valid barcode on a listing with the weakest provenance
// among the keys that carry it.
type GTINEvidence struct {
	GTIN       string
	Provenance Provenance
	Keys       []string
}

// GTINs returns the valid barcodes on a listing.
//
//   - A value repeated under an explicit and an inferred key is one piece of
//     evidence and keeps the inferred provenance: adapters copy inferred
//     values into EAN.
//   - EAN_FROM_REF marks a barcode derived from the seller reference. Its
//     value is often the reference itself ("12345670FY"), with the derived
//     number stored under EAN. The barcode whose digits open that reference
//     becomes inferred. If none can be tied to it, every barcode on the
//     listing does, because any of them may be the derived one.
//   - A value that also appears under EAN_INVALID is dropped.
func (l Listing) GTINs() map[string]GTINEvidence {
	out := map[string]GTINEvidence{}
	rejected := map[string]bool{}
	var refMarkers []Barcode
	for _, b := range l.Barcodes {
		g, ok := NormalizeGTIN(b.Raw)
		if !ok {
			if canonicalKey(b.Key) == "EAN_FROM_REF" {
				refMarkers = append(refMarkers, b)
			}
			continue
		}
		prov := KeyProvenance(b.Key)
		if prov == ProvNone {
			rejected[g] = true
			continue
		}
		ev, seen := out[g]
		if !seen || prov < ev.Provenance {
			ev.Provenance = prov
		}
		ev.GTIN = g
		ev.Keys = appendUnique(ev.Keys, b.Key)
		out[g] = ev
	}
	for _, m := range refMarkers {
		digits := leadingDigits(m.Raw)
		linked := false
		for g := range out {
			if digits != "" && strings.TrimLeft(g, "0") == digits {
				linked = true
			}
		}
		for g, ev := range out {
			if linked && strings.TrimLeft(g, "0") != digits {
				continue
			}
			ev.Provenance = ProvInferred
			ev.Keys = appendUnique(ev.Keys, m.Key)
			out[g] = ev
		}
	}
	for g := range rejected {
		delete(out, g)
	}
	return out
}

// leadingDigits returns the digits a reference starts with, without leading
// zeros: "00987654326" gives "987654326", "12345670FY" gives "12345670".
func leadingDigits(ref string) string {
	ref = strings.TrimSpace(ref)
	end := 0
	for end < len(ref) && ref[end] >= '0' && ref[end] <= '9' {
		end++
	}
	return strings.TrimLeft(ref[:end], "0")
}

type SharedBarcode struct {
	GTIN        string
	Provenance  Provenance
	PrivateKeys []string
	PublicKeys  []string
}

// FindSharedBarcode returns the strongest barcode present on both listings.
// Its provenance is the weaker of the two sides.
func FindSharedBarcode(private, public Listing) (SharedBarcode, bool) {
	a, b := private.GTINs(), public.GTINs()
	var best SharedBarcode
	found := false
	for g, ea := range a {
		eb, ok := b[g]
		if !ok {
			continue
		}
		prov := min(ea.Provenance, eb.Provenance)
		if !found || prov > best.Provenance || (prov == best.Provenance && g < best.GTIN) {
			best = SharedBarcode{GTIN: g, Provenance: prov, PrivateKeys: ea.Keys, PublicKeys: eb.Keys}
			found = true
		}
	}
	return best, found
}

func explicitGTINs(l Listing) []string {
	var out []string
	for g, ev := range l.GTINs() {
		if ev.Provenance == ProvExplicit {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

func appendUnique(xs []string, x string) []string {
	if slices.Contains(xs, x) {
		return xs
	}
	return append(xs, x)
}
