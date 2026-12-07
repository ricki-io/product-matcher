package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"productmatcher/internal/matcher"
)

// importFixtures runs the real import on the synthetic CSVs in testdata.
func importFixtures(t *testing.T, opts ImportOptions) (*Catalog, ImportStats) {
	t.Helper()
	private, err := os.Open("../../testdata/fixtures/private.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer private.Close()
	public, err := os.Open("../../testdata/fixtures/public.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer public.Close()

	cat, err := Create(filepath.Join(t.TempDir(), "catalogue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	stats, err := cat.Import(private, public, opts)
	if err != nil {
		t.Fatal(err)
	}
	return cat, stats
}

func match(t *testing.T, cat *Catalog, code string, limit int, stores ...string) *Output {
	t.Helper()
	out, err := cat.Match(Request{
		Private:      matcher.Identity{StoreID: "10", Code: code},
		PublicStores: stores,
		Limit:        limit,
		Explain:      true,
		Now:          time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// ids lists matches as "store/code/subcode" in output order.
func ids(ms []MatchView) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Public.StoreID+"/"+m.Public.Code+"/"+m.Public.SubCode)
	}
	return strings.Join(out, " ")
}

func find(t *testing.T, ms []MatchView, id string) MatchView {
	t.Helper()
	for _, m := range ms {
		if m.Public.StoreID+"/"+m.Public.Code+"/"+m.Public.SubCode == id {
			return m
		}
	}
	t.Fatalf("%s not found in %s", id, ids(ms))
	return MatchView{}
}

func TestOpenNonDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "products.csv")
	if err := os.WriteFile(path, []byte("code,title\nGLOVE-XL,Gloves\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cat, err := Open(path)
	if err == nil {
		cat.Close()
		t.Fatal("Open accepted a CSV as a catalogue database")
	}
	if !strings.Contains(err.Error(), path+" is not a matcher catalogue database: run matcher import first") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestImportStats(t *testing.T) {
	_, stats := importFixtures(t, ImportOptions{})
	if stats.Private.Imported != 5 || stats.Private.Inactive != 1 {
		t.Errorf("private: imported %d, inactive %d; want 5 and 1", stats.Private.Imported, stats.Private.Inactive)
	}
	if stats.Public.Imported != 27 || stats.Public.Stores != 3 {
		t.Errorf("public: imported %d from %d stores; want 27 from 3", stats.Public.Imported, stats.Public.Stores)
	}
	if stats.Sampled {
		t.Error("a full import must not be marked as sampled")
	}
}

// The example the README opens with.
func TestBundledExample(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	out := match(t, cat, "GLOVE-XL", 5, "20", "30")

	if got, want := ids(out.Connections), "20/G100/G100-XL"; got != want {
		t.Errorf("connections = %s, want %s", got, want)
	}
	// Strongest first: inferred barcode with the same size, then text matches
	// with a confirmed size, then the one whose size is missing.
	if got, want := ids(out.Suggestions), "30/900/900-4 30/906/906-7 30/905/"; got != want {
		t.Errorf("suggestions = %s, want %s", got, want)
	}

	conn := out.Connections[0]
	if conn.Method != matcher.MethodExplicitBarcode || conn.Source != Source || conn.CreatedAt != "2026-12-05T12:00:00Z" {
		t.Errorf("connection metadata: method %q, source %q, created %q", conn.Method, conn.Source, conn.CreatedAt)
	}
	if conn.Public.UpdatedAt == "" || conn.Public.URL == "" || conn.Public.Title == "" {
		t.Errorf("connection lacks public listing details for review: %+v", conn.Public)
	}
	if conn.Evidence.SharedGTIN != "02000000000015" {
		t.Errorf("13-digit and 14-digit barcodes should meet as %q, got %q", "02000000000015", conn.Evidence.SharedGTIN)
	}

	// The wrong-size listings the README explains.
	for id, why := range map[string]string{
		"30/900/900-2":   "cannot outweigh a size conflict", // same inferred barcode, size M
		"30/906/906-2":   "size conflict",                   // no barcode, "Noir M"
		"20/G100/G100-M": "explicit barcodes differ",        // its own barcode says it is another variant
	} {
		m := find(t, out.Excluded, id)
		if !strings.Contains(strings.Join(m.Reasons, " | "), why) {
			t.Errorf("%s: reasons %q do not mention %q", id, m.Reasons, why)
		}
	}
}

func TestDistinctSubcodesSurvive(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	out := match(t, cat, "GLOVE-XL", 5, "30")
	// Four listings share Code 900 and one inferred barcode. Each keeps its
	// own identity and its own decision.
	find(t, out.Suggestions, "30/900/900-4")
	for _, id := range []string{"30/900/900-1", "30/900/900-2", "30/900/900-3"} {
		find(t, out.Excluded, id)
	}
	group := find(t, out.Suggestions, "30/900/900-4").Evidence.BarcodeGroup
	if group == nil || group.Listings != 4 || group.DistinctSizes != 4 {
		t.Errorf("barcode group = %+v, want 4 listings across 4 sizes", group)
	}
}

func TestEquivalentSizesAndDuplicateListingsConnect(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	out := match(t, cat, "SHOE-4313", 5, "20", "30")
	// Private "431/3"; store 20 lists the variant twice, as "43.1/3" and "43 1/3".
	if got, want := ids(out.Connections), "20/S200/S200-43 20/S200/S200-43.0"; got != want {
		t.Errorf("connections = %s, want %s", got, want)
	}
	// Store 30 copies one inferred barcode across sizes: same size is a
	// suggestion, the others are excluded.
	if got, want := ids(out.Suggestions), "30/950/950-1"; got != want {
		t.Errorf("suggestions = %s, want %s", got, want)
	}
	find(t, out.Excluded, "30/950/950-2")
	find(t, out.Excluded, "30/950/950-3")
	find(t, out.Excluded, "20/S200/S200-44")
}

func TestBarcodeCollisionIsExcluded(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	out := match(t, cat, "BAND-TU", 5, "20", "30")
	if len(out.Connections)+len(out.Suggestions) != 0 {
		t.Fatalf("a headband must not match a headlamp: %s %s", ids(out.Connections), ids(out.Suggestions))
	}
	m := find(t, out.Excluded, "20/L300/")
	if m.Evidence.SharedGTIN == "" || !strings.Contains(strings.Join(m.Reasons, " | "), "unrelated products") {
		t.Errorf("expected an explained barcode collision, got %+v", m)
	}
}

func TestBarcodeCollisionDoesNotDisplacePlausibleShirt(t *testing.T) {
	cat, _ := importInline(t,
		"10,TOP,,Summit Ridge shirt homme,XL,,#brand#=>Nordvik[|]EAN=>2000000000015,1\n",
		"20,PANTS,,Pantalon femme,XL,,#brand#=>Nordvik[|]EAN=>2000000000015,1\n"+
			"30,SHIRT,,Summit Ridge shirt homme,XL,,#brand#=>Nordvik,1\n")
	out := match(t, cat, "TOP", 1, "20", "30")
	if len(out.Connections) != 0 || ids(out.Suggestions) != "30/SHIRT/" || out.SuggestionsFound != 1 {
		t.Fatalf("connections %s, suggestions %s (%d before limit)", ids(out.Connections), ids(out.Suggestions), out.SuggestionsFound)
	}
	collision := find(t, out.Excluded, "20/PANTS/")
	reasons := strings.Join(collision.Reasons, " ")
	if collision.Evidence.SharedGTIN != "02000000000015" || !strings.Contains(reasons, "different product types") || !strings.Contains(reasons, "different intended wearers") {
		t.Fatalf("missing evidence for barcode collision: %+v", collision)
	}
}

func TestUnfollowedStoresAreExcluded(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	// Store 40 has a listing that would connect, but it is not followed here.
	out := match(t, cat, "GLOVE-XL", 5, "20", "30")
	all := ids(out.Connections) + " " + ids(out.Suggestions) + " " + ids(out.Excluded)
	if strings.Contains(all, "40/") {
		t.Errorf("store 40 was not requested but appears in: %s", all)
	}
	// When it is followed, it connects.
	out = match(t, cat, "GLOVE-XL", 5, "40")
	if got, want := ids(out.Connections), "40/X1/X1-XL"; got != want {
		t.Errorf("connections = %s, want %s", got, want)
	}
}

func TestSuggestionLimitIsGlobalAndDeterministic(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	// Eight equally good suggestions across two stores, plus one connection.
	want := "20/B401/ 20/B402/ 20/B403/ 20/B404/ 30/910/"
	for i := 0; i < 3; i++ {
		out := match(t, cat, "BALL-1", 5, "30", "20")
		if got := ids(out.Suggestions); got != want {
			t.Fatalf("run %d: suggestions = %s, want %s", i, got, want)
		}
		if out.SuggestionsFound != 8 {
			t.Errorf("found %d suggestions before the limit, want 8", out.SuggestionsFound)
		}
		// The connection does not use one of the five slots.
		if got := ids(out.Connections); got != "20/B400/B400-TU" {
			t.Errorf("connections = %s, want 20/B400/B400-TU", got)
		}
	}
	if out := match(t, cat, "BALL-1", 2, "20", "30"); ids(out.Suggestions) != "20/B401/ 20/B402/" {
		t.Errorf("limit 2: suggestions = %s", ids(out.Suggestions))
	}
	if out := match(t, cat, "BALL-1", 0, "20", "30"); len(out.Suggestions) != 8 || len(out.Connections) != 1 {
		t.Errorf("limit 0 should keep the connection and all eight suggestions")
	}
}

func TestOptionalPrivateStore(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	req := Request{Private: matcher.Identity{Code: "GLOVE-XL"}, PublicStores: []string{"20"}}
	out, err := cat.Match(req)
	if err != nil || out.Private.StoreID != "10" {
		t.Fatalf("unique private listing: %v, %v", out, err)
	}

	if _, err := cat.db.Exec(`INSERT INTO stores VALUES ('private','11',1,1);
        INSERT INTO listings (env,store_id,code,subcode,title,subtitle,brand,category_tags,url,price,currency,updated_at)
        VALUES ('private','11','GLOVE-XL','','','','','','','','','')`); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.Match(req); err == nil || !strings.Contains(err.Error(), "--private-store") {
		t.Fatalf("ambiguous lookup: %v", err)
	}
	req.Private.StoreID = "10"
	if _, err := cat.Match(req); err != nil {
		t.Fatal(err)
	}
}

func TestIdenticalSellerCodeInAnotherShopIsNotAMatch(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	// Store 20 has an unrelated yoga mat whose Code is also "GLOVE-XL".
	out := match(t, cat, "GLOVE-XL", 5, "20")
	all := ids(out.Connections) + " " + ids(out.Suggestions)
	if strings.Contains(all, "20/GLOVE-XL/") {
		t.Errorf("a shared seller code produced a match: %s", all)
	}
}

// The same pair is a connection in a complete import and only a suggestion
// when the store was cut short: a sample cannot show a barcode is unique.
func TestPartialImportBlocksBarcodeConnections(t *testing.T) {
	full, _ := importFixtures(t, ImportOptions{})
	if got := ids(match(t, full, "GLOVE-XL", 5, "20").Connections); got != "20/G100/G100-XL" {
		t.Fatalf("complete import: connections = %s", got)
	}

	sampled, stats := importFixtures(t, ImportOptions{PerStoreLimit: 3})
	if !stats.Sampled {
		t.Fatal("import with a row limit should be marked as sampled")
	}
	out := match(t, sampled, "GLOVE-XL", 5, "20")
	if len(out.Connections) != 0 {
		t.Fatalf("partial import: got connections %s, want none", ids(out.Connections))
	}
	m := find(t, out.Suggestions, "20/G100/G100-XL")
	if !strings.Contains(strings.Join(m.Reasons, " | "), "imported partially") {
		t.Errorf("reasons %q do not mention the partial import", m.Reasons)
	}
	if len(out.Notes) == 0 {
		t.Error("the output should note that the store was imported partially")
	}
}

func TestUnknownProductAndStore(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	if _, err := cat.Match(Request{Private: matcher.Identity{StoreID: "10", Code: "NOPE"}, PublicStores: []string{"20"}}); err == nil {
		t.Error("an unknown private product should be an error")
	}
	// The inactive private row was not imported.
	if _, err := cat.Match(Request{Private: matcher.Identity{StoreID: "10", Code: "OLD-1"}, PublicStores: []string{"20"}}); err == nil {
		t.Error("an inactive private product should not be found")
	}
	out := match(t, cat, "GLOVE-XL", 5, "999")
	if len(out.Notes) == 0 || len(out.Connections)+len(out.Suggestions) != 0 {
		t.Errorf("an unknown store should give an empty result with a note, got %+v", out)
	}
}

// A failed import must not cost the catalogue that was already there.
func TestFailedReplaceKeepsThePreviousCatalogue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalogue.db")
	importInto := func(private, public string) func(*Catalog) error {
		return func(c *Catalog) error {
			_, err := c.Import(strings.NewReader(private), strings.NewReader(public), ImportOptions{})
			return err
		}
	}
	fixture := func(name string) string {
		b, err := os.ReadFile("../../testdata/fixtures/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	good := importInto(fixture("private.csv"), fixture("public.csv"))
	bad := importInto("not,a,catalogue\n1,2,3\n", "not,a,catalogue\n1,2,3\n")

	if err := Build(path, false, good); err != nil {
		t.Fatal(err)
	}
	if err := Build(path, false, good); err == nil {
		t.Error("building over an existing catalogue without replace should fail")
	}
	if err := Build(path, true, bad); err == nil {
		t.Fatal("a malformed CSV should fail the import")
	}
	cat, err := Open(path)
	if err != nil {
		t.Fatalf("the previous catalogue is gone: %v", err)
	}
	if out := match(t, cat, "GLOVE-XL", 5, "20"); len(out.Connections) != 1 {
		t.Errorf("the previous catalogue should still answer, got %d connections", len(out.Connections))
	}
	cat.Close()
	if left, _ := filepath.Glob(path + ".*"); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
	if err := Build(path, true, good); err != nil {
		t.Errorf("a good replacement should succeed: %v", err)
	}
}

// A text-only suggestion cannot rest on words that are common in the store.
func TestCommonWordsDoNotCarryATextSuggestion(t *testing.T) {
	cat, _ := importFixtures(t, ImportOptions{})
	// "ballon", "match" and "replica" are each on five listings of store 20.
	if got := match(t, cat, "BALL-1", 5, "20").SuggestionsFound; got != 4 {
		t.Fatalf("baseline: %d text suggestions, want 4", got)
	}
	defer func(n int) { commonWordListings = n }(commonWordListings)
	commonWordListings = 3 // now every one of those words is common
	out := match(t, cat, "BALL-1", 5, "20")
	if out.SuggestionsFound != 0 {
		t.Errorf("suggestions = %s, want none when all shared words are common", ids(out.Suggestions))
	}
	// The barcode connection does not depend on word rarity.
	if got := ids(out.Connections); got != "20/B400/B400-TU" {
		t.Errorf("connections = %s, want 20/B400/B400-TU", got)
	}
}

func TestImportModelReferenceBySource(t *testing.T) {
	attributes := "REF=>ZX-1234 Black 42[|]MPN=>ZX1234[|]MPN=>zx-1234"
	for _, tc := range []struct{ field, raw, want string }{
		{"REF", attributes, "ZX1234BLACK42"},
		{"MPN", attributes, "ZX1234"},
		{"MPN", attributes + "[|]MPN=>ZX9876", ""},
		{"MPN", "REF=>ZX1234[|]MPN=><img src=12>", ""},
	} {
		_, _, ref := parseAttributes(tc.raw, tc.field)
		if ref != tc.want {
			t.Errorf("%s in %q: got %q, want %q", tc.field, tc.raw, ref, tc.want)
		}
	}
}

// The barcode group is built from the imported store, so this checks the
// whole path: one silent listing connects, two silent listings do not.
func TestSizelessProductConnectsOnUniqueBarcode(t *testing.T) {
	const header = "StoreID,Code,SubCode,Title,SubTitle,CategoryTags,Attributes,Active\n"
	private := header + "10,LAMP,,Lampe frontale Tikka 300 lumens,,Eclairage,EAN=>02000000000046[|]#brand#=>LUMINA,1\n"
	public := header +
		"20,L1,,Lumina - Lampe frontale Tikka 300,,Eclairage,EAN=>2000000000046[|]#brand#=>Lumina,1\n" +
		"30,L2,A,Lumina - Lampe frontale Tikka 300,,Eclairage,EAN=>2000000000046[|]#brand#=>Lumina,1\n" +
		"30,L2,B,Lumina - Lampe frontale Tikka 300,,Eclairage,EAN=>2000000000046[|]#brand#=>Lumina,1\n" +
		"40,L3,,Lumina - Lampe frontale Tikka 300,,Eclairage,EAN_DEDUCTED=>2000000000046[|]#brand#=>Lumina,1\n"
	cat, err := Create(filepath.Join(t.TempDir(), "catalogue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	if _, err := cat.Import(strings.NewReader(private), strings.NewReader(public), ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	out := match(t, cat, "LAMP", 5, "20", "30", "40")
	if got := ids(out.Connections); got != "20/L1/" {
		t.Fatalf("connections = %q, want 20/L1/", got)
	}
	if got, want := ids(out.Suggestions), "30/L2/A 30/L2/B 40/L3/"; got != want {
		t.Fatalf("suggestions = %q, want %q", got, want)
	}
}

func importInline(t *testing.T, private, public string) (*Catalog, ImportStats) {
	t.Helper()
	const header = "StoreID,Code,SubCode,Title,SubTitle,CategoryTags,Attributes,Active\n"
	cat, err := Create(filepath.Join(t.TempDir(), "catalogue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	stats, err := cat.Import(strings.NewReader(header+private), strings.NewReader(header+public), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return cat, stats
}

// Only rows with Active = 1 are imported. An identity that occurs on several
// active rows is one listing and keeps its first active row.
func TestImportSkipsInactiveAndRepeatedIdentities(t *testing.T) {
	const glove = "Gants Ridge Noir,XL,Gants,EAN=>2000000000015[|]#brand#=>Nordvik"
	cat, stats := importInline(t, "10,GL,,"+glove+",1\n",
		"20,A,1,"+glove+",0\n"+
			"30,A,1,"+glove+",-1\n"+
			"40,A,1,"+glove+",1\n"+
			"40,A,1,Gants Summit Noir,M,Gants,#brand#=>Nordvik,1\n"+
			"50,A,1,Gants Summit Noir,M,Gants,#brand#=>Nordvik,0\n"+
			"50,A,1,"+glove+",1\n")
	if got := stats.Public; got.Imported != 2 || got.Inactive != 3 || got.Duplicates != 1 || got.Stores != 2 {
		t.Fatalf("public: imported %d, inactive %d, duplicates %d, stores %d; want 2, 3, 1, 2",
			got.Imported, got.Inactive, got.Duplicates, got.Stores)
	}
	out := match(t, cat, "GL", 5, "20", "30", "40", "50")
	if got, want := ids(out.Connections), "40/A/1 50/A/1"; got != want {
		t.Errorf("connections = %q, want %q", got, want)
	}
	if len(out.Suggestions) != 0 || out.ExcludedCount != 0 || len(out.Notes) != 2 {
		t.Errorf("inactive listings must leave no trace: %d suggestions, %d excluded, notes %q",
			len(out.Suggestions), out.ExcludedCount, out.Notes)
	}
}

// A listing that carries the barcode and also flags it EAN_INVALID does not
// hold it, so it must not make the barcode look reused in its store.
func TestInvalidFlaggedListingIsNotPartOfTheBarcodeGroup(t *testing.T) {
	cat, _ := importInline(t,
		"10,GL,,Gants Ridge Noir,XL,Gants,EAN=>2000000000015[|]#brand#=>Nordvik,1\n",
		"20,A,1,Gants Ridge Noir,XL,Gants,EAN=>2000000000015[|]#brand#=>Nordvik,1\n"+
			"20,B,1,Gants Summit Noir,M,Gants,EAN=>2000000000015[|]EAN_INVALID=>2000000000015[|]#brand#=>Nordvik,1\n"+
			"30,A,1,Gants Ridge Noir,XL,Gants,EAN=>2000000000015[|]#brand#=>Nordvik,1\n"+
			"30,B,1,Gants Summit Noir,M,Gants,EAN=>2000000000015[|]#brand#=>Nordvik,1\n")
	out := match(t, cat, "GL", 5, "20", "30")
	if got := ids(out.Connections); got != "20/A/1" {
		t.Fatalf("connections = %q, want 20/A/1", got)
	}
	if group := out.Connections[0].Evidence.BarcodeGroup; group == nil || group.Listings != 1 {
		t.Errorf("barcode group = %+v, want one listing", group)
	}
	// Store 30 really does reuse the barcode across sizes.
	m := find(t, out.Suggestions, "30/A/1")
	if !strings.Contains(strings.Join(m.Reasons, " | "), "repeated across listings") {
		t.Errorf("reasons %q do not mention the repeated barcode", m.Reasons)
	}
	if !strings.Contains(ids(out.Excluded), "20/B/1") {
		t.Errorf("the flagged listing should still be compared and excluded, got %s", ids(out.Excluded))
	}
}

func TestRetrieveModelBehindThreeRarerDescriptors(t *testing.T) {
	const header = "StoreID,Code,SubCode,Title,SubTitle,CategoryTags,Attributes,Active\n"
	private := header + "10,R,,Ridge 3 chaussures noir trail,40.5,Shoes,#brand#=>Nordvik,1\n"
	// The three descriptors only occur once each. The two real variants
	// are searchable by their model; the competing store uses English titles.
	public := header + "20,D,,Chaussures noir trail,40.5,Shoes,#brand#=>Othermaker,1\n" +
		"20,R,39,Ridge 3 Shoes,| Pearl Ivory | 39 |,Shoes,#brand#=>Nordvik,1\n" +
		"20,R,405,Ridge 3 Shoes,| Pearl Ivory | 40.5 |,Shoes,#brand#=>Nordvik,1\n"
	cat, err := Create(filepath.Join(t.TempDir(), "catalogue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	if _, err := cat.Import(strings.NewReader(private), strings.NewReader(public), ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	out := match(t, cat, "R", 1, "20")
	if got := ids(out.Suggestions); got != "20/R/405" || out.SuggestionsFound != 1 || out.Suggestions[0].Evidence.Size != matcher.SizeAgree {
		t.Fatalf("expected one size-confirmed suggestion, got %s (%d eligible)", got, out.SuggestionsFound)
	}
	if len(out.Connections) != 0 || !strings.Contains(ids(out.Excluded), "20/R/39") {
		t.Fatalf("expected wrong size exclusion: %+v", out)
	}
}
