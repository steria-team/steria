import copy
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import score


def claim(field="name", scope="site", value="Example site", confidence="ai_found"):
    return {"field": field, "scope": scope, "value": value, "confidence": confidence}


def check(field="name", scope="site", value="Example site", verdict="correct",
          tier="strict", exclusive=False):
    out = {
        "field": field, "scope": scope, "value": value, "verdict": verdict,
        "evidence_tier": tier, "sources": ["https://example.org/review"],
        "evidence_note": "Synthetic independently reviewed fixture; not an actual source claim.",
    }
    if exclusive:
        out["scope_exclusive"] = True
    if verdict == "unresolved":
        out["sources"] = []
        out["evidence_note"] = ""
    return out


def photo(pid, status="accepted", scope="building", era="current",
          use="generation", license="CC_BY"):
    return {"photo_id": pid, "status": status, "scope": scope, "era": era,
            "use": use, "license_class": license}


def photo_review(pid, verdict="verified", scope="building", era="current",
                 license="CC_BY", visual=True, license_verified=True,
                 author=True, tier="strict"):
    out = {"photo_id": pid, "verdict": verdict, "scope": scope, "era": era,
           "license_class": license, "visual_identity_verified": visual,
           "license_verified": license_verified, "author_verified": author,
           "evidence_tier": tier, "sources": ["https://example.org/review"],
           "evidence_note": "Synthetic reviewer evidence; not a real photograph."}
    if verdict == "unresolved":
        out["sources"] = []
        out["evidence_note"] = ""
    return out


class FrozenScoreTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.samui = score.load_fixture("samui80")
        cls.moscow = score.load_fixture("moscow96")

    def pair(self, fixture):
        return score.template(fixture, "observed"), score.template(fixture, "truth")

    def accepted_claim(self, data, n, *claims):
        data["rows"][n]["decision"] = "accepted"
        data["rows"][n]["claims"] = list(claims)

    def accepted_photo(self, data, n, *photos):
        data["rows"][n]["decision"] = "accepted"
        data["rows"][n]["photos"] = list(photos)

    def test_exact_fixture_hash_version_and_template(self):
        self.assertEqual(len(self.samui.ids), 80)
        self.assertEqual(len(self.moscow.ids), 96)
        self.assertEqual(self.samui.fixture_sha256, "1ff3590871c3ed1052f8c050f5022770f4dfd25f915871226df92fdab57b1994")
        self.assertEqual(self.moscow.fixture_sha256, "874475e6dd29bc816226d3cabb1a85fbe94c7714255bcda9f955f37cb7d44c84")
        self.assertEqual(self.moscow.sample_version, "steria-msk-photo-v1-2026-12-30")
        for fixture in (self.samui, self.moscow):
            data = score.template(fixture, "observed")
            self.assertEqual([r["feature_id"] for r in data["rows"]], list(fixture.ids))
            self.assertEqual(data["sample_version"], fixture.sample_version)
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / "moscow-photo-frozen96.json"
            p.write_bytes((score.BASE / p.name).read_bytes()+b" ")
            with self.assertRaisesRegex(score.ScoreError, "SHA256 mismatch"):
                score.load_fixture("moscow96", Path(td))

    def test_full_cohort_rejected_missing_extra_duplicate_and_version(self):
        for fixture in (self.samui, self.moscow):
            for variant in ("missing", "extra", "duplicate", "version", "sha", "schema", "cross_cohort"):
                for which in ("observed", "truth"):
                    with self.subTest(fixture=fixture.cohort_id, variant=variant, kind=which):
                        obs, truth = self.pair(fixture)
                        data = obs if which == "observed" else truth
                        if variant == "missing":
                            data["rows"].pop()
                        elif variant == "extra":
                            data["rows"][0]["feature_id"] = "not-in-cohort"
                        elif variant == "duplicate":
                            data["rows"][-1] = copy.deepcopy(data["rows"][0])
                        elif variant == "version":
                            data["sample_version"] = "resampled"
                        elif variant == "sha":
                            data["fixture_sha256"] = "0"*64
                        elif variant == "schema":
                            data["schema_version"] = True  # bool is not integer JSON 1
                        else:
                            data["cohort_id"] = "other"
                        with self.assertRaises(score.ScoreError):
                            score.score(fixture, obs, truth)

    def test_empty_precision_is_null_not_perfect(self):
        for fixture in (self.samui, self.moscow):
            obs, truth = self.pair(fixture)
            out = score.score(fixture, obs, truth)
            self.assertEqual(out["full_frozen_denominator"], len(fixture.ids))
            self.assertEqual(sum(out["frozen_stratum_counts"].values()), len(fixture.ids))
            self.assertEqual(out["observed_decisions"]["accepted"]["numerator"], 0)
            if fixture is self.samui:
                met = out["tiers"]["strict"]["fields"]["site"]["name"]
                self.assertIsNone(met["precision_among_resolved"]["percent"])
                self.assertIsNone(met["confirmed_lower_bound_among_accepted"]["percent"])
                self.assertEqual(met["all_unresolved_or_unaccepted"], 80)
                self.assertIsNone(out["tiers"]["strict"]["promotion_pass"])
            else:
                met = out["tiers"]["strict"]
                self.assertIsNone(met["precision_among_resolved_accepted_assets"]["percent"])
                self.assertIsNone(met["coverage"]["current_generation"]["recall_among_known_positive_only"]["percent"])
                self.assertFalse(met["current_95_percent_target"]["current_generation_target_reached"])
                self.assertEqual(met["current_95_percent_target"]["required"], 92)

    def test_samui_tiers_precisions_and_scope_denominators(self):
        obs, truth = self.pair(self.samui)
        for i in range(6):
            self.accepted_claim(obs, i, claim(value=f"site{i}"))
        truth["rows"][0]["checks"] = [check(value=" SITE0 ")]
        truth["rows"][1]["checks"] = [check(value="site1", verdict="wrong")]
        truth["rows"][2]["checks"] = [check(value="site2", tier="operator_managed")]
        truth["rows"][3]["checks"] = [check(value="site3", verdict="unresolved", tier="unknown")]
        # Row 4 has no check; row 5 has reviewed another value, which is
        # not automatically proof that the accepted value is wrong.
        truth["rows"][5]["checks"] = [check(value="some other name")]
        out = score.score(self.samui, obs, truth)
        strict = out["tiers"]["strict"]["fields"]["site"]["name"]
        broader = out["tiers"]["strict_plus_operator_managed"]["fields"]["site"]["name"]
        self.assertEqual(out["observed_decisions"]["accepted"], score.ratio(6,80))
        self.assertEqual((strict["accepted"],strict["correct"],strict["wrong"],strict["accepted_unresolved"]), (6,1,1,4))
        self.assertEqual(strict["precision_among_resolved"],score.ratio(1,2))
        self.assertEqual(strict["confirmed_lower_bound_among_accepted"],score.ratio(1,6))
        self.assertEqual(strict["confirmed_coverage"],score.ratio(1,80))
        self.assertEqual((broader["correct"],broader["wrong"],broader["accepted_unresolved"]), (2,1,3))
        self.assertEqual(broader["precision_among_resolved"],score.ratio(2,3))
        self.assertEqual(broader["all_unresolved_or_unaccepted"],77)
        self.assertEqual(out["tiers"]["strict_plus_operator_managed"]["fields"]["building"]["name"]["correct"],0)

    def test_samui_scope_only_and_proven_wrong_scope(self):
        obs, truth = self.pair(self.samui)
        self.accepted_claim(obs,0,claim(scope="building"))
        truth["rows"][0]["checks"]=[check(scope="site")]
        self.accepted_claim(obs,1,claim(scope="building"))
        truth["rows"][1]["checks"]=[check(scope="site",exclusive=True)]
        self.accepted_claim(obs,2,claim(scope="building"))
        truth["rows"][2]["checks"]=[check(scope="site",tier="operator_managed",exclusive=True),
                                   check(scope="building",verdict="unresolved",tier="unknown")]
        self.accepted_claim(obs,3,claim(scope="site"))
        truth["rows"][3]["checks"]=[check(scope="site",tier="operator_managed",exclusive=True)]
        out=score.score(self.samui,obs,truth)
        strict=out["tiers"]["strict"]
        broad=out["tiers"]["strict_plus_operator_managed"]
        self.assertEqual(strict["fields"]["building"]["name"]["correct"],0)
        self.assertEqual(strict["fields"]["building"]["name"]["wrong"],1)
        self.assertEqual(strict["fields"]["building"]["name"]["accepted_unresolved"],2)
        self.assertEqual(broad["fields"]["building"]["name"]["wrong"],2)
        self.assertEqual(broad["proven_wrong_scope_features"],2)
        self.assertEqual(broad["fields"]["site"]["name"]["correct"],1)

    def test_proven_year_wrong_invented_and_unknown_are_separate(self):
        obs, truth = self.pair(self.samui)
        for i in range(4):
            self.accepted_claim(obs,i,claim("years","building",str(1900+i)))
        truth["rows"][0]["checks"]=[check("years","building","1900","wrong")]
        truth["rows"][1]["checks"]=[check("years","building","1901","invented")]
        truth["rows"][2]["checks"]=[check("years","building","1902","unresolved","unknown")]
        # The independently reviewed site-opening date cannot verify building history.
        truth["rows"][3]["checks"]=[check("years","site","1903","correct","operator_managed")]
        out=score.score(self.samui,obs,truth)["tiers"]["strict_plus_operator_managed"]
        met=out["fields"]["building"]["years"]
        self.assertEqual((met["correct"],met["wrong"],met["accepted_unresolved"]), (0,2,2))
        self.assertEqual(out["proven_wrong_construction_year_features"],1)
        self.assertEqual(out["proven_invented_construction_year_features"],1)
        truth["rows"][1]["checks"][0]["sources"]=[]
        with self.assertRaisesRegex(score.ScoreError,"resolved independent review"):
            score.score(self.samui,obs,truth)

    def test_nonaccepted_claim_duplicate_checks_and_unsupported_scope(self):
        obs, truth=self.pair(self.samui)
        obs["rows"][0]["claims"]=[claim()]
        with self.assertRaisesRegex(score.ScoreError,"nonaccepted"):
            score.score(self.samui,obs,truth)
        self.accepted_claim(obs,0,claim(),claim(value="another"))
        with self.assertRaisesRegex(score.ScoreError,"duplicate field"):
            score.score(self.samui,obs,truth)
        self.accepted_claim(obs,0,claim())
        truth["rows"][0]["checks"]=[check(),check(value=" EXAMPLE SITE ")]
        with self.assertRaisesRegex(score.ScoreError,"duplicate independent"):
            score.score(self.samui,obs,truth)
        truth["rows"][0]["checks"]=[check(scope="building",tier="operator_managed")]
        with self.assertRaisesRegex(score.ScoreError,"cannot verify a physical building"):
            score.score(self.samui,obs,truth)
        truth["rows"][0]["checks"]=[check(scope="site",exclusive=True),check(scope="building")]
        with self.assertRaisesRegex(score.ScoreError,"incompatible exclusive"):
            score.score(self.samui,obs,truth)

    def test_moscow_current_historic_by_sa_candidates_unknown(self):
        obs, truth=self.pair(self.moscow)
        self.accepted_photo(obs,0,photo("current"))
        truth["rows"][0]["photos"]=[photo_review("current")]
        self.accepted_photo(obs,1,photo("historic",era="historic",license="PD"))
        truth["rows"][1]["photos"]=[photo_review("historic",era="historic",license="PD")]
        self.accepted_photo(obs,2,photo("by-sa",use="display_only",license="CC_BY_SA"))
        truth["rows"][2]["photos"]=[photo_review("by-sa",license="CC_BY_SA")]
        self.accepted_photo(obs,3,photo("sa-generation",license="CC_BY_SA"))
        truth["rows"][3]["photos"]=[photo_review("sa-generation",license="CC_BY_SA")]
        obs["rows"][4]["decision"]="candidate"
        obs["rows"][4]["photos"]=[photo("candidate",status="candidate")]
        truth["rows"][4]["photos"]=[photo_review("candidate")]
        self.accepted_photo(obs,5,photo("uncertain"))
        truth["rows"][5]["photos"]=[photo_review("uncertain",verdict="unresolved",visual=False,tier="unknown")]
        self.accepted_photo(obs,6,photo("misdated"))
        truth["rows"][6]["photos"]=[photo_review("misdated",era="historic")]
        self.accepted_photo(obs,7,photo("wrong-building"))
        truth["rows"][7]["photos"]=[photo_review("wrong-building",verdict="wrong",visual=False)]
        self.accepted_photo(obs,8,photo("site"))
        truth["rows"][8]["photos"]=[photo_review("site",scope="site",tier="operator_managed")]
        self.accepted_photo(obs,9,photo("no-author"))
        truth["rows"][9]["photos"]=[photo_review("no-author",author=False)]
        self.accepted_photo(obs,10,photo("display-not-gen",use="display_only"))
        truth["rows"][10]["photos"]=[photo_review("display-not-gen")]
        out=score.score(self.moscow,obs,truth)
        strict=out["tiers"]["strict"]
        broader=out["tiers"]["strict_plus_operator_managed"]
        self.assertEqual(out["candidate_only_features"],1)
        self.assertEqual(out["observed_asset_states"]["candidate"],1)
        self.assertEqual((strict["correct_photo_assets"],strict["wrong_photo_assets"],strict["unresolved_photo_assets"]),(4,3,3))
        self.assertEqual((broader["wrong_photo_assets"],broader["unresolved_photo_assets"]),(4,2))
        cov=broader["coverage"]
        self.assertEqual(cov["current_generation"]["confirmed_coverage_all96"],score.ratio(1,96))
        self.assertEqual(cov["current_display"]["confirmed_coverage_all96"],score.ratio(3,96))
        self.assertEqual(cov["historic_generation"]["confirmed_coverage_all96"],score.ratio(1,96))
        self.assertEqual(cov["current_cc_by_sa_display_only"]["confirmed_coverage_all96"],score.ratio(1,96))
        self.assertEqual(cov["current_generation"]["known_independent_positive_features"],3) # current, candidate, display-not-gen
        self.assertEqual(cov["current_generation"]["recall_among_known_positive_only"],score.ratio(1,3))
        self.assertEqual(broader["precision_among_resolved_accepted_assets"],score.ratio(4,8))
        self.assertEqual(sum(broader["exclusive_feature_outcomes"].values()),96)

    def test_moscow_feature_mixed_and_wrong_not_hidden(self):
        obs, truth=self.pair(self.moscow)
        self.accepted_photo(obs,0,photo("good"),photo("second",use="display_only"),photo("wrong"),photo("unknown"))
        truth["rows"][0]["photos"]=[photo_review("good"),photo_review("second"),
                                   photo_review("wrong",verdict="wrong",visual=False)]
        met=score.score(self.moscow,obs,truth)["tiers"]["strict"]
        self.assertEqual(met["exclusive_feature_outcomes"]["mixed"],1)
        self.assertEqual(met["features_with_any_correct_asset"],1)
        self.assertEqual(met["features_with_any_wrong_asset"],1)
        self.assertEqual(met["features_with_any_unresolved_asset"],1)
        self.assertEqual(met["conservative_feature_gate"]["wrong"],1)
        self.assertEqual(met["conservative_precision_among_resolved_features"],score.ratio(0,1))
        self.assertEqual(met["coverage"]["current_display"]["confirmed_coverage_all96"],score.ratio(1,96))

    def test_moscow_target_92_not_91_and_no_resampling(self):
        obs, truth=self.pair(self.moscow)
        for i in range(92):
            self.accepted_photo(obs,i,photo(f"photo-{i}"))
            truth["rows"][i]["photos"]=[photo_review(f"photo-{i}")]
        target=score.score(self.moscow,obs,truth)["tiers"]["strict"]["current_95_percent_target"]
        self.assertEqual((target["required"],target["denominator"],target["current_generation_confirmed"]),(92,96,92))
        self.assertTrue(target["current_generation_target_reached"])
        obs["rows"][91]["photos"][0]["status"]="candidate"
        obs["rows"][91]["decision"]="candidate"
        target=score.score(self.moscow,obs,truth)["tiers"]["strict"]["current_95_percent_target"]
        self.assertEqual(target["current_generation_confirmed"],91)
        self.assertFalse(target["current_generation_target_reached"])

    def test_moscow_license_unknown_and_invalid_duplicate_status(self):
        obs, truth=self.pair(self.moscow)
        self.accepted_photo(obs,0,photo("license-unknown",license="unknown"))
        truth["rows"][0]["photos"]=[photo_review("license-unknown",license="unknown",license_verified=False)]
        met=score.score(self.moscow,obs,truth)["tiers"]["strict"]
        self.assertEqual((met["wrong_photo_assets"],met["unresolved_photo_assets"]),(0,1))
        obs["rows"][0]["photos"].append(copy.deepcopy(obs["rows"][0]["photos"][0]))
        with self.assertRaisesRegex(score.ScoreError,"duplicate photo ID"):
            score.score(self.moscow,obs,truth)
        obs["rows"][0]["photos"].pop()
        obs["rows"][0]["decision"]="not_attempted"
        with self.assertRaisesRegex(score.ScoreError,"inconsistent"):
            score.score(self.moscow,obs,truth)
        obs["rows"][0]["decision"]="accepted"
        truth["rows"][0]["photos"][0]["license_verified"]=True
        with self.assertRaisesRegex(score.ScoreError,"unknown license"):
            score.score(self.moscow,obs,truth)

    def test_cli_json_and_duplicate_keys(self):
        with tempfile.TemporaryDirectory() as td:
            o,t=Path(td)/"o.json",Path(td)/"t.json"
            obs,truth=self.pair(self.samui)
            o.write_text(json.dumps(obs),encoding="utf-8");t.write_text(json.dumps(truth),encoding="utf-8")
            cmd=[sys.executable,str(score.BASE/"score.py"),"--cohort","samui80"]
            completed=subprocess.run([*cmd,str(o),str(t)],capture_output=True,text=True)
            self.assertEqual(completed.returncode,0,completed.stderr)
            out=json.loads(completed.stdout)
            self.assertEqual(out["full_frozen_denominator"],80)
            self.assertEqual(out["input_sha256"],{"observed":hashlib.sha256(o.read_bytes()).hexdigest(),
                                                  "independent_truth":hashlib.sha256(t.read_bytes()).hexdigest()})
            self.assertEqual(subprocess.run([*cmd,str(o),str(o)],capture_output=True).returncode,2)
            o.write_text('{"rows":[],"rows":[]}',encoding="utf-8")
            result=subprocess.run([*cmd,str(o),str(t)],capture_output=True,text=True)
            self.assertEqual(result.returncode,2)
            self.assertIn("duplicate JSON key",result.stderr)

if __name__ == "__main__":
    unittest.main()
