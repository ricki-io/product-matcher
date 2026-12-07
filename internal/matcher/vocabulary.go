package matcher

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
)

//go:embed vocabulary/*.json
var languageFiles embed.FS

// Each language maps stable class names to local words. The matcher uses a
// single lookup per category so one listing can contain several languages.
type languageVocabulary struct {
	Colours           map[string][]string `json:"colours"`
	ProductTypes      map[string][]string `json:"product_types"`
	AgeGroups         map[string][]string `json:"age_groups"`
	GenderLabels      map[string][]string `json:"gender_labels"`
	Descriptive       []string            `json:"descriptive"`
	Unisex            []string            `json:"unisex"`
	Multicolour       []string            `json:"multicolour"`
	ColourJoiners     []string            `json:"colour_joiners"`
	Stopwords         []string            `json:"stopwords"`
	GenericBrandWords []string            `json:"generic_brand_words"`
}

var (
	colourFamilies    = map[string]string{}
	productTypes      = map[string]string{}
	ageGroups         = map[string]string{}
	genderLabels      = map[string]string{}
	descriptiveWords  = map[string]bool{}
	unisexWords       = map[string]bool{}
	multicolourWords  = map[string]bool{}
	colourJoiners     = map[string]bool{}
	stopwords         = map[string]bool{}
	genericBrandWords = map[string]bool{}
)

func init() {
	files, err := fs.Glob(languageFiles, "vocabulary/*.json")
	if err != nil {
		panic(err)
	}
	for _, path := range files {
		data, err := languageFiles.ReadFile(path)
		if err != nil {
			panic(err)
		}
		var lang languageVocabulary
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if !json.Valid(data) {
			panic(path + ": invalid JSON")
		}
		if err := decoder.Decode(&lang); err != nil {
			panic(fmt.Errorf("%s: %w", path, err))
		}
		addAliases(path, colourFamilies, lang.Colours)
		addAliases(path, productTypes, lang.ProductTypes)
		addAliases(path, ageGroups, lang.AgeGroups)
		addAliases(path, genderLabels, lang.GenderLabels)
		addWords(descriptiveWords, lang.Descriptive)
		addWords(unisexWords, lang.Unisex)
		addWords(multicolourWords, lang.Multicolour)
		addWords(colourJoiners, lang.ColourJoiners)
		addWords(stopwords, lang.Stopwords)
		addWords(genericBrandWords, lang.GenericBrandWords)
	}
}

func addAliases(path string, index map[string]string, classes map[string][]string) {
	for class, aliases := range classes {
		for _, alias := range aliases {
			word := Fold(alias)
			if prev, exists := index[word]; exists && prev != class {
				panic(fmt.Errorf("%s: %q maps to both %q and %q", path, word, prev, class))
			}
			index[word] = class
		}
	}
}

func addWords(set map[string]bool, words []string) {
	for _, word := range words {
		set[Fold(word)] = true
	}
}
