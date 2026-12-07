package matcher

import (
	"strings"
	"testing"
)

// Synthetic barcodes with valid check digits (prefix 200 is reserved for
// in-store use, so they belong to no real product).
const (
	gtinGloveXL = "2000000000015"
	gtinGloveM  = "2000000000022"
	gtinShoe    = "2000000000039"
	gtinBand    = "2000000000046"
)

func privateGlove(size string) Listing {
	return Listing{
		Identity: Identity{StoreID: "10", Code: "GLOVE-" + size},
		Title:    "Gants de musculation adulte Pro 2.0 Noir",
		SubTitle: size,
		Brand:    "NORDVIK",
		// Private barcodes are stored as 14 digits with a leading zero.
		Barcodes: []Barcode{{"EAN", "0" + gtinGloveXL}},
	}
}

func publicGlove(size string, barcodes ...Barcode) Listing {
	return Listing{
		Identity: Identity{StoreID: "20", Code: "G100", SubCode: "G100-" + size},
		Title:    "Gants de musculation Pro 2.0 Noir Nordvik",
		SubTitle: size,
		Brand:    "Nordvik",
		Barcodes: barcodes,
	}
}

// compare runs Compare with a barcode group and no knowledge of word rarity.
func compare(private, public Listing, group BarcodeGroup) Result {
	return Compare(private, public, StoreEvidence{BarcodeGroup: group})
}

var (
	oneListing    = BarcodeGroup{Listings: 1, DistinctSizes: 1, StoreComplete: true}
	twoDuplicates = BarcodeGroup{Listings: 2, DistinctSizes: 1, StoreComplete: true}
	acrossSizes   = BarcodeGroup{Listings: 4, DistinctSizes: 4, StoreComplete: true}
	someUnknown   = BarcodeGroup{Listings: 6, DistinctSizes: 1, UnknownSizes: 5, StoreComplete: true}
	partialImport = BarcodeGroup{Listings: 1, DistinctSizes: 1, StoreComplete: false}
)

func TestReusedExplicitBarcodeRequiresMatchingModel(t *testing.T) {
	for _, tt := range []struct {
		name, privateTitle, publicTitle string
		want                            Decision
	}{
		{"same model", "Nordvik Ridge Gloves", "Nordvik Gloves Ridge", Connection},
		{"different model", "Nordvik Ridge Gloves", "Nordvik Summit Gloves", Suggestion},
		{"shared family", "Nordvik Alpine Ridge Gloves", "Nordvik Alpine Summit Gloves", Suggestion},
		{"extra model qualifier", "Nordvik Ridge Gloves", "Nordvik Ridge Pro Gloves", Suggestion},
		{"generic title with size", "Nordvik Gloves XL", "Nordvik Gloves XL", Suggestion},
	} {
		t.Run(tt.name, func(t *testing.T) {
			private := privateGlove("XL")
			private.Title = tt.privateTitle
			public := publicGlove("XL", Barcode{"EAN", gtinGloveXL})
			public.Title = tt.publicTitle
			got := compare(private, public, twoDuplicates)
			if got.Decision != tt.want {
				t.Fatalf("got %s, want %s: %v", got.Decision, tt.want, got.Reasons)
			}
			if tt.want == Suggestion && !strings.Contains(strings.Join(got.Reasons, " "), "model") {
				t.Errorf("missing reason for model review: %v", got.Reasons)
			}
		})
	}
}

