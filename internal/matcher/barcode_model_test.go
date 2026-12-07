package matcher

import (
	"strings"
	"testing"
)

func TestUniqueBarcodeModelEvidence(t *testing.T) {
	for _, tt := range []struct {
		name, privateTitle, publicTitle string
		want                            Decision
	}{
		{"different models", "Nordvik Ridge Shoes", "Nordvik Summit Shoes", Suggestion},
		{"shared descriptors and size", "Mens Ridge Blue Trail Shoes EU 42", "Mens Summit Blue Trail Shoes EU 42", Suggestion},
		{"same model with different wording", "Ridge Trail Shoes", "Ridge Running Shoes", Connection},
		{"model absent on one side", "Ridge Shoes", "Shoes", Connection},
		{"model absent on both sides", "Trail Shoes", "Running Shoes", Connection},
	} {
		t.Run(tt.name, func(t *testing.T) {
			private := privateGlove("42")
			private.Title = tt.privateTitle
			public := publicGlove("42", Barcode{"EAN", gtinGloveXL})
			public.Title = tt.publicTitle
			got := compare(private, public, oneListing)
			if got.Decision != tt.want {
				t.Fatalf("got %s, want %s: %v", got.Decision, tt.want, got.Reasons)
			}
			if tt.want == Suggestion && !strings.Contains(strings.Join(got.Reasons, " "), "share no model words") {
				t.Errorf("missing reason to review differing model words: %v", got.Reasons)
			}
		})
	}
}
