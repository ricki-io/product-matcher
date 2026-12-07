package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"productmatcher/internal/catalog"
	"productmatcher/internal/matcher"
)

func TestVariantDecisionsFromCSV(t *testing.T) {
	fixtures := "../../testdata/variants"
	db := filepath.Join(t.TempDir(), "catalogue.db")
	if err := runImport([]string{"--db", db, "--private-csv", filepath.Join(fixtures, "private.csv"), "--public-csv", filepath.Join(fixtures, "public.csv")}); err != nil {
		t.Fatal(err)
	}

	// Each store offers one variant of each queried product. All shoe offers
	// have the same store-local code, so assert the complete pair identity.
	check := func(t *testing.T, private, public matcher.Identity, decision matcher.Decision) catalog.MatchView {
		t.Helper()
		var stdout bytes.Buffer
		err := runMatch([]string{"--db", db, "--private-store", private.StoreID, "--code", private.Code,
			"--subcode", private.SubCode, "--public-stores", public.StoreID}, &stdout)
		if err != nil {
			t.Fatal(err)
		}
		var out catalog.Output
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		results := out.Connections
		if decision == matcher.Suggestion {
			results = out.Suggestions
		}
		if len(results) != 1 || len(out.Connections)+len(out.Suggestions) != 1 {
			t.Fatalf("want one %s for %+v, got %d connections and %d suggestions", decision, public, len(out.Connections), len(out.Suggestions))
		}
		got := results[0]
		if got.Private != private || got.Public.Identity != public || got.Decision != decision || got.Method != matcher.MethodExplicitBarcode {
			t.Fatalf("unexpected match for %+v: %+v", public, got)
		}
		return got
	}

	cap := matcher.Identity{StoreID: "10", Code: "CAP", SubCode: "L-XL"}
	shoe := matcher.Identity{StoreID: "10", Code: "SHOE", SubCode: "42"}
	shoeOffer := func(store string) matcher.Identity {
		return matcher.Identity{StoreID: store, Code: "S-8", SubCode: "42"}
	}

	t.Run("title colours with slash size", func(t *testing.T) {
		got := check(t, cap, matcher.Identity{StoreID: "20", Code: "C-7", SubCode: "L-XL"}, matcher.Suggestion)
		want := matcher.ColourConflict{Private: "grey", Public: "blue"}
		if conflict := got.Evidence.ColourConflict; conflict == nil || *conflict != want || got.Evidence.Size != matcher.SizeAgree {
			t.Errorf("expected matching size and conflicting colours: %+v", got.Evidence)
		}
	})
	t.Run("same model and translated colour", func(t *testing.T) {
		got := check(t, shoe, shoeOffer("20"), matcher.Connection)
		if !slices.Contains(got.Evidence.TitleSharedTokens, "ridge") || !slices.Equal(got.Public.Attributes.Colours, []string{"Bleu"}) || got.Evidence.ColourConflict != nil {
			t.Errorf("missing model or translated colour evidence: %+v", got)
		}
	})
	t.Run("different named model", func(t *testing.T) {
		got := check(t, shoe, shoeOffer("30"), matcher.Suggestion)
		if !strings.Contains(strings.Join(got.Reasons, " "), "share no model words") {
			t.Errorf("missing model disagreement: %v", got.Reasons)
		}
	})
	t.Run("order of conflicting brand entries", func(t *testing.T) {
		first := check(t, shoe, shoeOffer("40"), matcher.Suggestion)
		reversed := check(t, shoe, shoeOffer("50"), matcher.Suggestion)
		for _, got := range []catalog.MatchView{first, reversed} {
			if got.Evidence.Brand != matcher.BrandAmbiguous || !slices.Equal(got.Public.Attributes.Brands, []string{"Nordvik", "Othermaker"}) {
				t.Errorf("missing conflicting source brands: %+v", got)
			}
		}
		if !slices.Equal(first.Reasons, reversed.Reasons) {
			t.Errorf("reversing source brands changed the explanation: %v / %v", first.Reasons, reversed.Reasons)
		}
	})
	t.Run("conflicting structured colours", func(t *testing.T) {
		got := check(t, shoe, shoeOffer("60"), matcher.Suggestion)
		want := matcher.ColourConflict{Private: "blue", Public: "red"}
		if conflict := got.Evidence.ColourConflict; conflict == nil || *conflict != want {
			t.Errorf("missing structured colour conflict: %+v", got.Evidence)
		}
	})
}
