package matcher

import (
	"strings"
	"testing"
)

func TestComparablePackQuantities(t *testing.T) {
	for _, tc := range []struct {
		private, public string
		want            *PackConflict
	}{
		{"Ridge Socks - Single Pair", "Ridge Socks - Pack of 3 Pairs", &PackConflict{1, 3, "pair"}},
		{"Ridge Socks (une paire)", "Ridge Socks lot de 3 paires", &PackConflict{1, 3, "pair"}},
		{"Ridge Socks - 2 pares", "Ridge Socks paquete de 3 pares", &PackConflict{2, 3, "pair"}},
		{"Ridge Grips - 2-pack", "Ridge Grips pack of 4", &PackConflict{2, 4, "item"}},
		{"Ridge Socks 39-41 - single pair", "Ridge Socks 39-41 - pack of 3 pairs", &PackConflict{1, 3, "pair"}},
		{"Single pair of socks", "Lot de 3 paires de chaussettes", &PackConflict{1, 3, "pair"}},
		{"Ridge Socks (1 pair)", "Ridge Socks - une paire", nil},
		{"Ridge Socks (single pair)", "Ridge Socks (2 pieces)", nil},
		{"Ridge Socks", "Ridge Socks (pack of 3)", nil},
		{"Ridge Socks (1 pair)", "Ridge Socks 2 - 3 pairs", nil},
		{"Ridge Socks (1 pair)", "Ridge Socks (2 pairs) (3 pairs)", nil},
		{"Ridge Socks (1 pair)", "Ridge Socks 2 x pack of 3 pairs", nil},
		{"Ridge Socks (1 pair)", "Ridge Socks pack of 2 or pack of 3 pairs", nil},
		{"Ridge Bottle - 1 unit", "Ridge Bottle 3 x 500 ml", nil},
	} {
		t.Run(tc.private+" vs "+tc.public, func(t *testing.T) {
			got := conflictingPacks(Listing{Title: tc.private}, Listing{Title: tc.public})
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPackConflictBlocksBarcodeConnection(t *testing.T) {
	private, public := privateGlove("M"), publicGlove("M", Barcode{"EAN", gtinGloveXL})
	private.Title, public.Title = "Ridge Socks - Single Pair", "Ridge Socks - Pack of 3 Pairs"
	r := compare(private, public, oneListing)
	if r.Decision != Suggestion || r.Evidence.PackConflict == nil || !strings.Contains(strings.Join(r.Reasons, " "), "pack quantities differ") {
		t.Fatalf("expected a flagged suggestion: %+v", r)
	}
	public.Title = "Ridge Socks - Single Pair"
	if r := compare(private, public, oneListing); r.Decision != Connection {
		t.Fatalf("matching packs: %+v", r)
	}
	public.Barcodes = nil
	public.Title = "Ridge Socks - Pack of 3 Pairs"
	if r := compare(private, public, oneListing); r.Decision != Excluded {
		t.Fatalf("different packs on text alone: %+v", r)
	}
}
