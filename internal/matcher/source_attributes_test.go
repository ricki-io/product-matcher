package matcher

import (
	"slices"
	"strings"
	"testing"
)

func TestSourceBrands(t *testing.T) {
	for _, tt := range []struct {
		name            string
		private, public []string
		want            Decision
	}{
		{"case aliases", []string{"NORDVIK", "Nordvik"}, []string{"Nordvik"}, Connection},
		{"private conflict", []string{"Nordvik", "Othermaker"}, []string{"Nordvik"}, Suggestion},
		{"public conflict", []string{"Nordvik"}, []string{"Nordvik", "Othermaker"}, Suggestion},
		{"a short alias cannot hide incompatible longer names", []string{"Nordvik"}, []string{"Nordvik", "Nordvik Alpine", "Nordvik Ocean"}, Suggestion},
		{"longer spellings disagree across stores", []string{"Nordvik", "Nordvik Alpine"}, []string{"Nordvik", "Nordvik Ocean"}, Suggestion},
		{"compatible longer spellings", []string{"Nordvik", "Nordvik Alpine"}, []string{"Nordvik Alpine"}, Connection},
	} {
		t.Run(tt.name, func(t *testing.T) {
			private, public := privateGlove("XL"), publicGlove("XL", Barcode{"EAN", gtinGloveXL})
			private.Attributes.Brands, public.Attributes.Brands = tt.private, tt.public
			got := compare(private, public, oneListing)
			if got.Decision != tt.want {
				t.Fatalf("got %s, want %s: %v", got.Decision, tt.want, got.Reasons)
			}
			if tt.want == Suggestion && (got.Evidence.Brand != BrandAmbiguous || !strings.Contains(strings.Join(got.Reasons, " "), "conflicting #brand#")) {
				t.Errorf("ambiguous brands missing from explanation: %+v", got)
			}
		})
	}
}

func TestStructuredPaletteRanksTextSuggestions(t *testing.T) {
	private, public := privateGlove("XL"), publicGlove("XL")
	private.Title, public.Title = "Nordvik Summit Ridge", "Nordvik Summit Ridge"
	private.Attributes.Colours = []string{"rouge et blanc"}
	var matches []Match
	for _, tt := range []struct {
		code    string
		colours []string
		want    []string
	}{
		{"A", nil, nil},
		{"B", []string{"red"}, nil},
		{"C", []string{"red/mystery"}, nil},
		{"D", []string{"bianco e rosso"}, []string{"red", "white"}},
	} {
		public.Code, public.Attributes.Colours = tt.code, tt.colours
		result := compare(private, public, BarcodeGroup{})
		if result.Decision != Suggestion || !slices.Equal(result.Evidence.MatchedColourFamilies, tt.want) {
			t.Fatalf("palette %v: got %s with %v", tt.colours, result.Decision, result.Evidence.MatchedColourFamilies)
		}
		matches = append(matches, Match{Public: public, Result: result})
	}
	SortSuggestions(matches)
	if matches[0].Public.Code != "D" {
		t.Fatalf("expected the matching structured palette first, got %s", matches[0].Public.Code)
	}
}

func TestStructuredColourConflict(t *testing.T) {
	for _, tt := range []struct {
		name            string
		private, public []string
		want            Decision
	}{
		{"known aliases", []string{"Blue"}, []string{"Bleu"}, Connection},
		{"explicit disjoint colours", []string{"Red"}, []string{"Blue"}, Suggestion},
		{"overlapping colours", []string{"Red", "White"}, []string{"Blanc"}, Connection},
		{"partially unrecognised palette", []string{"Red"}, []string{"Blue/Mystery"}, Connection},
	} {
		t.Run(tt.name, func(t *testing.T) {
			private, public := privateGlove("XL"), publicGlove("XL", Barcode{"EAN", gtinGloveXL})
			private.Title, public.Title = "Nordvik Ridge gloves", "Nordvik Ridge gloves"
			private.Attributes.Colours, public.Attributes.Colours = tt.private, tt.public
			got := compare(private, public, oneListing)
			if got.Decision != tt.want {
				t.Fatalf("got %s, want %s: %v", got.Decision, tt.want, got.Reasons)
			}
			if tt.want == Suggestion && (got.Evidence.ColourConflict == nil || *got.Evidence.ColourConflict != (ColourConflict{"red", "blue"})) {
				t.Errorf("colour conflict missing from evidence: %+v", got.Evidence)
			}
		})
	}
}
