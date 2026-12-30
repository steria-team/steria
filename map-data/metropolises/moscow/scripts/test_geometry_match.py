import unittest
from geometry_match import choose_overlap
class GeometryTests(unittest.TestCase):
    def test_single_strong(self):
        a=(.9,.95,.94,'msk-osm-way-1',{})
        self.assertEqual(choose_overlap([a]),(a,None))
    def test_split(self):
        self.assertEqual(choose_overlap([(.5,.5,1,'a',{}),(.5,.5,1,'b',{})])[1],'geometry_below_threshold')
    def test_ambiguous(self):
        self.assertEqual(choose_overlap([(.95,.99,.96,'a',{}),(.4,.4,.9,'b',{})])[1],'ambiguous_multiple_footprints')
    def test_small_overlap_does_not_force_wrong_match(self):
        a=(.9,.95,.94,'a',{})
        self.assertEqual(choose_overlap([(.02,.02,.9,'b',{}),a]),(a,None))
    def test_empty(self):
        self.assertEqual(choose_overlap([]),(None,'no_overlap'))
if __name__=='__main__':unittest.main()