func TestBarcodeWithConflictingProductTypeAndWearer(t *testing.T) {
	private := privateGlove("XL")
	private.Title = "Men's Ridge T-shirt"
	for _, tt := range []struct {
		title, key, size string
		want             Decision
	}{
		{"Women's Ridge leggings", "EAN", "M", Excluded},
		{"Women's Ridge leggings", "EAN_DEDUCTED", "XL", Excluded},
		{"Men's Ridge leggings", "EAN", "XL", Suggestion},
		{"Women's Ridge shirt", "EAN", "XL", Suggestion},
		{"Ridge leggings", "EAN", "XL", Suggestion},
		{"Women's unisex Ridge leggings", "EAN", "XL", Suggestion},
		{"Men's and women's Ridge leggings", "EAN", "XL", Suggestion},
		{"Women's Ridge shirt and leggings", "EAN", "XL", Suggestion},
	} {
		t.Run(tt.title+"/"+tt.key, func(t *testing.T) {
			public := publicGlove(tt.size, Barcode{tt.key, gtinGloveXL})
			public.Title = tt.title
			if got := compare(private, public, oneListing); got.Decision != tt.want {
				t.Fatalf("got %s, want %s: %v", got.Decision, tt.want, got.Reasons)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	explicit := Barcode{"EAN", gtinGloveXL}
	inferred := Barcode{"EAN_DEDUCTED", "0" + gtinGloveXL}

	tests := []struct {
		name       string
		private    Listing
		public     Listing
		group      BarcodeGroup
		want       Decision
		wantMethod string
		wantReason string // substring that must appear in the reasons
	}{
		// Connections
		{
			name:    "exact variant: explicit barcode, brand, title and size agree",
			private: privateGlove("XL"), public: publicGlove("XL", explicit), group: oneListing,
			want: Connection, wantMethod: MethodExplicitBarcode,
		},
		{
			name:    "13-digit and 14-digit forms of one barcode are the same barcode",
			private: privateGlove("XL"), public: publicGlove("XL", Barcode{"EAN", "0" + gtinGloveXL}), group: oneListing,
			want: Connection, wantMethod: MethodExplicitBarcode,
		},
		{
			name: "a public 12-digit UPC meets the private 13-digit EAN",
			private: func() Listing {
				l := privateGlove("XL")
				l.Barcodes = []Barcode{{"EAN", "0036000291452"}}
				return l
			}(),
			public: publicGlove("XL", Barcode{"UPC", "036000291452"}), group: oneListing,
			want: Connection, wantMethod: MethodExplicitBarcode,
		},
		{
			name:    "the alternate EAN_ key connects like EAN",
			private: privateGlove("XL"), public: publicGlove("XL", Barcode{"EAN_", gtinGloveXL}), group: oneListing,
			want: Connection, wantMethod: MethodExplicitBarcode,
		},
		{
			name:    "a barcode found only under SEARCH_BOX_EAN is a suggestion",
			private: privateGlove("XL"), public: publicGlove("XL", Barcode{"SEARCH_BOX_EAN", gtinGloveXL}), group: oneListing,
			want: Suggestion, wantMethod: MethodInferredBarcode, wantReason: "barcode is inferred",
		},
		{
			name: "equivalent sizes written differently",
			private: Listing{Title: "Chaussures de trail femme Sentier 4 Rose et vert", SubTitle: "431/3", Brand: "NORDVIK",
				Barcodes: []Barcode{{"EAN", "0" + gtinShoe}}},
			public: Listing{Title: "Chaussures Trail Nordvik Sentier 4 Rose Femme", SubTitle: "43.1/3", Brand: "Nordvik Athletics",
				Barcodes: []Barcode{{"EAN", gtinShoe}}},
			group: oneListing,
			want:  Connection, wantMethod: MethodExplicitBarcode,
		},
		{
			name:    "duplicate listings that state the same size both connect",
			private: privateGlove("XL"), public: publicGlove("XL", explicit), group: twoDuplicates,
			want: Connection, wantMethod: MethodExplicitBarcode,
		},

		// Suggestions: a barcode is shared but something blocks the connection
		{
			name:    "inferred barcode with the same size is a suggestion",
			private: privateGlove("XL"), public: publicGlove("XL", inferred), group: acrossSizes,
			want: Suggestion, wantMethod: MethodInferredBarcode, wantReason: "the barcode is inferred",
		},
		{
			name:    "an inferred value copied into EAN is still inferred",
			private: privateGlove("XL"), public: publicGlove("XL", explicit, inferred), group: oneListing,
			want: Suggestion, wantMethod: MethodInferredBarcode, wantReason: "the barcode is inferred",
		},
		{
			name: "a barcode derived from the seller reference is inferred, whatever key carries it",
			private: Listing{Title: "Gants de musculation adulte Pro 2.0 Noir", SubTitle: "XL", Brand: "NORDVIK",
				Barcodes: []Barcode{{"EAN", "00000012345670"}}},
			public: publicGlove("XL", Barcode{"EAN", "00000012345670"}, Barcode{"EAN_FROM_REF", "12345670FY"}),
			group:  oneListing,
			want:   Suggestion, wantMethod: MethodInferredBarcode, wantReason: "the barcode is inferred",
		},
		{
			name:    "a subtitle naming two sizes does not confirm the variant",
			private: privateGlove("XL"), public: publicGlove("M XL", explicit), group: oneListing,
			want: Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "size is not confirmed",
		},
		{
			name:    "explicit barcode repeated across sizes cannot establish the variant",
			private: privateGlove("XL"), public: publicGlove("XL", explicit), group: acrossSizes,
			want: Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "repeated across listings",
		},
		{
			name:    "one listing says XL and the others have unknown sizes",
			private: privateGlove("XL"), public: publicGlove("XL", explicit), group: someUnknown,
			want: Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "repeated across listings",
		},
		{
			name:    "the same pair is only a suggestion when the store was imported partially",
			private: privateGlove("XL"), public: publicGlove("XL", explicit), group: partialImport,
			want: Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "imported partially",
		},
		{
			name:    "explicit barcode but the public listing states no size",
			private: privateGlove("XL"), public: publicGlove("", explicit), group: oneListing,
			want: Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "size is not confirmed",
		},
		{
			name:    "explicit single-listing barcode with a size conflict is flagged for review",
			private: privateGlove("XL"), public: publicGlove("M", explicit), group: oneListing,
			want: Suggestion, wantMethod: MethodExplicitSizeDiffers, wantReason: "flagged",
		},
		{
			name: "model numbers differ under one explicit barcode",
			private: Listing{Title: "Sac à dos de randonnée Cross 12 Violet", SubTitle: "TU", Brand: "NORDVIK",
				Barcodes: []Barcode{{"EAN", gtinBand}}},
			public: Listing{Title: "Nordvik - Cross 4", SubTitle: "TU", Brand: "Nordvik",
				Barcodes: []Barcode{{"EAN", gtinBand}}},
			group: oneListing,
			want:  Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "model numbers",
		},
		{
			name: "a shared size number does not hide differing model numbers",
			private: Listing{Title: "Chaussures de running Stride 8 EU 42", SubTitle: "42", Brand: "NORDVIK",
				Barcodes: []Barcode{{"EAN", gtinShoe}}},
			public: Listing{Title: "Nordvik - Stride 9 EU 42", SubTitle: "42", Brand: "Nordvik",
				Barcodes: []Barcode{{"EAN", gtinShoe}}},
			group: oneListing,
			want:  Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "a number the other lacks",
		},
		{
			name: "an extra number on one side only does not block the connection",
			private: Listing{Title: "Chaussures de running Stride 8", SubTitle: "42", Brand: "NORDVIK",
				Barcodes: []Barcode{{"EAN", gtinShoe}}},
			public: Listing{Title: "Nordvik - Stride 8 EU 42", SubTitle: "42", Brand: "Nordvik",
				Barcodes: []Barcode{{"EAN", gtinShoe}}},
			group: oneListing,
			want:  Connection, wantMethod: MethodExplicitBarcode,
		},
		{
			name:    "the same colour in both subtitles does not confirm the size",
			private: privateGlove("Noir"), public: publicGlove("Noir", explicit), group: oneListing,
			want: Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "size is not confirmed",
		},
		{
			name:    "unfamiliar brand alias blocks the connection but not the suggestion",
			private: privateGlove("XL"),
			public: Listing{Title: "Gants de musculation Pro 2.0 Noir", SubTitle: "XL", Brand: "NVK Fitness",
				Barcodes: []Barcode{explicit}},
			group: oneListing,
			want:  Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "brand is not confirmed",
		},
		{
			name:    "brand only found in the public title is weaker than a supplied brand",
			private: privateGlove("XL"),
			public: Listing{Title: "NORDVIK - Gants de musculation Pro 2.0 - XL", SubTitle: "XL",
				Barcodes: []Barcode{explicit}},
			group: oneListing,
			want:  Suggestion, wantMethod: MethodExplicitBarcode, wantReason: "brand is not confirmed",
		},

		// Suggestions without a barcode
		{
			name:    "no barcode: brand and title agree, size agrees",
			private: privateGlove("XL"), public: publicGlove("XL"),
			want: Suggestion, wantMethod: MethodBrandTitle,
		},
		{
			name:    "no barcode: public size missing stays eligible for review",
			private: privateGlove("XL"), public: publicGlove(""),
			want: Suggestion, wantMethod: MethodBrandTitle, wantReason: "size missing",
		},
		{
			name:    "EAN_INVALID contributes nothing, the pair falls back to text",
			private: privateGlove("XL"), public: publicGlove("XL", Barcode{"EAN_INVALID", gtinGloveXL}),
			want: Suggestion, wantMethod: MethodBrandTitle, wantReason: "no shared barcode",
		},

		// Exclusions
		{
			name:    "one inferred barcode copied across sizes, wrong size",
			private: privateGlove("XL"), public: publicGlove("M", inferred), group: acrossSizes,
			want: Excluded, wantReason: "cannot outweigh a size conflict",
		},
		{
			name: "one explicit barcode on two unrelated products",
			private: Listing{Title: "Bandeau adulte Zephyr noir", SubTitle: "T.U", Brand: "ARVO",
				Barcodes: []Barcode{{"EAN", "0" + gtinBand}}},
			public: Listing{Title: "Lumina - Lampe frontale Tikka 300 lumens", SubTitle: "", Brand: "Lumina",
				Barcodes: []Barcode{{"EAN", gtinBand}}},
			group: oneListing,
			want:  Excluded, wantReason: "does not override unrelated products",
		},
		{
			name:    "changing only XL to M excludes a text match",
			private: privateGlove("XL"), public: publicGlove("M"),
			want: Excluded, wantReason: "size conflict",
		},
		{
			name:    "explicit barcode repeated across sizes, wrong size",
			private: privateGlove("XL"), public: publicGlove("M", explicit), group: acrossSizes,
			want: Excluded, wantReason: "cannot outweigh a size conflict",
		},
		{
			name:    "different explicit barcodes exclude even when brand, title and size agree",
			private: privateGlove("XL"), public: publicGlove("XL", Barcode{"EAN", gtinGloveM}),
			want: Excluded, wantReason: "explicit barcodes differ",
		},
		{
			name:    "different explicit barcodes exclude even when an inferred one matches",
			private: privateGlove("XL"), public: publicGlove("XL", Barcode{"EAN", gtinGloveM}, inferred), group: oneListing,
			want: Excluded, wantReason: "explicit barcodes differ",
		},
		{
			name:    "identical seller codes in different shops are not evidence",
			private: privateGlove("XL"),
			public: Listing{Identity: Identity{StoreID: "20", Code: "GLOVE-XL"}, Title: "Tapis de yoga antidérapant",
				Brand: "Zenmat"},
			want: Excluded, wantReason: "brand unequal",
		},
		{
			name:    "no barcode and different model numbers",
			private: privateGlove("XL"),
			public:  Listing{Title: "Nordvik - Gants de musculation Pro 3.0", SubTitle: "XL", Brand: "Nordvik"},
			want:    Excluded, wantReason: "model numbers",
		},
		{
			name:    "no barcode and a single shared title word is not enough",
			private: privateGlove("XL"),
			public:  Listing{Title: "Nordvik - Gants de ski Alpine", SubTitle: "XL", Brand: "Nordvik"},
			want:    Excluded, wantReason: "fewer than two shared title words",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compare(tt.private, tt.public, tt.group)
			if got.Decision != tt.want {
				t.Fatalf("decision = %s, want %s\nreasons: %s", got.Decision, tt.want, strings.Join(got.Reasons, "\n         "))
			}
			if tt.wantMethod != "" && got.Method != tt.wantMethod {
				t.Errorf("method = %s, want %s", got.Method, tt.wantMethod)
			}
			if tt.wantReason != "" && !strings.Contains(strings.Join(got.Reasons, " | "), tt.wantReason) {
				t.Errorf("reasons %q do not mention %q", got.Reasons, tt.wantReason)
			}
		})
	}
}

// A product sold in one form has no size to confirm. It connects only when an
// explicit barcode sits on a single listing of a fully imported store and the
// titles share more than generic words.
func TestSizelessProductConnectsOnlyOnUniqueExplicitBarcode(t *testing.T) {
	explicit := Barcode{"EAN", gtinBand}
	private := func(title, subtitle string) Listing {
		return Listing{Identity: Identity{StoreID: "10", Code: "FLASK"}, Title: title, SubTitle: subtitle,
			Brand: "NORDVIK", Barcodes: []Barcode{{"EAN", "0" + gtinBand}}}
	}
	public := func(title, subtitle, brand string, barcode Barcode) Listing {
		return Listing{Identity: Identity{StoreID: "20", Code: "F1"}, Title: title, SubTitle: subtitle,
			Brand: brand, Barcodes: []Barcode{barcode}}
	}
	const privateTitle, publicTitle = "Gourde de running Soft Flask 250ml", "Nordvik - Soft flask 250mL"
	var (
		single      = BarcodeGroup{Listings: 1, UnknownSizes: 1, StoreComplete: true}
		twoSilent   = BarcodeGroup{Listings: 2, UnknownSizes: 2, StoreComplete: true}
		twoOneSize  = BarcodeGroup{Listings: 2, DistinctSizes: 1, StoreComplete: true}
		partialOnly = BarcodeGroup{Listings: 1, UnknownSizes: 1, StoreComplete: false}
	)

	tests := []struct {
		name       string
		private    Listing
		public     Listing
		group      BarcodeGroup
		want       Decision
		wantReason string
	}{
		{"neither listing states a size", private(privateTitle, ""), public(publicTitle, "", "Nordvik", explicit), single,
			Connection, "connected without a size"},
		{"private one-size against an empty public subtitle", private(privateTitle, "TU"), public(publicTitle, "", "Nordvik", explicit), single,
			Connection, "connected without a size"},
		{"private silent against a public one-size", private(privateTitle, ""), public(publicTitle, "Unique", "Nordvik", explicit), oneListing,
			Connection, "connected without a size"},

		{"only the private listing states a size", private(privateTitle, "M"), public(publicTitle, "", "Nordvik", explicit), single,
			Suggestion, "size is not confirmed"},
		{"the public title ends in a size", private(privateTitle, ""), public(publicTitle+", M", "", "Nordvik", explicit), single,
			Suggestion, "size is not confirmed"},
		{"the barcode is inferred", private(privateTitle, ""), public(publicTitle, "", "Nordvik", Barcode{"EAN_DEDUCTED", gtinBand}), single,
			Suggestion, "barcode is inferred"},
		{"the barcode is on two listings without a size", private(privateTitle, ""), public(publicTitle, "", "Nordvik", explicit), twoSilent,
			Suggestion, "repeated across listings"},
		{"the barcode is on two one-size listings", private("Soft Flask 250ml", ""), public("Soft Flask 250ml", "Unique", "Nordvik", explicit), twoOneSize,
			Suggestion, "barcode is on several listings"},
		{"the store was imported partially", private(privateTitle, ""), public(publicTitle, "", "Nordvik", explicit), partialOnly,
			Suggestion, "imported partially"},
		{"the public brand is only in the title", private(privateTitle, ""), public(publicTitle, "", "", explicit), single,
			Suggestion, "brand is not confirmed"},
		{"the titles share only generic words", private("Gants de sport", ""), public("Gants sport", "", "Nordvik", explicit), single,
			Suggestion, "share only generic words"},
		{"the titles state different volumes", private(privateTitle, ""), public("Nordvik - Soft flask 500mL", "", "Nordvik", explicit), single,
			Suggestion, "model numbers in the titles differ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compare(tt.private, tt.public, tt.group)
			if got.Decision != tt.want {
				t.Fatalf("decision = %s, want %s\nreasons: %s", got.Decision, tt.want, strings.Join(got.Reasons, "\n         "))
			}
			if !strings.Contains(strings.Join(got.Reasons, " | "), tt.wantReason) {
				t.Errorf("reasons %q do not mention %q", got.Reasons, tt.wantReason)
			}
		})
	}
}

// One pair, one detail changed at a time.
func TestCompareOneDetailAtATime(t *testing.T) {
	explicit := Barcode{"EAN", gtinGloveXL}
	base := compare(privateGlove("XL"), publicGlove("XL", explicit), oneListing)
	if base.Decision != Connection {
		t.Fatalf("baseline should connect, got %s", base.Decision)
	}
	steps := []struct {
		name   string
		public Listing
		group  BarcodeGroup
		want   Decision
	}{
		{"size becomes M", publicGlove("M", explicit), oneListing, Suggestion},
		{"size removed", publicGlove("", explicit), oneListing, Suggestion},
		{"barcode becomes inferred", publicGlove("XL", Barcode{"EAN_DEDUCTED", gtinGloveXL}), oneListing, Suggestion},
		{"barcode repeated on other sizes", publicGlove("XL", explicit), acrossSizes, Suggestion},
		{"barcode removed", publicGlove("XL"), BarcodeGroup{}, Suggestion},
		{"barcode removed and size becomes M", publicGlove("M"), BarcodeGroup{}, Excluded},
	}
	for _, s := range steps {
		if got := compare(privateGlove("XL"), s.public, s.group); got.Decision != s.want {
			t.Errorf("%s: decision = %s, want %s (%v)", s.name, got.Decision, s.want, got.Reasons)
		}
	}
}

func TestCompareColourOnExplicitBarcodeMatch(t *testing.T) {
	tests := []struct {
		name           string
		privateTitle   string
		publicTitle    string
		publicSubtitle string
		brand          string
		conflict       *ColourConflict
	}{
		{"black fleece versus brown", "Summit fleece Noir", "Summit fleece marrone/marron", "XL", "Nordvik", &ColourConflict{"black", "brown"}},
		{"green shoe versus yellow", "Trail shoe Vert", "Trail shoe Jaune", "XL", "Nordvik", &ColourConflict{"green", "yellow"}},
		{"colour in subtitle", "Summit fleece Noir", "Summit fleece", "Brown XL", "Nordvik", &ColourConflict{"black", "brown"}},
		{"translated colour", "Summit fleece Grise", "Summit fleece Gray", "XL", "Nordvik", nil},
		{"colour omitted", "Summit fleece Noir", "Summit fleece", "XL", "Nordvik", nil},
		{"several colours", "Summit fleece Bleu et Vert", "Summit fleece Green", "XL", "Nordvik", nil},
		{"explicit multicolour label", "Summit fleece Black", "Summit fleece White/Multicolore", "XL", "Nordvik", nil},
		{"partially understood palette", "Trail shoe Vert", "Trail shoe Olive / Black / Olive", "XL", "Nordvik", nil},
		{"multiword shade labels", "Trail shoe Gris", "Trail shoe silver mist/semi green spark/lime burst", "XL", "Nordvik", nil},
		{"brand containing a colour", "Summit fleece White", "Black Diamond Summit fleece", "XL", "Black Diamond", nil},
		{"colour outside the brand", "Black Diamond Summit fleece Black", "Black Diamond Summit fleece White", "XL", "Black Diamond", &ColourConflict{"black", "white"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			private := privateGlove("XL")
			public := publicGlove(tt.publicSubtitle, Barcode{"EAN", gtinGloveXL})
			private.Title, public.Title = tt.privateTitle, tt.publicTitle
			private.Brand, public.Brand = tt.brand, tt.brand
			got := compare(private, public, oneListing)
			if tt.conflict == nil {
				if got.Decision != Connection || got.Evidence.ColourConflict != nil {
					t.Errorf("expected a connection without a colour conflict, got %+v", got)
				}
				return
			}
			if got.Decision != Suggestion || got.Method != MethodExplicitBarcode {
				t.Errorf("expected a barcode suggestion, got %s via %s", got.Decision, got.Method)
			}
			if conflict := got.Evidence.ColourConflict; conflict == nil || *conflict != *tt.conflict {
				t.Errorf("colour conflict = %+v, want %+v", conflict, tt.conflict)
			}
			reason := "private " + tt.conflict.Private + ", public " + tt.conflict.Public
			if !strings.Contains(strings.Join(got.Reasons, " "), reason) {
				t.Errorf("missing colour evidence %q in %v", reason, got.Reasons)
			}
		})
	}
}

func TestNewBarcodeGroup(t *testing.T) {
	sizes := func(subtitles ...string) []Listing {
		var ls []Listing
		for _, s := range subtitles {
			ls = append(ls, Listing{SubTitle: s})
		}
		return ls
	}
	tests := []struct {
		name      string
		subtitles []string
		complete  bool
		want      BarcodeGroup
		sizeOK    bool
	}{
		{"single listing", []string{"XL"}, true, BarcodeGroup{1, 1, 0, true}, true},
		{"single listing with no size is still one listing", []string{""}, true, BarcodeGroup{1, 0, 1, true}, true},
		{"duplicates in different notation", []string{"43.1/3", "43 1/3"}, true, BarcodeGroup{2, 1, 0, true}, true},
		{"copied across sizes", []string{"S", "M", "L", "XL"}, true, BarcodeGroup{4, 4, 0, true}, false},
		{"unknown sizes are not ignored", []string{"XL", "", "", "Noir"}, true, BarcodeGroup{4, 1, 3, true}, false},
		{"partial import never identifies a variant", []string{"XL"}, false, BarcodeGroup{1, 1, 0, false}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewBarcodeGroup(sizes(tt.subtitles...), tt.complete)
			if got != tt.want {
				t.Errorf("group = %+v, want %+v", got, tt.want)
			}
			if got.passesSizeCheck() != tt.sizeOK {
				t.Errorf("passesSizeCheck = %v, want %v", got.passesSizeCheck(), tt.sizeOK)
			}
		})
	}
}

func TestSortSuggestionsIsDeterministic(t *testing.T) {
	mk := func(store, code string, public Listing, group BarcodeGroup) Match {
		public.Identity = Identity{StoreID: store, Code: code}
		return Match{Public: public, Result: compare(privateGlove("XL"), public, group)}
	}
	ms := []Match{
		mk("30", "B", publicGlove("XL"), BarcodeGroup{}),
		mk("20", "Z", publicGlove("XL"), BarcodeGroup{}),
		mk("30", "A", publicGlove(""), BarcodeGroup{}),
		mk("30", "C", publicGlove("XL", Barcode{"EAN_DEDUCTED", gtinGloveXL}), acrossSizes),
		mk("20", "A", publicGlove("XL"), BarcodeGroup{}),
	}
	SortSuggestions(ms)
	var got []string
	for _, m := range ms {
		got = append(got, m.Public.StoreID+"/"+m.Public.Code)
	}
	// Barcode evidence first, then confirmed size, then identity order.
	want := "30/C 20/A 20/Z 30/B 30/A"
	if strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}
}

