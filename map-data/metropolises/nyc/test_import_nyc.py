"""Offline unit tests: no requests, never import protected photos."""
import unittest
from import_nyc import (
    address_index, designation_key, geometry_index, match_lpc, point_key,
    transform, value, year_precision, true_bin,
)

def footprint(doitt, bin_, bbl, x=0, type_="2100"):
    return {
        "doitt_id":str(doitt), "bin":str(bin_), "base_bbl":str(bbl), "mappluto_bbl":str(bbl),
        "feature_code":type_,
        "the_geom":{"type":"MultiPolygon","coordinates":[[[[-73.99+x,40.75],[-73.9899+x,40.75],[-73.9899+x,40.7501],[-73.99+x,40.7501],[-73.99+x,40.75]]]]},
    }

def lpc(f, **kw):
    return dict(f, bbl=f["base_bbl"], borough="MN", des_addres="350 Fifth Avenue", date_low="1931",
                date_high="1931", date_combo="c. 1931", circa="1", arch_build="Not determined",
                style_prim="Art Deco", use_orig="Commercial", use_other="Residential", build_type="Office",
                build_nme="Fixture Building", **kw)

def point(bin_, n="350", x=.00005, id_="1", street="5 AVE", **kw):
    r={"addresspointid":id_,"bin":str(bin_),"boroughcode":"1","house_number":n,"full_street_name":street,
       "hyphen_type":"N","the_geom":{"type":"Point","coordinates":[-73.99+x,40.75005]}}
    r.update(kw)
    return r

class ImportTests(unittest.TestCase):
    def test_exact_link_unknown_and_historic_use(self):
        f=footprint(1,1000123,1000010001)
        unlinked=footprint(2,1000124,1000010002,.0002)
        catalog,stats=transform([lpc(f)],[f,unlinked],[point(1000123)])
        self.assertEqual(stats["footprints"],2)
        self.assertEqual(stats["linked_lpc"],1)
        known,unknown=catalog["features"]
        self.assertTrue(known["properties"]["has_info"])
        facts=known["properties"]["reported"]
        self.assertEqual(facts["years"]["value"],"c. 1931")
        self.assertEqual(facts["years"]["precision"],"approximate")
        self.assertNotIn("architect",facts)
        self.assertNotIn("purpose",facts)
        self.assertEqual(facts["historical_secondary_use"]["value"],"Residential")
        self.assertEqual(facts["original_purpose"]["value"],"Commercial")
        self.assertEqual(facts["address"]["value"],"350 5 Ave, Manhattan")
        self.assertTrue(all(not v["verified"] and v["confidence"]=="source_reported" for v in facts.values()))
        self.assertFalse(unknown["properties"]["has_info"])
        self.assertNotIn("reported",unknown["properties"])

    def test_reject_duplicate_wrong_bbl_and_low_overlap(self):
        f=footprint(1,1000123,1000010001)
        for rows in ([lpc(f),lpc(f)], [dict(lpc(f),bbl="1000010009")],
                     [dict(lpc(f),the_geom=footprint(7,1000999,1000010001,.0003)["the_geom"])]):
            _,stats=transform(rows,[f],[point(1000123)])
            self.assertEqual(stats["linked_lpc"],0)
        _,stats=transform([lpc(f)],[f,dict(f,doitt_id="9")],[point(1000123)])
        self.assertEqual(stats["linked_lpc"],0)

    def test_address_fallback_only_missing_bin_exact_point_and_bbl(self):
        f=footprint(1,1000123,1000010001)
        row=dict(lpc(f),bin="1000000")
        for pts,want in [([point(1000123)],1),([point(1000123,n="351")],0),([point(1000123,hyphen_type="R",house_number_range="352")],0)]:
            catalog,stats=transform([row],[f],pts)
            self.assertEqual(stats["linked_lpc"],want)
            if want:
                src=catalog["features"][0]["properties"]["reported"]["years"]["source"]
                self.assertRegex(src["source_id"], r"^ROW:[0-9a-f]{64};BBL:1000010001$")
                self.assertEqual(src["match"],"exact_address_bbl_geometry")
        del row["bin"]
        _,stats=transform([row],[f],[point(1000123)])
        self.assertEqual(stats["linked_lpc"],1)
        _,stats=transform([dict(row,bin="1000777")],[f],[point(1000123)])
        self.assertEqual(stats["linked_lpc"],0)

    def test_ambiguous_address_no_alias_and_no_range_expansion(self):
        f=footprint(1,1000123,1000010001)
        f2=footprint(2,1000124,1000010002,.0002)
        rows,geom=geometry_index([f,f2])
        aliases,out,stats=address_index(rows,geom,[point(1000123),point(1000124,x=.00025,id_="2")])
        self.assertEqual(aliases,{})
        self.assertEqual(stats["ambiguous_aliases"],1)
        self.assertEqual(point_key(point(1000123,hyphen_type="R",house_number_range="352")),"")
        self.assertEqual(designation_key({"des_addres":"350-352 Fifth Ave"}),"")
        self.assertEqual(designation_key({"des_addres":"350 5th Ave"}),"350 5 AVE")
        self.assertEqual(designation_key({"des_addres":"350 Fifth Avenue"}),"350 5 AVE")

    def test_pad_temporary_bin_not_a_building_id(self):
        self.assertFalse(true_bin("1900001"))
        self.assertFalse(true_bin("1000000"))
        self.assertTrue(true_bin("1000123"))
        f=footprint(1,1900001,1000010001)
        _,stats=transform([lpc(f)],[f],[point(1900001)])
        self.assertEqual(stats["linked_lpc"],0)
        self.assertEqual(stats["address_stats"]["unique_aliases"],0)

    def test_year_precision_and_invalid_data(self):
        self.assertEqual(year_precision({"date_combo":"1931","date_low":"1931","date_high":"1931","circa":"0"}),"exact_year")
        self.assertEqual(year_precision({"date_combo":"1929 - 1931","date_low":"1929","date_high":"1931","circa":"0"}),"construction_year_range")
        self.assertEqual(year_precision({"date_combo":"Pre-1854","circa":"1"}),"approximate")
        for raw in ("Not determined", "0", "", "Unknown", "None", "Other", "<tag>"):
            self.assertEqual(value(raw),"")

if __name__=="__main__":
    unittest.main()
