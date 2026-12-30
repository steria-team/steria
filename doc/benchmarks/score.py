#!/usr/bin/env python3
"""Score separate observed and independent-reviewed records for immutable cohorts.

Offline, standard library only. Does not decide whether cited evidence is
true, fetch a URL, run a model, or reinterpret unresolved as verified.
"""
import argparse
import collections
import hashlib
import ipaddress
import json
import re
import sys
import unicodedata
from dataclasses import dataclass
from pathlib import Path
from urllib.parse import urlsplit

BASE = Path(__file__).resolve().parent
SCHEMA_VERSION = 1
COHORTS = {
    "samui80": ("../samui-benchmark-candidates.json", "steria-samui-fixed80-2026-12-29",
                "1ff3590871c3ed1052f8c050f5022770f4dfd25f915871226df92fdab57b1994", 80),
    "moscow96": ("moscow-photo-frozen96.json", "steria-msk-photo-v1-2026-12-30",
                 "874475e6dd29bc816226d3cabb1a85fbe94c7714255bcda9f955f37cb7d44c84", 96),
}
SCOPES = ("building", "site")
FIELDS = ("name", "address", "purpose", "original_purpose", "years", "architect", "style")
TIERS = {
    "strict": frozenset(("strict",)),
    "strict_plus_operator_managed": frozenset(("strict", "operator_managed")),
}
EVIDENCE_TIERS = frozenset(("strict", "operator_managed", "unknown"))
DECISIONS = ("accepted", "rejected", "candidate", "not_attempted", "no_candidate", "provider_error")
CONFIDENCE = ("verified", "source_reported", "ai_found", "map_derived")
PHOTO_STATES = ("accepted", "candidate", "rejected")
ERAS = ("current", "historic", "unknown")
USES = ("generation", "display_only", "unknown")
LICENSES = ("CC0", "PD", "CC_BY", "CC_BY_SA", "restricted", "unknown")
GENERATION = frozenset(("CC0", "PD", "CC_BY"))
DISPLAY = GENERATION | {"CC_BY_SA"}
BUCKETS = ("current_generation", "current_display", "historic_generation", "historic_display",
           "current_cc_by_sa_display_only", "historic_cc_by_sa_display_only")


class ScoreError(ValueError):
    """Invalid/mismatched audit record; do not silently score partial input."""


def require(condition, message):
    if not condition:
        raise ScoreError(message)


def unique_object(pairs):
    out = {}
    for k, v in pairs:
        require(k not in out, f"duplicate JSON key: {k}")
        out[k] = v
    return out


def read_json(path):
    try:
        raw = Path(path).read_bytes()
        data = json.loads(raw.decode("utf-8"), object_pairs_hook=unique_object,
                          parse_constant=reject_constant)
        return data, hashlib.sha256(raw).hexdigest()
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise ScoreError(f"{path}: {exc}") from exc


def reject_constant(x):
    raise ScoreError(f"invalid JSON constant: {x}")


def keys(obj, required, optional=(), where="record"):
    require(isinstance(obj, dict), f"{where}: must be an object")
    required, optional = set(required), set(optional)
    missing, extra = required - obj.keys(), obj.keys() - required - optional
    require(not missing and not extra,
            f"{where}: missing {sorted(missing)}, unexpected {sorted(extra)}")


def array(value, where):
    require(isinstance(value, list), f"{where}: must be an array")
    return value


def text(value, where, allow_empty=False):
    require(isinstance(value, str) and (allow_empty or bool(value.strip())),
            f"{where}: nonempty string required")
    return value


def enum(value, allowed, where):
    require(isinstance(value, str) and value in allowed,
            f"{where}: expected one of {sorted(allowed)}")
    return value


def boolean(value, where):
    require(type(value) is bool, f"{where}: boolean required")
    return value


def value_key(value):
    # Strict exact text equivalence, not a guessed translation, alias, date
    # interval expansion, punctuation/number normalization, or fuzzy match.
    return unicodedata.normalize("NFC", " ".join(value.split()).casefold())