// A text-only suggestion needs one shared word that is rare in the store.
func TestCompareNeedsADistinctiveWord(t *testing.T) {
	private := Listing{Title: "Sneakers enfant Flyer noir", SubTitle: "31", Brand: "NORDVIK"}
	model := Listing{Title: "Nordvik Chaussures de running Flyer 4 Enfant Noir", Brand: "Nordvik"}
	category := Listing{Title: "Nordvik Sneakers Noir", Brand: "Nordvik"}
	rare := StoreEvidence{DistinctiveWords: map[string]bool{"flyer": true}}

	if got := Compare(private, model, rare); got.Decision != Suggestion {
		t.Errorf("sharing the model name should be a suggestion, got %s (%v)", got.Decision, got.Reasons)
	}
	got := Compare(private, category, rare)
	if got.Decision != Excluded || !strings.Contains(strings.Join(got.Reasons, " | "), "all common in this store") {
		t.Errorf("sharing only category words should be excluded, got %s (%v)", got.Decision, got.Reasons)
	}
	// Without rarity information the rule is skipped.
	if got := Compare(private, category, StoreEvidence{}); got.Decision != Suggestion {
		t.Errorf("without rarity information: got %s, want suggestion", got.Decision)
	}
	// A shared barcode does not need a rare word.
	barcode := []Barcode{{"EAN", gtinShoe}}
	private.Barcodes, category.Barcodes = barcode, barcode
	category.SubTitle = "31"
	if got := Compare(private, category, StoreEvidence{BarcodeGroup: oneListing, DistinctiveWords: map[string]bool{"flyer": true}}); got.Decision != Connection {
		t.Errorf("barcode-backed pair: got %s (%v), want connection", got.Decision, got.Reasons)
	}
}

