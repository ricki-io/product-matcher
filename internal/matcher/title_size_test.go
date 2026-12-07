package matcher

import "testing"

func TestTextSuggestionUsesFinalOfferSize(t *testing.T) {
	for _, tc := range []struct {
		title, privateSize string
		want               Decision
	}{
		{"Ridge Trail in EU 41", "42", Excluded},
		{"Ridge Trail, 41 EU", "42", Excluded},
		{"Ridge Trail 8 US (41 EU)", "42", Excluded},
		{"Ridge Trail - XS", "XL", Excluded},
		{"Ridge Trail, M", "M", Suggestion},
		{"Ridge Trail, EU 41", "US 8", Suggestion},
		{"Ridge Trail - 41", "42", Suggestion},
		{"Ridge Trail 40 - 42 EU", "41", Suggestion},
		{"Ridge Trail, 40 EU, 42 EU", "41", Suggestion},
		{"Ridge Trail 40 EU, 42 EU", "40", Suggestion},
	} {
		t.Run(tc.title, func(t *testing.T) {
			private := Listing{Title: "Ridge Trail", Brand: "Nordvik", SubTitle: tc.privateSize}
			public := Listing{Title: tc.title, Brand: "Nordvik"}
			result := Compare(private, public, StoreEvidence{DistinctiveWords: toSet("ridge")})
			if result.Decision != tc.want {
				t.Fatalf("got %s, want %s: %v", result.Decision, tc.want, result.Reasons)
			}
		})
	}
}

func TestDelimitedOfferSizeOnlySupportsTextSuggestions(t *testing.T) {
	private := privateGlove("40,5")
	private.Title = "Ridge Trail Shoes"
	for _, tc := range []struct {
		subtitle string
		want     SizeOutcome
	}{
		{"| Seedling Ivory | 40.5 |", SizeAgree},
		{"| Seedling Ivory | 39 |", SizeConflict},
		{"| Seedling Ivory | 7 US |", SizeUnknownOutcome},
		{"| Seedling Ivory | 39-41 |", SizeUnknownOutcome},
		{"| 39 | 40.5 |", SizeUnknownOutcome},
		{"| Seedling | Ivory | 40.5 |", SizeUnknownOutcome},
		{"Model 40.5", SizeUnknownOutcome},
	} {
		t.Run(tc.subtitle, func(t *testing.T) {
			public := publicGlove(tc.subtitle)
			public.Title = private.Title
			r := compare(private, public, oneListing)
			if r.Evidence.Size != tc.want || (r.Decision == Excluded) != (tc.want == SizeConflict) {
				t.Fatalf("unexpected text result: %+v", r)
			}
		})
	}
	public := publicGlove("| Seedling Ivory | 40.5 |", Barcode{"EAN", gtinGloveXL})
	public.Title = private.Title
	if r := compare(private, public, oneListing); r.Decision != Suggestion || r.Evidence.Size != SizeUnknownOutcome {
		t.Fatalf("pipe field used to confirm a barcode: %+v", r)
	}
}