def evidence(record, where, resolved):
    tier = enum(record["evidence_tier"], EVIDENCE_TIERS, where + ".evidence_tier")
    sources = array(record["sources"], where + ".sources")
    for u in sources:
        text(u, where + ".sources[]")
        try:
            p = urlsplit(u)
            host = (p.hostname or "").lower().rstrip(".")
            try:
                ipaddress.ip_address(host)
                ip_literal = True
            except ValueError:
                ip_literal = False
            require(p.scheme == "https" and "." in host and not ip_literal
                    and not host.endswith((".local", ".internal", ".localhost", ".test", ".invalid", ".onion"))
                    and p.username is None and p.password is None and p.port is None
                    and not any(c.isspace() or unicodedata.category(c).startswith("C") for c in u),
                    f"{where}: evidence sources must be public HTTPS references")
        except ValueError as exc:
            raise ScoreError(f"{where}: invalid evidence URL") from exc
    require(len(sources) == len(set(sources)), f"{where}: duplicate source URL")
    note = text(record["evidence_note"], where + ".evidence_note", allow_empty=True)
    if resolved:
        require(tier != "unknown" and sources and note.strip(),
                f"{where}: resolved independent review needs evidence tier, source(s), and note")
    return tier


@dataclass(frozen=True)
class Fixture:
    cohort_id: str
    sample_version: str
    fixture_sha256: str
    ids: tuple
    strata: dict

    def header(self):
        return {"schema_version": SCHEMA_VERSION, "cohort_id": self.cohort_id,
                "sample_version": self.sample_version, "fixture_sha256": self.fixture_sha256}


def load_fixture(cohort_id, base=BASE):
    enum(cohort_id, COHORTS, "cohort")
    rel, version, expected, count = COHORTS[cohort_id]
    path = Path(base) / rel
    try:
        raw = path.read_bytes()
    except OSError as exc:
        raise ScoreError(f"cannot load frozen fixture: {path}: {exc}") from exc
    digest = hashlib.sha256(raw).hexdigest()
    require(digest == expected, f"{cohort_id}: frozen fixture SHA256 mismatch; do not resample")
    data = json.loads(raw, object_pairs_hook=unique_object)
    if cohort_id == "samui80":
        rows, id_field, prefix = data, "feature_id", "samui"
    else:
        require(data["sample_version"] == version, "Moscow sample_version mismatch")
        rows, id_field, prefix = data["rows"], "id", "msk"
        for row in rows:
            require(row["rank"] == hashlib.sha256(
                (version + "|" + row["id"]).encode()).hexdigest(), "Moscow frozen rank mismatch")
    ids = tuple(row[id_field] for row in rows)
    require(len(ids) == len(set(ids)) == count, "frozen fixture count/duplicate mismatch")
    require(all(re.fullmatch(prefix + r"-osm-(way|relation)-[0-9]+", x) for x in ids),
            "invalid frozen feature ID")
    return Fixture(cohort_id, version, digest, ids,
                   {row[id_field]: row["stratum"] for row in rows})


def read_rows(fixture, data, kind, row_key):
    keys(data, tuple(fixture.header()) + ("rows",), ("label",), where=kind)
    for k, value in fixture.header().items():
        require(type(data[k]) is type(value) and data[k] == value,
                f"{kind}: {k} does not match exact frozen cohort")
    if "label" in data:
        text(data["label"], kind + ".label")
    out = {}
    for row in array(data["rows"], kind + ".rows"):
        required = ("feature_id", row_key) + (("decision",) if kind == "observed" else ())
        keys(row, required, where=kind + ".row")
        ident = text(row["feature_id"], kind + ".feature_id")
        require(ident not in out, f"{kind}: duplicate feature ID {ident}")
        require(ident in fixture.strata, f"{kind}: extra/noncohort feature ID {ident}")
        array(row[row_key], f"{kind}.{ident}.{row_key}")
        if kind == "observed":
            enum(row["decision"], DECISIONS, where=f"{kind}.{ident}.decision")
        out[ident] = row
    missing = set(fixture.ids) - out.keys()
    require(not missing, f"{kind}: missing {len(missing)} frozen IDs: {', '.join(sorted(missing)[:5])}")
    return out


