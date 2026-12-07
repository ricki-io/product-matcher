package matcher

import "testing"

func TestNormalizeGTIN(t *testing.T) {
	tests := []struct {
		name, raw, want string
		ok              bool
	}{
		{"13 digits are padded to 14", "2000000000015", "02000000000015", true},
		{"14 digits with leading zero stay as they are", "02000000000015", "02000000000015", true},
		{"surrounding spaces are ignored", " 2000000000015 ", "02000000000015", true},
		{"wrong check digit", "2000000000016", "", false},
		{"unsupported length", "137254", "", false},
		{"not digits", "K109260V005", "", false},
		{"all zeros", "0000000000000", "", false},
		{"html fragment", `100%">`, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeGTIN(tt.raw)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("NormalizeGTIN(%q) = %q, %v; want %q, %v", tt.raw, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestListingGTINsKeepProvenance(t *testing.T) {
	tests := []struct {
		name     string
		barcodes []Barcode
		want     map[string]Provenance
	}{
		{"explicit", []Barcode{{"EAN", "2000000000015"}}, map[string]Provenance{"02000000000015": ProvExplicit}},
		{"inferred", []Barcode{{"EAN_DEDUCTED", "02000000000015"}}, map[string]Provenance{"02000000000015": ProvInferred}},
		{
			"an inferred value copied into EAN stays inferred",
			[]Barcode{{"EAN", "2000000000015"}, {"GOOGLE_EAN", "02000000000015"}},
			map[string]Provenance{"02000000000015": ProvInferred},
		},
		{"EAN_INVALID is never evidence, even with a valid check digit", []Barcode{{"EAN_INVALID", "2000000000015"}}, map[string]Provenance{}},
		{
			"a value also listed as invalid is dropped",
			[]Barcode{{"EAN", "2000000000015"}, {"EAN_INVALID", "2000000000015"}},
			map[string]Provenance{},
		},
		{"an EAN that fails its check digit is ignored", []Barcode{{"EAN", "2000000000016"}}, map[string]Provenance{}},
		{"MPN is not a barcode", []Barcode{{"MPN", "2000000000015"}}, map[string]Provenance{}},
		{"EAN_ is an explicit barcode", []Barcode{{"EAN_", "2000000000015"}}, map[string]Provenance{"02000000000015": ProvExplicit}},
		{
			"a 12-digit UPC and its 13-digit EAN form are one explicit barcode",
			[]Barcode{{"UPC", "036000291452"}, {"EAN", "0036000291452"}},
			map[string]Provenance{"00036000291452": ProvExplicit},
		},
		{"SEARCH_BOX_EAN is inferred", []Barcode{{"SEARCH_BOX_EAN", "2000000000015"}}, map[string]Provenance{"02000000000015": ProvInferred}},
		{"EAN-FROM-HTML holding a plain barcode is inferred", []Barcode{{"EAN-FROM-HTML", "2000000000015"}}, map[string]Provenance{"02000000000015": ProvInferred}},
		{"EAN-FROM-HTML is not decoded: an encoded value is ignored", []Barcode{{"EAN-FROM-HTML", "&#50;&#48;&#48;&#48;&#48;&#48;&#48;&#48;&#48;&#48;&#48;&#49;&#53;"}}, map[string]Provenance{}},
		{"key case and surrounding spaces do not change the provenance", []Barcode{{" ean_deducted ", "2000000000015"}}, map[string]Provenance{"02000000000015": ProvInferred}},
		{
			"EAN_FROM_REF holding the reference marks the EAN it produced as inferred",
			[]Barcode{{"EAN", "00000012345670"}, {"EAN_FROM_REF", "12345670FY"}},
			map[string]Provenance{"00000012345670": ProvInferred},
		},
		{
			"leading zeros in the reference do not hide the link",
			[]Barcode{{"EAN", "00000987654326"}, {"EAN_FROM_REF", "00987654326"}},
			map[string]Provenance{"00000987654326": ProvInferred},
		},
		{
			"another EAN on the same listing stays explicit",
			[]Barcode{{"EAN", "00000012345670"}, {"EAN_FROM_REF", "12345670FY"}, {"EAN", "2000000000015"}},
			map[string]Provenance{"00000012345670": ProvInferred, "02000000000015": ProvExplicit},
		},
		{
			"EAN_FROM_REF holding the barcode itself marks only that barcode",
			[]Barcode{{"EAN", "00000012345670"}, {"EAN_FROM_REF", "12345670"}, {"EAN", "2000000000015"}},
			map[string]Provenance{"00000012345670": ProvInferred, "02000000000015": ProvExplicit},
		},
		{
			"a reference that matches no barcode leaves none of them explicit",
			[]Barcode{{"EAN", "2000000000015"}, {"EAN_FROM_REF", "NV-PRO2"}},
			map[string]Provenance{"02000000000015": ProvInferred},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Listing{Barcodes: tt.barcodes}.GTINs()
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for g, prov := range tt.want {
				if got[g].Provenance != prov {
					t.Errorf("%s: provenance %v, want %v", g, got[g].Provenance, prov)
				}
			}
		})
	}
}

func TestCompareSize(t *testing.T) {
	tests := []struct {
		name, a, b string
		want       SizeOutcome
	}{
		// Same size, different notation.
		{"identical letter size", "XL", "XL", SizeAgree},
		{"case and spacing", "xl", " XL ", SizeAgree},
		{"XXL and 2XL", "XXL", "2XL", SizeAgree},
		{"decimal comma and point", "42,5", "42.5", SizeAgree},
		{"half written as fraction", "46.5", "46.1/2", SizeAgree},
		{"half with a space", "40 1/2", "40,5", SizeAgree},
		{"thirds glued, dotted and spaced", "431/3", "43.1/3", SizeAgree},
		{"two thirds with EU suffix", "462/3", "46 2/3 EU", SizeAgree},
		{"EU prefix", "EU 42", "42", SizeAgree},
		{"French size label", "Taille 42", "EU 42", SizeAgree},
		{"UK label", "UK 8", "8 UK", SizeAgree},
		{"different UK sizes", "UK 8", "UK 8.5", SizeConflict},
		{"different regional labels", "UK 8", "US 8", SizeUnknownOutcome},
		{"ambiguous regional size", "UK 8", "8", SizeUnknownOutcome},
		{"EU suffix", "44", "44 EU", SizeAgree},
		{"letter size inside a longer subtitle", "XS", "Noir XS", SizeAgree},
		{"fraction inside a longer subtitle", "491/3", "Coreblack Corewhite 49 1/3 EU", SizeAgree},
		{"a stray letter does not hide the only shoe size", "43.5", "Résistant À L Eau 43.5 EU", SizeAgree},
		{"one-size spellings", "T.U", "One Size", SizeAgree},
		{"one-size inside a longer subtitle", "TU", "| Purple Dusk | TU |", SizeAgree},
		{"same unrecognised text made of numbers", "9/10A", "9/10 A", SizeAgree},
		{"same unrecognised size range", "39-41", "39-41", SizeAgree},
		{"same unrecognised text with a unit letter", "9/10 A", "9/10 A", SizeAgree},
		{"same unrecognised pair of letter sizes", "L/XL", "L/XL", SizeAgree},
		{"one size given in two systems", "39", "39 - 6", SizeAgree},
		{"two-system pair with a fraction", "431/3", "43 1/3 - 10.5", SizeAgree},

		// Clear disagreement in one size system.
		{"XL against M", "XL", "M", SizeConflict},
		{"different shoe sizes", "431/3", "42", SizeConflict},
		{"half size apart", "46", "45,5", SizeConflict},
		{"letter size inside a longer subtitle differs", "XL", "Noir M", SizeConflict},
		{"two-system pair with another EU size", "40", "39 - 6", SizeConflict},

		// Not enough to say either way.
		{"public size missing", "XL", "", SizeUnknownOutcome},
		{"one-size against an empty subtitle", "TU", "", SizeUnknownOutcome},
		{"both empty", "", "", SizeUnknownOutcome},
		{"US against EU shoe size", "7.5", "40.1/2", SizeUnknownOutcome},
		{"letter against number", "M", "40", SizeUnknownOutcome},
		{"one-size against a specific size", "TU", "28 - 35", SizeUnknownOutcome},
		{"a range in one system is not a size pair", "28", "28 - 35", SizeUnknownOutcome},
		{"only the EU number of a two-system pair is read", "13", "46 - 13", SizeUnknownOutcome},
		{"bare number inside a longer subtitle is not read as a size", "116", "5-6a (6) - 116", SizeUnknownOutcome},
		{"unfamiliar formats", "36/34", "36W / 34L", SizeUnknownOutcome},
		{"children's ages", "16A", "Dress Blues 16 ans", SizeUnknownOutcome},
		{"two letter sizes in one subtitle confirm neither", "XL", "M XL", SizeUnknownOutcome},
		{"store size and maker size in one subtitle", "M", "Ebène FR : M (Taille Fabricant : 2XL)", SizeUnknownOutcome},
		{"the same colour on both sides is not a size", "Noir", "noir", SizeUnknownOutcome},
		{"the same colour code on both sides is not a size", "Black 001", "Black 001", SizeUnknownOutcome},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, detail := CompareSize(ParseSize(tt.a), ParseSize(tt.b)); got != tt.want {
				t.Errorf("CompareSize(%q, %q) = %s (%s), want %s", tt.a, tt.b, got, detail, tt.want)
			}
			if got, _ := CompareSize(ParseSize(tt.b), ParseSize(tt.a)); got != tt.want {
				t.Errorf("CompareSize(%q, %q) is not symmetric: got %s, want %s", tt.b, tt.a, got, tt.want)
			}
		})
	}
}

func TestCompareBrand(t *testing.T) {
	tests := []struct {
		name, private, public, publicTitle string
		want                               BrandOutcome
	}{
		{"case", "NIKE", "Nike", "", BrandMatch},
		{"punctuation", "ON RUNNING", "On-Running", "", BrandMatch},
		{"apostrophe", "OVERSTIM'S", "OVERSTIMS", "", BrandMatch},
		{"hyphen against space", "NAME-IT", "Name it", "", BrandMatch},
		{"shorter brand contained", "HOKA ONE ONE", "Hoka", "", BrandMatch},
		{"generic suffix", "BROOKS", "Brooks Running", "", BrandMatch},
		{"a shared generic word is not a match", "BROOKS RUNNING", "On Running", "", BrandUnequal},
		{"unrelated brands", "ODLO", "Petzl", "", BrandUnequal},
		{"public brand missing but named in the title", "ADIDAS", "", "ADIDAS - Sandale claquette ADILETTE AQUA - 39", BrandInTitle},
		{"public brand missing everywhere", "ADIDAS", "", "Casque Stilo Sport Jet", BrandMissing},
		{"private brand missing", "", "Nike", "", BrandMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CompareBrand(tt.private, tt.public, tt.publicTitle); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestCompareTitleNumbers(t *testing.T) {
	tests := []struct {
		name, private, public    string
		wantConflict, wantDiffer bool
	}{
		{"no number in common", "Cross 12 Violet", "Cross 4", true, true},
		{"a shared size hides nothing", "Stride 8 EU 42", "Stride 9 EU 42", false, true},
		{"extra number on one side only", "Stride 8", "Stride 8 EU 42", false, false},
		{"same numbers", "Pneu 27,5 x 2,30", "Pneu 27.5 x 2.3", false, false},
		{"numbers on one side only", "Adilette Aqua", "Adilette Aqua - 39", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CompareTitle(Listing{Title: tt.private}, Listing{Title: tt.public})
			if got.ModelNumberConflict != tt.wantConflict || got.NumbersDiffer != tt.wantDiffer {
				t.Errorf("conflict %v, differ %v; want %v, %v", got.ModelNumberConflict, got.NumbersDiffer, tt.wantConflict, tt.wantDiffer)
			}
		})
	}
}

func TestCompareTitle(t *testing.T) {
	tests := []struct {
		name                 string
		private, public      Listing
		wantShared           int
		wantModelNumberClash bool
	}{
		{
			"brand words are removed before comparing",
			Listing{Brand: "HOKA ONE ONE", Title: "Chaussures de trail femme Torrent 4 Rose et vert"},
			Listing{Brand: "Hoka One One", Title: "Hoka One One - Torrent 4"},
			2, false,
		},
		{
			"accents do not matter",
			Listing{Title: "Chaussures de randonnée homme"},
			Listing{Title: "Chaussures Randonnee Homme"},
			3, false,
		},
		{
			"different model numbers",
			Listing{Brand: "SALOMON", Title: "Sac à dos de randonnée Cross 12 Violet"},
			Listing{Brand: "Salomon", Title: "Salomon - Cross 4"},
			1, true,
		},
		{
			"decimal comma and trailing zero",
			Listing{Title: "Pneu pour vtt 27,5 x 2,30 Ruban TLR"},
			Listing{Title: "Pneu Continental Ruban 27.5 Tubeless e25"},
			4, false, // pneu, 27, 5, ruban
		},
		{
			"numbers on one side only are not a conflict",
			Listing{Title: "Claquettes de piscine homme Adilette Aqua Bleu"},
			Listing{Title: "Sandale claquette Adilette Aqua - 39"},
			2, false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CompareTitle(tt.private, tt.public)
			if len(got.Shared) != tt.wantShared || got.ModelNumberConflict != tt.wantModelNumberClash {
				t.Errorf("shared %v, model number conflict %v; want %d shared, conflict %v",
					got.Shared, got.ModelNumberConflict, tt.wantShared, tt.wantModelNumberClash)
			}
		})
	}
}
