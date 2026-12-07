// Package catalog stores listings in SQLite, builds the indexes used to find
// candidates, and runs a match for one private product.
package catalog

import (
	"database/sql"
	"errors"
	"fmt"
	"os"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Values of listings.env.
const (
	envPrivate = "private"
	envPublic  = "public"
)

const schema = `
PRAGMA user_version = 1;
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);

-- One row per imported store. complete = 0 when a row limit cut the store
-- short, which stops barcode-group connections for that store.
CREATE TABLE stores (
  env       TEXT NOT NULL,
  store_id  TEXT NOT NULL,
  listings  INTEGER NOT NULL,
  complete  INTEGER NOT NULL,
  PRIMARY KEY (env, store_id)
);

-- A listing is identified by (store_id, code, subcode), all kept as text.
CREATE TABLE listings (
  id            INTEGER PRIMARY KEY,
  env           TEXT NOT NULL,
  store_id      TEXT NOT NULL,
  code          TEXT NOT NULL,
  subcode       TEXT NOT NULL,
  title         TEXT NOT NULL,
  subtitle      TEXT NOT NULL,
  brand         TEXT NOT NULL,
  category_tags TEXT NOT NULL,
  url           TEXT NOT NULL,
  price         TEXT NOT NULL,
  currency      TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  model_ref     TEXT NOT NULL DEFAULT '',
  source_attributes TEXT NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX listings_identity ON listings (env, store_id, code, subcode);

-- Every barcode-like attribute with its original key and raw value. gtin is
-- the validated 14-digit form, NULL when invalid or when the key is EAN_INVALID.
CREATE TABLE barcodes (
  listing_id INTEGER NOT NULL,
  key        TEXT NOT NULL,
  raw        TEXT NOT NULL,
  gtin       TEXT
);

-- Search words of public listings (brand and title).
CREATE TABLE tokens (
  token      TEXT NOT NULL,
  store_id   TEXT NOT NULL,
  listing_id INTEGER NOT NULL
);
`

// Built after the bulk load: sorting once is much faster than maintaining
// the indexes row by row.
const indexes = `
CREATE INDEX barcodes_listing ON barcodes (listing_id);
CREATE INDEX barcodes_gtin ON barcodes (gtin) WHERE gtin IS NOT NULL;
CREATE INDEX tokens_lookup ON tokens (token, store_id, listing_id);
`

type Catalog struct {
	db *sql.DB
}

func Create(path string) (*Catalog, error) {
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("%s already exists", path)
	}
	c, err := open(path)
	if err != nil {
		return nil, err
	}
	// The database is rebuilt from the CSVs if an import fails, so durability
	// is traded for import speed.
	for _, stmt := range []string{"PRAGMA journal_mode = OFF", "PRAGMA synchronous = OFF", "PRAGMA cache_size = -262144", schema} {
		if _, err := c.db.Exec(stmt); err != nil {
			c.Close()
			return nil, err
		}
	}
	return c, nil
}

// Build creates the catalogue at path. The database is filled in a temporary
// file beside it and moved into place only when fill succeeds. A failed import
// therefore never leaves a half-built catalogue and, with replace, never
// destroys the one that was there.
func Build(path string, replace bool, fill func(*Catalog) error) error {
	if _, err := os.Stat(path); err == nil && !replace {
		return fmt.Errorf("%s already exists; remove it or pass --replace", path)
	}
	tmp := path + ".importing.db"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c, err := Create(tmp)
	if err != nil {
		return err
	}
	err = fill(c)
	if cerr := c.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func Open(path string) (*Catalog, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("catalogue database %s not found: run the import command first", path)
	}
	c, err := open(path)
	if err != nil {
		if sqliteErr, ok := errors.AsType[*sqlite.Error](err); ok && sqliteErr.Code() == sqlite3.SQLITE_NOTADB {
			return nil, fmt.Errorf("%s is not a matcher catalogue database: run matcher import first (%w)", path, err)
		}
		return nil, err
	}
	var version int
	if err := c.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		c.Close()
		return nil, err
	}
	if version != 1 {
		c.Close()
		return nil, fmt.Errorf("unsupported catalogue schema version %d: re-import the source CSVs or ZIP with matcher import --replace to retain brand and colour attributes", version)
	}
	return c, nil
}

func open(path string) (*Catalog, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Catalog{db: db}, nil
}

func (c *Catalog) Close() error { return c.db.Close() }