def validate_samui(fixture, observed, truth):
    obs = read_rows(fixture, observed, "observed", "claims")
    gold = read_rows(fixture, truth, "truth", "checks")
    for ident in fixture.ids:
        row = obs[ident]
        require(not row["claims"] or row["decision"] == "accepted",
                f"{ident}: nonaccepted row cannot contain accepted claims")
        seen = set()
        for c in row["claims"]:
            where = f"{ident}.claim"
            keys(c, ("field", "scope", "value", "confidence"), where=where)
            key = (enum(c["scope"], SCOPES, where), enum(c["field"], FIELDS, where))
            require(key not in seen, f"{where}: duplicate field and scope")
            seen.add(key)
            text(c["value"], where + ".value")
            enum(c["confidence"], CONFIDENCE, where)
        checks = {}
        for c in gold[ident]["checks"]:
            where = f"{ident}.check"
            keys(c, ("field", "scope", "value", "verdict", "evidence_tier", "sources",
                     "evidence_note"), ("scope_exclusive",), where=where)
            key = (enum(c["scope"], SCOPES, where), enum(c["field"], FIELDS, where),
                   value_key(text(c["value"], where)))
            require(key not in checks, f"{where}: duplicate independent check")
            verdict = enum(c["verdict"], ("correct", "wrong", "invented", "unresolved"), where)
            tier = evidence(c, where, verdict != "unresolved")
            require(verdict != "invented" or c["field"] == "years",
                    f"{where}: invented is only a specifically reviewed construction-year verdict")
            require(not (verdict == "correct" and c["scope"] == "building"
                         and tier == "operator_managed"),
                    f"{where}: operator-managed site evidence cannot verify a physical building")
            exclusive = boolean(c.get("scope_exclusive", False), where + ".scope_exclusive")
            require(not exclusive or verdict == "correct",
                    f"{where}: scope_exclusive requires a reviewed correct scope")
            checks[key] = c
        for (scope, field, value), c in checks.items():
            if c.get("scope_exclusive"):
                other = checks.get(("site" if scope == "building" else "building", field, value))
                require(not other or other["verdict"] != "correct",
                        f"{ident}: incompatible exclusive and correct opposite-scope checks")
    return obs, gold


def ratio(n, d):
    return {"numerator": n, "denominator": d, "percent": round(100*n/d, 6) if d else None}


def field_result(counts, cohort_size):
    correct, wrong, unresolved = counts["correct"], counts["wrong"], counts["unresolved"]
    accepted = correct + wrong + unresolved
    return {
        "accepted": accepted, "correct": correct, "wrong": wrong,
        "accepted_unresolved": unresolved, "not_accepted": cohort_size - accepted,
        "all_unresolved_or_unaccepted": cohort_size - correct - wrong,
        "acceptance": ratio(accepted, cohort_size),
        "confirmed_coverage": ratio(correct, cohort_size),
        "precision_among_resolved": ratio(correct, correct + wrong),
        "confirmed_lower_bound_among_accepted": ratio(correct, accepted),
        "proven_wrong_year": counts["wrong_year"], "proven_invented_year": counts["invented_year"],
        "reasons": dict(sorted((k[7:], v) for k, v in counts.items() if k.startswith("reason:"))),
    }


def samui_outcome(claim, checks, tiers):
    scope, field, value = claim["scope"], claim["field"], value_key(claim["value"])
    same = [c for c in checks if c["field"] == field and c["scope"] == scope
            and value_key(c["value"]) == value]
    if same:
        c = same[0]
        if c["evidence_tier"] in tiers:
            if c["verdict"] == "correct":
                return "correct", "independent_match"
            if c["verdict"] in ("wrong", "invented"):
                return "wrong", c["verdict"]
        # An unresolved same-scope check does not override explicit
        # reviewed proof that the claim belongs to the opposite scope.
    other = [c for c in checks if c["field"] == field and c["scope"] != scope
             and value_key(c["value"]) == value and c["verdict"] == "correct"
             and c["evidence_tier"] in tiers]
    if any(c.get("scope_exclusive", False) for c in other):
        return "wrong", "proven_wrong_scope"
    if other:
        return "unresolved", "opposite_scope_only"
    if same and same[0]["evidence_tier"] not in tiers:
        return "unresolved", "no_review_in_tier"
    return "unresolved", "independent_review_unresolved" if same else "no_exact_review"


def decisions(obs, size):
    d = collections.Counter(row["decision"] for row in obs.values())
    return {"counts": {k: d[k] for k in DECISIONS}, "accepted": ratio(d["accepted"], size)}


