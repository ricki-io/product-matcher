package matcher

import "testing"

func TestManufacturerReferenceOnlyRanksCompatibleSuggestions(t *testing.T) {
	private := Listing{Title: "Summit Trail noir", Brand: "Arena", SubTitle: "42", ModelRef: "AB1234BLK42"}
	public := Listing{Title: "Summit Trail noir", Brand: "Arena", SubTitle: "42", ModelRef: "AB1234"}
	other := public
	other.Code, other.ModelRef = "01", "AB5678"
	public.Code = "02"
	store := StoreEvidence{DistinctiveWords: toSet("summit")}
	matches := []Match{
		{Public: other, Result: Compare(private, other, store)},
		{Public: public, Result: Compare(private, public, store)},
	}
	SortSuggestions(matches)
	if got := matches[0]; got.Public.Code != "02" || got.Result.Decision != Suggestion || got.Result.Evidence.MatchedMPN != "AB1234" {
		t.Fatalf("unexpected first suggestion: %+v", got)
	}
	for _, edit := range []func(*Listing){
		func(l *Listing) { l.SubTitle = "" },
		func(l *Listing) { l.SubTitle = "41" },
		func(l *Listing) { l.Brand = "Arena Athletics" },
		func(l *Listing) { l.Title = "Unrelated product" },
	} {
		l := public
		edit(&l)
		if got := Compare(private, l, store); got.Evidence.MatchedMPN != "" || got.Decision == Connection {
			t.Fatalf("unexpected reference evidence: %+v", got)
		}
	}
}

func TestNormalizeModelRef(t *testing.T) {
	for raw, want := range map[string]string{
		" ab-1234 ": "AB1234", "AB1234 BLK 42": "AB1234BLK42",
		"1234567": "", "MODELNAME": "", "AB12": "", "AB1234|CD2345": "", "<img src=1234>": "",
	} {
		if got := NormalizeModelRef(raw); got != want {
			t.Errorf("NormalizeModelRef(%q) = %q, want %q", raw, got, want)
		}
	}
}
