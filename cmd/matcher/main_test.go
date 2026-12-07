package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"productmatcher/internal/catalog"
)

func TestMatchFlags(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "catalogue.db")
	fixtures := "../../testdata/fixtures"
	private, err := os.ReadFile(filepath.Join(fixtures, "private.csv"))
	if err != nil {
		t.Fatal(err)
	}
	// Give GLOVE-XL a second private store while BALL-1 remains unique.
	var extra string
	for _, row := range strings.Split(string(private), "\n") {
		if strings.HasPrefix(row, "10,GLOVE-XL,") {
			extra = strings.Replace(row, "10,", "11,", 1)
			break
		}
	}
	if extra == "" {
		t.Fatal("missing GLOVE-XL fixture")
	}
	privatePath := filepath.Join(dir, "private.csv")
	if err := os.WriteFile(privatePath, []byte(strings.TrimRight(string(private), "\r\n")+"\n"+extra+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runImport([]string{"--db", db, "--private-csv", privatePath, "--public-csv", filepath.Join(fixtures, "public.csv")}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		flags []string
		want  int
	}{
		{"default limit", nil, 5},
		{"unlimited", []string{"--limit", "0"}, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--db", db, "--code", "BALL-1", "--public-stores", "20,30"}
			var stdout bytes.Buffer
			if err := runMatch(append(args, tc.flags...), &stdout); err != nil {
				t.Fatal(err)
			}
			var result catalog.Output
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Private.StoreID != "10" || len(result.Suggestions) != tc.want {
				t.Fatalf("got store %q and %d suggestions, want store 10 and %d", result.Private.StoreID, len(result.Suggestions), tc.want)
			}
		})
	}

	t.Run("ambiguous private store", func(t *testing.T) {
		args := []string{"--db", db, "--code", "GLOVE-XL", "--public-stores", "20"}
		var stdout bytes.Buffer
		if err := runMatch(args, &stdout); err == nil || !strings.Contains(err.Error(), "--private-store") {
			t.Fatalf("expected guidance to pass --private-store, got %v", err)
		}
		if err := runMatch(append(args, "--private-store", "10"), &stdout); err != nil {
			t.Fatal(err)
		}
	})
}