def score_samui(fixture, observed, truth):
    obs, gold = validate_samui(fixture, observed, truth)
    size = len(fixture.ids)
    results = {}
    for label, tiers in TIERS.items():
        totals = {(s, f): collections.Counter() for s in SCOPES for f in FIELDS}
        wrong_scope_ids = set()
        wrong_building_ids = set()
        wrong_year_ids = set()
        invented_year_ids = set()
        for ident in fixture.ids:
            for c in obs[ident]["claims"]:
                outcome, reason = samui_outcome(c, gold[ident]["checks"], tiers)
                counts = totals[c["scope"], c["field"]]
                counts[outcome] += 1
                counts["reason:" + reason] += 1
                if outcome == "wrong" and reason == "proven_wrong_scope":
                    wrong_scope_ids.add(ident)
                if outcome == "wrong" and c["scope"] == "building":
                    wrong_building_ids.add(ident)
                if c["field"] == "years" and c["scope"] == "building" and outcome == "wrong":
                    if reason == "invented":
                        counts["invented_year"] += 1
                        invented_year_ids.add(ident)
                    elif reason == "wrong":
                        counts["wrong_year"] += 1
                        wrong_year_ids.add(ident)
        metrics = {s: {f: field_result(totals[s, f], size) for f in FIELDS} for s in SCOPES}
        results[label] = {
            "fields": metrics,
            "proven_wrong_scope_features": len(wrong_scope_ids),
            "features_with_any_proven_wrong_building_claim": len(wrong_building_ids),
            "proven_wrong_construction_year_features": len(wrong_year_ids),
            "proven_invented_construction_year_features": len(invented_year_ids),
            # A zero count is not assurance if independent review is absent.
            "site_name_purpose_resolved_precision_at_least_95": all(
                metrics["site"][f]["precision_among_resolved"]["percent"] is not None
                and metrics["site"][f]["precision_among_resolved"]["percent"] >= 95
                for f in ("name", "purpose")),
            "promotion_pass": None,  # paired coverage and independent review still required
        }
    return {"observed_decisions": decisions(obs, size), "tiers": results,
            "note": "site scope is not physical building; unknown/unaccepted is not correct; "
                    "precision threshold alone cannot promote beta; paired coverage audit required"}


def validate_photos(fixture, observed, truth):
    obs = read_rows(fixture, observed, "observed", "photos")
    gold = read_rows(fixture, truth, "truth", "photos")
    for ident in fixture.ids:
        row = obs[ident]
        seen, states = set(), set()
        for p in row["photos"]:
            where = f"{ident}.observed_photo"
            keys(p, ("photo_id", "status", "scope", "era", "use", "license_class"), where=where)
            pid = text(p["photo_id"], where)
            require(pid not in seen, f"{where}: duplicate photo ID")
            seen.add(pid)
            states.add(enum(p["status"], PHOTO_STATES, where))
            enum(p["scope"], (*SCOPES, "unknown"), where)
            enum(p["era"], ERAS, where)
            enum(p["use"], USES, where)
            enum(p["license_class"], LICENSES, where)
        require(("accepted" in states) == (row["decision"] == "accepted"),
                f"{ident}: accepted photo inconsistent with decision")
        require((("candidate" in states) and ("accepted" not in states))
                == (row["decision"] == "candidate"),
                f"{ident}: candidate-only photo inconsistent with decision")
        seen = set()
        for p in gold[ident]["photos"]:
            where = f"{ident}.truth_photo"
            keys(p, ("photo_id", "verdict", "scope", "era", "license_class",
                     "visual_identity_verified", "license_verified", "author_verified",
                     "evidence_tier", "sources", "evidence_note"), where=where)
            pid = text(p["photo_id"], where)
            require(pid not in seen, f"{where}: duplicate independent photo ID")
            seen.add(pid)
            verdict = enum(p["verdict"], ("verified", "wrong", "unresolved"), where)
            scope = enum(p["scope"], (*SCOPES, "unknown"), where)
            enum(p["era"], ERAS, where)
            license_class = enum(p["license_class"], LICENSES, where)
            visual = boolean(p["visual_identity_verified"], where)
            license_ok = boolean(p["license_verified"], where)
            boolean(p["author_verified"], where)
            tier = evidence(p, where, verdict != "unresolved")
            require(not license_ok or license_class != "unknown",
                    f"{where}: unknown license cannot be independently verified")
            require(verdict != "verified" or visual and scope != "unknown",
                    f"{where}: verified photo requires independent exact visual identity/scope")
            require(verdict != "wrong" or not visual,
                    f"{where}: wrong subject conflicts with verified visual identity")
            require(not (verdict == "verified" and scope == "building" and tier == "operator_managed"),
                    f"{where}: operator-managed site proof cannot verify a building facade")
    return obs, gold


