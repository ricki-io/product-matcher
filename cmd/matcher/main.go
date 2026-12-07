// Command matcher imports product catalogues and finds, for one private
// product, the matching offers in the public stores a customer follows.
package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"productmatcher/internal/catalog"
	"productmatcher/internal/matcher"
)

const usage = `Usage:
  matcher import --zip FILE [--db FILE] [--per-store-limit N] [--replace]
  matcher import --private-csv FILE --public-csv FILE [--db FILE] [--replace]
  matcher match  [--private-store ID] --code CODE [--subcode SUB] --public-stores ID,ID [--limit N] [--explain] [--db FILE]

The database path defaults to $MATCHER_DB, then catalogue.db.
Run "matcher import -h" or "matcher match -h" for the flags of each command.`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "import":
		err = runImport(os.Args[2:])
	case "match":
		err = runMatch(os.Args[2:], os.Stdout)
	case "-h", "--help", "help":
		fmt.Println(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s\n", os.Args[1], usage)
		os.Exit(2)
	}
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func defaultDB() string {
	if p := os.Getenv("MATCHER_DB"); p != "" {
		return p
	}
	return "catalogue.db"
}

func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	zipPath := fs.String("zip", "", "ZIP archive containing the private and public CSV files")
	privatePath := fs.String("private-csv", "", "private catalogue CSV (instead of --zip)")
	publicPath := fs.String("public-csv", "", "public catalogue CSV (instead of --zip)")
	dbPath := fs.String("db", defaultDB(), "database file to create")
	limit := fs.Int("per-store-limit", 0, "keep at most N active rows per store (0 = all); limited stores never produce barcode connections")
	replace := fs.Bool("replace", false, "overwrite the database file if it exists")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var private, public io.Reader
	switch {
	case *zipPath != "":
		zr, err := zip.OpenReader(*zipPath)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			name := strings.ToLower(path.Base(f.Name))
			if f.FileInfo().IsDir() || strings.HasPrefix(name, ".") || strings.Contains(f.Name, "__MACOSX") || !strings.HasSuffix(name, ".csv") {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			switch {
			case strings.Contains(name, "private"):
				private = rc
			case strings.Contains(name, "public"):
				public = rc
			}
		}
		if private == nil || public == nil {
			return errors.New(`the archive must contain one CSV with "private" in its name and one with "public"`)
		}
	case *privatePath != "" && *publicPath != "":
		pf, err := os.Open(*privatePath)
		if err != nil {
			return err
		}
		defer pf.Close()
		qf, err := os.Open(*publicPath)
		if err != nil {
			return err
		}
		defer qf.Close()
		private, public = pf, qf
	default:
		return errors.New("pass --zip, or both --private-csv and --public-csv")
	}

	var stats catalog.ImportStats
	err := catalog.Build(*dbPath, *replace, func(cat *catalog.Catalog) error {
		var err error
		stats, err = cat.Import(private, public, catalog.ImportOptions{PerStoreLimit: *limit, Log: os.Stderr})
		return err
	})
	if err != nil {
		return err
	}
	return printJSON(os.Stdout, stats)
}

func runMatch(args []string, output io.Writer) error {
	fs := flag.NewFlagSet("match", flag.ContinueOnError)
	dbPath := fs.String("db", defaultDB(), "catalogue database built by the import command")
	store := fs.String("private-store", "", "private StoreID, required only when code and subcode match multiple stores")
	code := fs.String("code", "", "Code of the private product (required)")
	subcode := fs.String("subcode", "", "SubCode of the private product (empty is a valid value)")
	stores := fs.String("public-stores", "", "comma-separated public StoreIDs the customer follows (required)")
	limit := fs.Int("limit", 5, "maximum suggestions across all stores (0 = unlimited)")
	explain := fs.Bool("explain", false, "also list the excluded pairs with the reason for each")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *code == "" || *stores == "" {
		return errors.New("--code and --public-stores are required")
	}
	if *limit < 0 {
		return errors.New("--limit cannot be negative")
	}
	var storeIDs []string
	for _, s := range strings.Split(*stores, ",") {
		if s = strings.TrimSpace(s); s != "" {
			storeIDs = append(storeIDs, s)
		}
	}

	cat, err := catalog.Open(*dbPath)
	if err != nil {
		return err
	}
	defer cat.Close()

	out, err := cat.Match(catalog.Request{
		Private:      matcher.Identity{StoreID: *store, Code: *code, SubCode: *subcode},
		PublicStores: storeIDs,
		Limit:        *limit,
		Explain:      *explain,
	})
	if err != nil {
		return err
	}
	return printJSON(output, out)
}

func printJSON(output io.Writer, v any) error {
	enc := json.NewEncoder(output)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
