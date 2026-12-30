import math
import unittest
from street_photo_geometry import Camera, EARTH_M, evaluate, rank_candidates

LAT,LON=55.75,37.6

def ll(x,y):
    return [LON+math.degrees(x/(EARTH_M*math.cos(math.radians(LAT)))),
            LAT+math.degrees(y/EARTH_M)]

def rect(x1,y1,x2,y2):
    return {"type":"Polygon","coordinates":[[ll(x1,y1),ll(x2,y1),ll(x2,y2),ll(x1,y2),ll(x1,y1)]]}

def cam(id="a",x=0,y=0,h=0,f=90,**kw):
    lon,lat=ll(x,y)
    kw.setdefault("position_accuracy_m",1);kw.setdefault("heading_accuracy_deg",2)
    return Camera(id,lat,lon,h,f,**kw)

T=rect(-5,25,5,35)

class Geometry(unittest.TestCase):
    def check_result(self, expect,c=cam(),n=(),t=T):
        r=evaluate(t,c,n)
        self.assertEqual(r["status"],expect,r)
        self.assertTrue(r["review_required"])
        self.assertTrue(r["geometry_only"])
        self.assertNotIn("accepted",r)
        return r

    def test_exact_framed_and_nearer_off_axis(self):
        r=self.check_result("framed_candidate",n=[rect(16,4,20,8)])
        self.assertAlmostEqual(r["frame_coverage"],1)
        self.assertAlmostEqual(r["occluded_ray_fraction"],0)
    def test_behind(self): self.check_result("not_framed",cam(h=180))
    def test_partial(self): self.check_result("partial_frame",cam(h=42,f=90))
    def test_uncertain(self): self.check_result("uncertainty_margin",cam(h=31,f=90))
    def test_inside(self): self.check_result("inside_target",cam(y=30))
    def test_missing_heading(self): self.check_result("missing_metadata",cam(h=None))
    def test_missing_fov(self): self.check_result("missing_metadata",cam(f=None))
    def test_occlusion(self):
        r=self.check_result("potentially_occluded",n=[rect(-3,10,3,14)])
        self.assertGreater(r["occluded_ray_fraction"],0.9)
    def test_partial_occlusion(self):
        r=self.check_result("potentially_occluded",n=[rect(0,10,3,14)])
        self.assertGreater(r["occluded_ray_fraction"],0.1)
        self.assertLess(r["occluded_ray_fraction"],0.9)
    def test_neighbor_comparable(self):
        # target east of center; closer distinct building toward central heading.
        target=rect(6,25,12,35)
        self.check_result("perspective_ambiguous",n=[rect(-3,10,1,13)],t=target)
    def test_panorama(self):self.check_result("panorama_manual",cam(h=None,f=360,panorama=True))
    def test_360_unmarked(self):self.check_result("invalid_input",cam(f=360))
    def test_invalid_heading(self):self.check_result("invalid_input",cam(h=-1))
    def test_no_neighbors_data(self):self.check_result("framed_without_occlusion_data",n=None)
    def test_far(self):self.check_result("too_far",cam(y=-300))
    def test_near(self):self.check_result("too_near",cam(y=24))
    def test_invalid_polygon(self):self.check_result("invalid_input",t={"type":"Polygon","coordinates":[[ll(0,0),ll(1,1),ll(1,0),ll(0,1),ll(0,0)]]})
    def test_wrap_north(self):self.check_result("framed_candidate",cam(h=359))
    def test_camera_accuracy(self):self.check_result("uncertainty_margin",cam(position_accuracy_m=50))
    def test_rank_is_order_independent(self):
        cs=[cam("b"),cam("a"),cam("c",h=180)]
        self.assertEqual([r["candidate_id"] for r in rank_candidates(T,cs,[])],["a","b","c"])
        self.assertEqual(rank_candidates(T,cs,[]),rank_candidates(T,reversed(cs),[]))
        with self.assertRaises(ValueError): rank_candidates(T,[cam(),cam()],[])
    def test_invalid_neighbor_never_positive(self):
        self.check_result("invalid_input",n=[{"type":"MultiPolygon","coordinates":[]}])
    def test_boundary_inside(self):self.check_result("inside_target",cam(x=5,y=30))
if __name__=="__main__": unittest.main()
