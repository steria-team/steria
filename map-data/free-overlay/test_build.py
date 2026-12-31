"""Small offline regression cases for the importer's data rejection rules."""
import unittest
import copy
from shapely.geometry import Polygon
import build


def statement(value, qualifiers=None, rank="normal"):
    return {"id":"Q1$fixture","rank":rank,"qualifiers":qualifiers or {},
            "mainsnak":{"snaktype":"value","datavalue":{"value":value}}}


class ImportRules(unittest.TestCase):
    def test_qualifiers_and_deprecated_not_promoted(self):
        e={"claims":{"P149":[statement({"id":"Q2"}),statement({"id":"Q3"}, {"P580": []}),
                            statement({"id":"Q4"},rank="deprecated")]}}
        self.assertEqual([{"id":"Q2"}],[build.value(x) for x in build.source_statements(e,"P149")])
        self.assertNotIn("P571",build.PROPERTY_FIELDS)

    def test_precision_envelope_and_wrong_globe(self):
        p=Polygon([(10,10),(10.001,10),(10.001,10.001),(10,10.001)])
        st={"longitude":10.0005,"latitude":10.0005,"precision":.00001,"globe":"http://www.wikidata.org/entity/Q2"}
        self.assertEqual(build.exact_point(p,{"claims":{"P625":[statement(st)]}})["lon"],10.0005)
        for edited in (dict(st,precision=.01),dict(st,longitude=10.000001),dict(st,globe="http://www.wikidata.org/entity/Q1")):
            with self.assertRaises(ValueError):
                build.exact_point(p,{"claims":{"P625":[statement(edited)]}})

    def test_way_not_approximate_neighbor(self):
        f={"id":"bangkok-osm-way-12"}
        way={"id":12,"version":2,"nodes":[1,2,3,4,1],"tags":{"building":"church"},
             "nodes_geometry":{"1":[0,0,1],"2":[1,0,1],"3":[1,1,1],"4":[0,1,1]}}
        p=Polygon([(0,0),(1,0),(1,1),(0,1)])
        self.assertEqual(build.reviewed_way({"osm_ways":{"12":way}},f,p)["version"],2)
        with self.assertRaises(ValueError):
            build.reviewed_way({"osm_ways":{"12":way}},f,Polygon([(0,0),(1,0),(1,.99),(0,1)]))

    def test_public_document_requires_exact_scope_missing_field_and_hash(self):
        docs= {"doc":{"licence":None,"retrieved_at":"2026-12-31","sha256":"a"*64,
                       "url":"https://example.org/record.pdf","locator":"p. 9 row 1","review":"Exact house 1","title":"Official document"}}
        e={"retrieved_at":"2026-12-31","public_fact_documents":docs}
        c={"city":"msk","public_anchor_address":"Street, 1","identity_review":"Exact way",
           "public_claims":[{"field":"architect","value":"Architect","precision":"source_architect_label","document":"doc"}]}
        f={"id":"msk-osm-way-12","geometry":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1],[0,0]]]},
           "properties":{"source_url":"https://www.openstreetmap.org/way/12","address":"Street, 1"}}
        tags={"addr:street":"Street","addr:housenumber":"1","building":"yes"}
        def run(e,c,f): return build.reviewed_public_record(e,c,f,2,tags,"snapshot","b"*64,"c"*64)
        result=run(e,c,f); self.assertEqual(result["claims"][0]["value"],"Architect")
        self.assertNotIn("license",result["claims"][0]["source"])
        for mutate in (
            lambda ee,cc,ff: ee["public_fact_documents"]["doc"].update(sha256="partial"),
            lambda ee,cc,ff: ee["public_fact_documents"]["doc"].update(licence="CC0"),
            lambda ee,cc,ff: cc.update(public_anchor_address="Street, 2"),
            lambda ee,cc,ff: ff["properties"].update(reported={"architect":{"value":"Existing"}}),
            lambda ee,cc,ff: cc["public_claims"][0].update(field="years",precision="source_building_commission_year"),
            lambda ee,cc,ff: cc["public_claims"][0].update(document="unknown"),
        ):
            ee,cc,ff=copy.deepcopy((e,c,f)); mutate(ee,cc,ff)
            with self.assertRaises((ValueError,KeyError)): run(ee,cc,ff)

if __name__ == "__main__":
    unittest.main()
