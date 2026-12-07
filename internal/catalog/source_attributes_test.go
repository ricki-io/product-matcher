package catalog

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestImportRetainsDistinctSourceSpellingsInStableOrder(t *testing.T) {
	parts := []string{"#brand#=>Nordvik", "#color#=>Blue", "#brand#=>Othermaker", "#color#=>Bleu", "#color#=>Blue", "#brand#=>"}
	first, _, _ := parseAttributes(strings.Join(parts, "[|]"), "MPN")
	slices.Reverse(parts)
	reversed, _, _ := parseAttributes(strings.Join(parts, "[|]"), "MPN")
	if !reflect.DeepEqual(first, reversed) ||
		!slices.Equal(first.Brands, []string{"Nordvik", "Othermaker"}) ||
		!slices.Equal(first.Colours, []string{"Bleu", "Blue"}) {
		t.Fatalf("unexpected attributes: %+v, reversed: %+v", first, reversed)
	}
	if first.Brand() != "" {
		t.Errorf("conflicting brands resolved to %q", first.Brand())
	}
}

func TestLegacyCatalogueExplainsHowToRecoverSourceAttributes(t *testing.T) {
	db := filepath.Join(t.TempDir(), "legacy.db")
	cat, err := Create(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cat.db.Exec("PRAGMA user_version=0"); err != nil {
		t.Fatal(err)
	}
	cat.Close()
	if _, err := Open(db); err == nil || !strings.Contains(err.Error(), "matcher import --replace") {
		t.Fatalf("expected reimport instructions for a legacy catalogue, got %v", err)
	}
}