def independent_buckets(p, tiers):
    """Gold known-positive building photographs, not inferred availability."""
    if (p["verdict"] != "verified" or p["evidence_tier"] not in tiers
            or not p["visual_identity_verified"] or p["scope"] != "building"
            or p["era"] == "unknown" or not p["license_verified"] or not p["author_verified"]
            or p["license_class"] not in DISPLAY):
        return set()
    era = p["era"]
    result = {era + "_display"}
    if p["license_class"] in GENERATION:
        result.add(era + "_generation")
    elif p["license_class"] == "CC_BY_SA":
        result.add(era + "_cc_by_sa_display_only")
    return result


def photo_outcome(p, review, tiers):
    if review is None:
        return "unresolved", "no_exact_photo_review", set()
    if review["evidence_tier"] not in tiers:
        return "unresolved", "no_review_in_tier", set()
    if review["verdict"] == "wrong":
        return "wrong", "proven_wrong_subject", set()
    if review["verdict"] != "verified":
        return "unresolved", "independent_review_unresolved", set()
    if review["scope"] != "building":
        return "wrong", "proven_wrong_scope", set()
    if p["scope"] == "site":
        return "wrong", "declared_wrong_scope", set()
    if p["scope"] != "building" or not review["visual_identity_verified"]:
        return "unresolved", "physical_building_unresolved", set()
    if review["era"] != "unknown" and p["era"] != "unknown" and p["era"] != review["era"]:
        return "wrong", "proven_wrong_era", set()
    if review["license_verified"]:
        if review["license_class"] not in DISPLAY:
            return "wrong", "proven_ineligible_license", set()
        if p["license_class"] != "unknown" and p["license_class"] != review["license_class"]:
            return "wrong", "proven_wrong_license_label", set()
        if review["license_class"] == "CC_BY_SA" and p["use"] == "generation":
            return "wrong", "display_only_used_for_generation", set()
    if (review["era"] == "unknown" or p["era"] == "unknown" or not review["license_verified"]
            or not review["author_verified"] or p["license_class"] == "unknown"
            or p["use"] == "unknown"):
        return "unresolved", "era_license_author_or_use_unresolved", set()
    buckets = independent_buckets(review, tiers)
    if not buckets:
        return "unresolved", "independent_eligibility_unresolved", set()
    if p["use"] == "display_only":
        buckets.discard(p["era"] + "_generation")
    return "correct", "independent_exact_licensed_photo", buckets


