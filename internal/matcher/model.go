// Package matcher holds the pure matching logic: it normalises the evidence on
// two listings and decides what one private/public pair is. It knows nothing
// about files or databases.
package matcher

// Identity is the composite key of a listing. All three parts are strings and
// are never normalised: "007" and "7" are different codes, and an empty
// SubCode is a valid value.
type Identity struct {
	StoreID string `json:"store_id"`
	Code    string `json:"code"`
	SubCode string `json:"subcode"`
}

func (i Identity) Less(o Identity) bool {
	if i.StoreID != o.StoreID {
		return i.StoreID < o.StoreID
	}
	if i.Code != o.Code {
		return i.Code < o.Code
	}
	return i.SubCode < o.SubCode
}

// Barcode is one barcode-like attribute exactly as the source wrote it. The
// key is kept because it says where the value came from.
type Barcode struct {
	Key string `json:"key"`
	Raw string `json:"raw"`
}

// SourceAttributes keeps the distinct source spellings of the two descriptive
// attributes used for matching. Import orders the values for reproducible output.
type SourceAttributes struct {
	Brands  []string `json:"#brand#,omitempty"`
	Colours []string `json:"#color#,omitempty"`
}

type Listing struct {
	Identity
	Title        string
	SubTitle     string
	Brand        string
	Attributes   SourceAttributes
	CategoryTags string
	ModelRef     string // Normalised private REF or public MPN, depending on source.
	URL          string
	Price        string
	Currency     string
	UpdatedAt    string
	Barcodes     []Barcode
}
