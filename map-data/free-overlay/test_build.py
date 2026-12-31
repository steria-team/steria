"""Small offline regression cases for the importer's data rejection rules."""
import unittest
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

if __name__ == "__main__":
    unittest.main()
