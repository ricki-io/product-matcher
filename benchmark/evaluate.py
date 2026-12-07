"""Replay a catalogue review through the matcher CLI (Python 3, standard library)."""

import argparse
import csv
import json
import sqlite3
import subprocess
import tempfile
from collections import Counter
from pathlib import Path

FIELDS = ("store", "code", "subcode")
ROOT = Path(__file__).resolve().parents[1]
LIMIT = 5


def read_reviews(path):
    queries = {}
    with path.open(newline="", encoding="utf-8") as source:
        for row in csv.DictReader(source):
            private = tuple(row["private_" + key] for key in FIELDS)
            public = tuple(row["public_" + key] for key in FIELDS)
            labels = queries.setdefault(private, {})
            if public == ("", "", "") and row["verdict"] == "query":
                continue
            if (not all(private[:2]) or not all(public[:2]) or public in labels
                    or row["verdict"] not in ("same", "different", "uncertain")):
                raise ValueError(f"Invalid or duplicate verdict for {private}, {public}")
            labels[public] = row["verdict"]
    if not queries:
        raise ValueError("No queries in the review file")
    return queries


def ratio(a, b):
    return f"{a}/{b} ({a / b:.1%})" if b else "n/a (zero denominator)"


def identity(listing):
    return tuple(listing[key] for key in ("store_id", "code", "subcode"))


def identities(output, kind):
    return [identity(match["public"]) for match in output[kind]]


def build_matcher(directory):
    binary = Path(directory) / "matcher"
    subprocess.run(["go", "build", "-o", binary, "./cmd/matcher"], cwd=ROOT, check=True)
    return binary


def run_match(binary, database, private, limit, stores, explain=False):
    cmd = [binary, "match", "--db", database, "--private-store", private[0], "--code", private[1],
           "--subcode", private[2], "--public-stores", stores, "--limit", str(limit)]
    if explain:
        cmd.append("--explain")
    result = json.loads(subprocess.check_output(cmd))
    if not all(s["fully_imported"] for s in result["stores"]):
        raise ValueError("The benchmark requires the full supplied catalogue")
    return result


def trace_targets(binary, database, reviews):
    """Locate designated counterparts within the normal retrieval and ranking workflow."""
    counts = Counter()
    confirmed_queries = 0
    with sqlite3.connect(database.resolve().as_uri() + "?mode=ro", uri=True) as db:
        stores = ",".join(row[0] for row in db.execute(
            "SELECT store_id FROM stores WHERE env = 'public' ORDER BY store_id"))
        for private, labels in reviews.items():
            targets = [key for key, verdict in labels.items() if verdict == "same"]
            if not targets:
                continue
            confirmed_queries += 1
            result = run_match(binary, database, private, 0, stores, explain=True)
            connections = set(identities(result, "connections"))
            excluded = {identity(m["public"]): m["reasons"] for m in result.get("excluded", [])}
            ranks = {key: i for i, key in enumerate(identities(result, "suggestions"), start=1)}
            for key in targets:
                if not db.execute("SELECT 1 FROM listings WHERE env = 'public' AND "
                                  "store_id = ? AND code = ? AND subcode = ?", key).fetchone():
                    raise ValueError(f"Target missing from the imported catalogue: {key}")
                detail = ""
                if key in connections:
                    stage = "connection"
                elif key in ranks:
                    stage = "top five" if ranks[key] <= LIMIT else "below top five"
                    detail = f"rank {ranks[key]}"
                elif key in excluded:
                    stage = "excluded"
                    detail = " | ".join(excluded[key])
                else:
                    stage = "not retrieved"
                counts[stage] += 1
                print(private, "->", key, stage, detail)
    print(f"Queries with a confirmed counterpart: {confirmed_queries}/{len(reviews)}")
    print(f"Queries without a confirmed counterpart: {len(reviews) - confirmed_queries}/{len(reviews)}")
    for stage in ("not retrieved", "excluded", "below top five", "top five", "connection"):
        print(f"{stage}: {counts[stage]}")


def evaluate(binary, database, reviews, targets_only=False):
    totals = {kind: Counter() for kind in ("connections", "suggestions")}
    first_hits = 0
    hits = 0
    empty = 0
    with sqlite3.connect(database.resolve().as_uri() + "?mode=ro", uri=True) as connection:
        rows = connection.execute("SELECT store_id FROM stores WHERE env = 'public' ORDER BY store_id")
        stores = ",".join(row[0] for row in rows)
    for private, labels in reviews.items():
        result = run_match(binary, database, private, LIMIT, stores)
        empty += not result["suggestions"]
        seen = set()
        if len(result["suggestions"]) > LIMIT:
            raise ValueError(f"Suggestion limit exceeded for {private}")
        for kind, counts in totals.items():
            verdicts = []
            for public in identities(result, kind):
                if public in seen:
                    raise ValueError(f"Duplicate output pair: {private}, {public}")
                seen.add(public)
                verdicts.append(labels.get(public, "unjudged"))
            counts.update(verdicts)
            if kind == "suggestions":
                first_hits += verdicts[:1] == ["same"]
                hits += "same" in verdicts
    if targets_only:
        confirmed_queries = sum("same" in labels.values() for labels in reviews.values())
        print(f"Queries with a confirmed target: {confirmed_queries}/{len(reviews)}")
        print(f"Confirmed target ranked first: {ratio(first_hits, confirmed_queries)}")
        print(f"Confirmed target in the top {LIMIT}: {ratio(hits, confirmed_queries)}")
        return
    for kind, counts in totals.items():
        yes, no = counts["same"], counts["different"]
        print(f"{kind}: {yes} confirmed, {no} wrong, {counts['uncertain']} uncertain, "
              f"{counts['unjudged']} unjudged. Precision among decided: {ratio(yes, yes + no)}")
    print(f"Products with a confirmed first suggestion: {first_hits}/{len(reviews)}")
    print(f"Products with a confirmed suggestion in the top {LIMIT}: {ratio(hits, len(reviews))}")
    print(f"Products with no suggestions: {empty}/{len(reviews)}")
    known = sum(label == "same" for labels in reviews.values() for label in labels.values())
    recovered = sum(counts["same"] for counts in totals.values())
    print(f"Confirmed pairs recovered across both outputs: {ratio(recovered, known)} (reviewed pool)")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--db", type=Path, default=ROOT / "catalogue.db")
    parser.add_argument("--reviews", type=Path, default=Path(__file__).with_name("reviewed.csv"))
    parser.add_argument("--matcher", type=Path, help="existing CLI binary, e.g. a previous revision")
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--targets-only", action="store_true",
                        help="report retrieval of known suggestions, for a partially labelled target set")
    modes.add_argument("--trace-targets", action="store_true",
                       help="trace each independently confirmed counterpart from retrieval to its final rank")
    args = parser.parse_args()
    if not args.db.is_file():
        parser.error(f"Missing database {args.db}. Import the supplied ZIP first.")
    if not args.reviews.is_file():
        parser.error(f"Missing label file {args.reviews}. It is kept out of the repository.")
    reviews = read_reviews(args.reviews)
    with tempfile.TemporaryDirectory() as temp:
        binary = args.matcher.resolve() if args.matcher else build_matcher(temp)
        if args.trace_targets:
            trace_targets(binary, args.db, reviews)
        else:
            evaluate(binary, args.db, reviews, args.targets_only)


if __name__ == "__main__":
    main()