// An exact title match whose brand is only in the title outranks a weak title
// match that has a brand attribute.
func TestSortSuggestionsPrefersTitleOverBrandSource(t *testing.T) {
	private := Listing{Title: "Chaussures de football indoor homme Super Sala Competition 3", SubTitle: "431/3", Brand: "NORDVIK"}
	weak := Listing{Identity: Identity{StoreID: "20", Code: "A"}, Title: "Nordvik Chaussures Homme Blanc", Brand: "Nordvik"}
	exact := Listing{Identity: Identity{StoreID: "30", Code: "B"}, Title: "NORDVIK Chaussures de football indoor homme Super Sala Competition 3"}
	ms := []Match{
		{Public: weak, Result: Compare(private, weak, StoreEvidence{})},
		{Public: exact, Result: Compare(private, exact, StoreEvidence{})},
	}
	for _, m := range ms {
		if m.Result.Decision != Suggestion {
			t.Fatalf("%s should be a suggestion: %v", m.Public.Code, m.Result.Reasons)
		}
	}
	SortSuggestions(ms)
	if ms[0].Public.Code != "B" {
		t.Errorf("the exact title match should rank first, got %s", ms[0].Public.Code)
	}
}

func TestVariantContradictions(t *testing.T) {
	tests := []struct {
		name, privateTitle, publicTitle, size string
		want                                  Decision
		reason                                string
	}{
		{"wrong age group", "Sneakers enfant Flyer noir", "Nordvik Sneakers Femmes Flyer Noir", "38", Excluded, "different age groups"},
		{"wrong adult version", "Sneakers femme Flyer", "Nordvik Sneakers homme Flyer", "38", Excluded, "different intended wearers"},
		{"unisex edition", "Sneakers femme Flyer", "Nordvik Sneakers Homme Unisexe Flyer", "38", Suggestion, ""},
		{"different garment", "Bermuda homme Axis", "Nordvik Pantalon Homme Axis", "M", Excluded, "different product types"},
		{"title contradicts size", "Maillot Axis", "Nordvik Maillot Axis Homme L", "M", Excluded, "public title conflicts"},
		{"series alone insufficient without size", "Sneakers homme Axis Sprint", "Nordvik Sneakers homme Axis Trek", "", Excluded, "insufficient model evidence"},
		{"whole model without size", "Sneakers homme Axis Sprint", "Nordvik Sneakers Axis Sprint", "", Suggestion, ""},
		{"different accent colours", "Sneakers Axis noir et bleu", "Nordvik Sneakers Axis bleu et vert", "38", Excluded, "stated colours differ"},
		{"one colour omitted", "Sneakers Axis noir et bleu", "Nordvik Sneakers Axis noir", "38", Suggestion, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			private := Listing{Title: tt.privateTitle, Brand: "Nordvik", SubTitle: tt.size}
			public := Listing{Title: tt.publicTitle, Brand: "Nordvik", SubTitle: tt.size}
			store := StoreEvidence{DistinctiveWords: toSet("axis", "flyer", "sprint")}
			result := Compare(private, public, store)
			if result.Decision != tt.want || !strings.Contains(strings.Join(result.Reasons, " "), tt.reason) {
				t.Fatalf("got %s, reasons %v", result.Decision, result.Reasons)
			}
		})
	}
}

func TestMultipleDistinctExplicitBarcodes(t *testing.T) {
	private := privateGlove("XL")
	public := publicGlove("XL", Barcode{"EAN", gtinGloveXL}, Barcode{"EAN", gtinGloveM})
	check := func(want Decision) {
		t.Helper()
		result := compare(private, public, oneListing)
		if result.Decision != want {
			t.Fatalf("got %s, want %s: %v", result.Decision, want, result.Reasons)
		}
	}
	check(Suggestion)
	public.SubTitle = ""
	check(Excluded)
	// Leading zeros and repeated keys still represent the same barcode.
	public = publicGlove("XL", Barcode{"EAN", gtinGloveXL}, Barcode{"EAN_", "0" + gtinGloveXL})
	check(Connection)
}