def score_moscow(fixture, observed, truth):
    obs, gold = validate_photos(fixture, observed, truth)
    size = len(fixture.ids)
    result = {}
    states = collections.Counter(p["status"] for row in obs.values() for p in row["photos"])
    candidate_ids = {ident for ident in fixture.ids if any(
        p["status"] == "candidate" for p in obs[ident]["photos"])}
    accepted_ids = {ident for ident in fixture.ids if obs[ident]["decision"] == "accepted"}
    for label, tiers in TIERS.items():
        counts = collections.Counter()
        reasons = collections.Counter()
        feature_outcomes = collections.Counter()
        feature_gate = collections.Counter()
        outcome_ids = {k: set() for k in ("correct", "wrong", "unresolved")}
        covered = {k: set() for k in BUCKETS}
        expected = {k: set() for k in BUCKETS}
        for ident in fixture.ids:
            reviewed = {p["photo_id"]: p for p in gold[ident]["photos"]}
            for p in reviewed.values():
                for bucket in independent_buckets(p, tiers):
                    expected[bucket].add(ident)
            outcomes = set()
            for p in obs[ident]["photos"]:
                if p["status"] != "accepted":
                    continue
                outcome, reason, buckets = photo_outcome(p, reviewed.get(p["photo_id"]), tiers)
                counts[outcome] += 1
                reasons[reason] += 1
                outcomes.add(outcome)
                outcome_ids[outcome].add(ident)
                for bucket in buckets:
                    covered[bucket].add(ident)
            if not outcomes:
                feature_outcomes["no_accepted"] += 1
                feature_gate["no_accepted"] += 1
            else:
                if len(outcomes) == 1:
                    feature_outcomes[next(iter(outcomes)) + "_only"] += 1
                else:
                    feature_outcomes["mixed"] += 1
                # A correct asset does not conceal a wrong second image.
                # Mixed correct+unresolved remains unresolved, not perfect.
                gate = "wrong" if "wrong" in outcomes else "unresolved" if "unresolved" in outcomes else "correct"
                feature_gate[gate] += 1
        metrics = {}
        for k in BUCKETS:
            metrics[k] = {
                "confirmed_coverage_all96": ratio(len(covered[k]), size),
                "known_independent_positive_features": len(expected[k]),
                "availability_not_independently_established": size-len(expected[k]),
                "recall_among_known_positive_only": ratio(len(covered[k] & expected[k]), len(expected[k])),
            }
        target = (95*size+99)//100
        result[label] = {
            "accepted_photo_assets": sum(counts.values()),
            "correct_photo_assets": counts["correct"], "wrong_photo_assets": counts["wrong"],
            "unresolved_photo_assets": counts["unresolved"],
            "precision_among_resolved_accepted_assets": ratio(counts["correct"], counts["correct"]+counts["wrong"]),
            "confirmed_lower_bound_among_accepted_assets": ratio(counts["correct"], sum(counts.values())),
            "features_with_any_accepted_asset": len(accepted_ids),
            "features_with_any_correct_asset": len(outcome_ids["correct"]),
            "features_with_any_wrong_asset": len(outcome_ids["wrong"]),
            "features_with_any_unresolved_asset": len(outcome_ids["unresolved"]),
            "exclusive_feature_outcomes": {k: feature_outcomes[k] for k in
                ("correct_only", "wrong_only", "unresolved_only", "mixed", "no_accepted")},
            "conservative_feature_gate": {k: feature_gate[k] for k in
                ("correct", "wrong", "unresolved", "no_accepted")},
            "conservative_precision_among_resolved_features": ratio(
                feature_gate["correct"], feature_gate["correct"]+feature_gate["wrong"]),
            "conservative_confirmed_among_accepted_features": ratio(
                feature_gate["correct"], len(accepted_ids)),
            "reasons": dict(sorted(reasons.items())),
            "coverage": metrics,
            "current_95_percent_target": {
                "required": target, "denominator": size,
                "current_generation_confirmed": len(covered["current_generation"]),
                "current_generation_target_reached": len(covered["current_generation"]) >= target,
                "current_display_confirmed": len(covered["current_display"]),
                "current_display_target_reached": len(covered["current_display"]) >= target,
                "wrong_accepted_assets": counts["wrong"], "unresolved_accepted_assets": counts["unresolved"],
            },
        }
    return {
        "observed_decisions": decisions(obs, size),
        "observed_asset_states": {k: states[k] for k in PHOTO_STATES},
        "features_with_candidate_assets": len(candidate_ids),
        "candidate_only_features": len(candidate_ids-accepted_ids),
        "tiers": result,
        "note": "candidate and unresolved are not found; current/historic and display/generation "
                "coverage are separate; known-positive recall is conditional, not extrapolated",
    }


def score(fixture, observed, truth):
    result = score_samui(fixture, observed, truth) if fixture.cohort_id == "samui80" else score_moscow(fixture, observed, truth)
    return {**fixture.header(), "full_frozen_denominator": len(fixture.ids),
            "frozen_stratum_counts": dict(sorted(collections.Counter(fixture.strata.values()).items())),
            **result}


def template(fixture, kind):
    enum(kind, ("observed", "truth"), "template")
    row_key = ("claims" if kind == "observed" else "checks") if fixture.cohort_id == "samui80" else "photos"
    rows = []
    for ident in fixture.ids:
        row = {"feature_id": ident, row_key: []}
        if kind == "observed":
            row["decision"] = "not_attempted"
        rows.append(row)
    return {**fixture.header(), "rows": rows}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cohort", required=True, choices=COHORTS)
    parser.add_argument("--template", choices=("observed", "truth"))
    parser.add_argument("observed", nargs="?")
    parser.add_argument("truth", nargs="?")
    args = parser.parse_args(argv)
    try:
        fixture = load_fixture(args.cohort)
        if args.template:
            require(not args.observed and not args.truth, "--template does not take input files")
            out = template(fixture, args.template)
        else:
            require(args.observed and args.truth, "provide separate observed and truth JSON files")
            require(Path(args.observed).resolve() != Path(args.truth).resolve(),
                    "observed and independent truth must be separate files")
            observed, observed_hash = read_json(args.observed)
            truth, truth_hash = read_json(args.truth)
            out = score(fixture, observed, truth)
            out["input_sha256"] = {"observed": observed_hash, "independent_truth": truth_hash}
        print(json.dumps(out, ensure_ascii=False, indent=2, allow_nan=False))
        return 0
    except (ScoreError, OSError, UnicodeError, json.JSONDecodeError) as exc:
        print(f"score: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
