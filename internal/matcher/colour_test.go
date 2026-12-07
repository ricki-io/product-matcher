package matcher

import "testing"

func TestSizeRangePreservesTitleColours(t *testing.T) {
	for _, tt := range []struct {
		size, publicTitle string
		want              Decision
	}{
		{"XL", "Summit cap Bleu", Suggestion},
		{"L/XL", "Summit cap Bleu", Suggestion},
		{"L/XL", "Summit cap Gray", Connection},
		{"2XL/3XL", "Summit cap Bleu", Suggestion},
	} {
		t.Run(tt.size+" "+tt.publicTitle, func(t *testing.T) {
			private := privateGlove(tt.size)
			public := publicGlove(tt.size, Barcode{"EAN", gtinGloveXL})
			private.Title, public.Title = "Summit cap Gris", tt.publicTitle
			got := compare(private, public, oneListing)
			if got.Decision != tt.want {
				t.Fatalf("got %s, want %s: %v", got.Decision, tt.want, got.Reasons)
			}
			if tt.want == Suggestion {
				if conflict := got.Evidence.ColourConflict; conflict == nil || *conflict != (ColourConflict{"grey", "blue"}) {
					t.Errorf("missing grey/blue conflict: %+v", conflict)
				}
			}
		})
	}
}
