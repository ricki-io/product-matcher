package matcher

import (
	"strings"
	"testing"
)

func TestFootwearWearerInTextSuggestions(t *testing.T) {
	tests := []struct {
		name, privateWearer, publicSuffix, categories string
		want                                          Decision
	}{
		{"mens shoe against womens query", "femme", "M", "chaussures homme|running", Excluded},
		{"womens shoe against mens query", "men", "W", "running shoes|women", Excluded},
		{"matching wearer", "femme", "W", "chaussures femme", Suggestion},
		{"unknown private wearer", "", "M", "chaussures homme", Suggestion},
		{"category only", "femme", "", "chaussures homme", Suggestion},
		{"suffix only", "femme", "M", "running shoes", Suggestion},
		{"labelled width", "femme", "width M", "chaussures homme", Suggestion},
		{"labelled size", "femme", "size M", "chaussures homme", Suggestion},
		{"both wearer suffixes", "homme", "M/W", "chaussures femme", Suggestion},
		{"suffix and category disagree", "femme", "W", "chaussures homme", Suggestion},
		{"conflicting category labels", "femme", "M", "chaussures homme|chaussures femme", Suggestion},
		{"public title describes womens model", "femme", "femme M", "chaussures homme", Suggestion},
		{"unisex private title", "femme mixte", "M", "chaussures homme", Suggestion},
		{"unisex public title", "femme", "unisex M", "chaussures homme", Suggestion},
		{"unisex category", "femme", "M", "chaussures homme|mixte", Suggestion},
		{"another product type", "femme", "M", "vêtements homme", Suggestion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			private := Listing{Title: "Summit Ridge " + tt.privateWearer, Brand: "Nordvik", SubTitle: "41"}
			public := Listing{Title: "Summit Ridge " + tt.publicSuffix, Brand: "Nordvik", SubTitle: "41", CategoryTags: tt.categories}
			got := compare(private, public, oneListing)
			if got.Decision != tt.want || (tt.want == Excluded && !strings.Contains(strings.Join(got.Reasons, " "), "footwear")) {
				t.Fatalf("got %s (%v), want %s", got.Decision, got.Reasons, tt.want)
			}
		})
	}
}

func TestFootwearWearerWithSharedBarcode(t *testing.T) {
	private := Listing{Title: "Summit Ridge femme", Brand: "Nordvik", SubTitle: "41", Barcodes: []Barcode{{"EAN", gtinShoe}}}
	public := Listing{Title: "Summit Ridge M", Brand: "Nordvik", SubTitle: "41", CategoryTags: "chaussures homme"}
	for _, tt := range []struct {
		key  string
		want Decision
	}{{"EAN", Connection}, {"EAN_DEDUCTED", Suggestion}} {
		public.Barcodes = []Barcode{{tt.key, gtinShoe}}
		if got := compare(private, public, oneListing); got.Decision != tt.want {
			t.Errorf("%s: got %s (%v), want %s", tt.key, got.Decision, got.Reasons, tt.want)
		}
	}
}
