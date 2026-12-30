"""Synthetic-only, deterministic street-photo *candidate* ranking. No network/images."""
from dataclasses import dataclass
import math
from typing import Optional

EARTH_M = 6371008.8
EPS = 1e-8
MAX_DIST_M = 250.0
MIN_DIST_M = 3.0
GEOMETRY_MARGIN_M = 2.0
DEFAULT_GPS_ERROR_M = 5.0
DEFAULT_HEADING_ERROR_DEG = 10.0
RAY_COUNT = 31
ORDER = {
    "framed_candidate": 0, "framed_without_occlusion_data": 1,
    "perspective_ambiguous": 2, "partial_frame": 3,
    "uncertainty_margin": 4, "potentially_occluded": 5,
    "panorama_manual": 6, "not_framed": 7, "inside_target": 8,
    "too_near": 9, "too_far": 10, "missing_metadata": 11,
    "invalid_input": 12,
}


@dataclass(frozen=True)
class Camera:
    candidate_id: str
    lat: float
    lon: float
    heading_true_north_deg: Optional[float] = None
    horizontal_fov_deg: Optional[float] = None
    panorama: bool = False
    position_accuracy_m: Optional[float] = None
    heading_accuracy_deg: Optional[float] = None


def finite(x):
    return type(x) in (float, int) and math.isfinite(x)


def xy(lat, lon, origin_lat, origin_lon):
    if not finite(lat) or not finite(lon) or abs(lat) > 90 or abs(lon) > 180:
        raise ValueError("invalid lon/lat")
    if abs(origin_lat) >= 85 or abs(lon - origin_lon) > 180:
        raise ValueError("polar/antimeridian geometry outside local model")
    return (EARTH_M * math.radians(lon-origin_lon)*math.cos(math.radians(origin_lat)),
            EARTH_M * math.radians(lat-origin_lat))


def cross(a,b):
    return a[0]*b[1]-a[1]*b[0]


def sub(a,b):
    return a[0]-b[0], a[1]-b[1]


def point_segment(p,a,b):
    v=sub(b,a); w=sub(p,a); vv=v[0]**2+v[1]**2
    t=max(0,min(1,(w[0]*v[0]+w[1]*v[1])/vv)) if vv>EPS else 0.
    return math.hypot(w[0]-t*v[0],w[1]-t*v[1])


def segment_intersects(a,b,c,d):
    """Includes touching/collinear, for fail-closed ring validation."""
    o=[cross(sub(b,a),sub(c,a)),cross(sub(b,a),sub(d,a)),
       cross(sub(d,c),sub(a,c)),cross(sub(d,c),sub(b,c))]
    if o[0]*o[1]<-EPS and o[2]*o[3]<-EPS:
        return True
    return any(abs(orient)<=EPS and point_segment(p,q,r)<=EPS
               for orient,p,q,r in ((o[0],c,a,b),(o[1],d,a,b),(o[2],a,c,d),(o[3],b,c,d)))


def project_polygon(geometry, camera):
    # Only simple single exterior Polygon; no holes/multipoly/3D.
    if not isinstance(geometry,dict) or geometry.get("type")!="Polygon":
        raise ValueError("only single exterior Polygon supported")
    rings=geometry.get("coordinates")
    if not isinstance(rings,(list,tuple)) or len(rings)!=1:
        raise ValueError("holes unsupported")
    ring=rings[0]
    if not isinstance(ring,(list,tuple)) or not 4<=len(ring)<=513 or ring[0]!=ring[-1]:
        raise ValueError("open, small or oversized ring")
    if any(not isinstance(p,(list,tuple)) or len(p)!=2 for p in ring):
        raise ValueError("expected 2D lon/lat")
    points=[xy(lat,lon,camera.lat,camera.lon) for lon,lat in ring]
    if any(math.hypot(*sub(b,a))<EPS for a,b in zip(points,points[1:])):
        raise ValueError("duplicate adjacent vertex")
    if abs(sum(cross(a,b) for a,b in zip(points,points[1:])))/2 < 0.01:
        raise ValueError("degenerate ring")
    edges=list(zip(points,points[1:]))
    for i,(a,b) in enumerate(edges):
        for j in range(i+2,len(edges)):
            if i==0 and j==len(edges)-1: continue
            if segment_intersects(a,b,*edges[j]):
                raise ValueError("self-intersection/non-simple ring")
    return points


def nearest_and_inside(ring):
    distance=min(point_segment((0,0),a,b) for a,b in zip(ring,ring[1:]))
    inside=False
    for (ax,ay),(bx,by) in zip(ring,ring[1:]):
        if (ay>0)!=(by>0) and 0<ax+(bx-ax)*(-ay)/(by-ay):
            inside=not inside
    return distance, inside or distance<EPS


def bearing(p):
    # Geographic true-north clockwise, east=x, north=y.
    return math.degrees(math.atan2(p[0],p[1]))%360


def wrap(a):
    return (a+180)%360-180


def angular_arc(ring):
    """Smallest circular interval containing vertex bearings, [start,start+span]."""
    a=sorted(set(bearing(v) for v in ring[:-1]))
    gaps=[((a[(i+1)%len(a)]-v)%360,i) for i,v in enumerate(a)]
    gap,i=max(gaps)
    return a[(i+1)%len(a)],360-gap


def overlap(arc, heading, half_fov):
    start,span=arc
    offset=wrap(start-heading)
    return min(span,sum(max(0,min(offset+k*360+span,half_fov)
                              -max(offset+k*360,-half_fov)) for k in (-1,0,1)))


def ray_hit(ring,angle):
    """Nearest positive intersection of planar ray with a polygon boundary."""
    rad=math.radians(angle); d=(math.sin(rad),math.cos(rad)); hits=[]
    for a,b in zip(ring,ring[1:]):
        e=sub(b,a); den=cross(d,e)
        if abs(den)<EPS: continue
        t=cross(a,e)/den; u=cross(a,d)/den
        if t>=0 and -EPS<=u<=1+EPS:
            hits.append(t)
    return min(hits,default=math.inf)


def result(c,status,**metrics):
    return {"candidate_id":c.candidate_id,"status":status,
            "review_required":True,"geometry_only":True,**metrics}


def evaluate(target,camera,neighbors=None):
    c=camera
    try:
        if not isinstance(c.candidate_id,str) or not c.candidate_id:
            raise ValueError("candidate ID required")
        xy(c.lat,c.lon,c.lat,c.lon)
        ring=project_polygon(target,c)
        distance,inside=nearest_and_inside(ring)
        base={"nearest_distance_m":distance}
        if inside: return result(c,"inside_target",**base)
        if distance<MIN_DIST_M: return result(c,"too_near",**base)
        if distance>MAX_DIST_M or max(map(lambda v:math.hypot(*v),ring))>500:
            return result(c,"too_far",**base)
        arc=angular_arc(ring); span=arc[1]; middle=(arc[0]+span/2)%360
        base.update(target_bearing_deg=middle,angular_span_deg=span)
        if c.panorama:
            # Original panorama, NO crop, NO angle inference.
            return result(c,"panorama_manual",**base)
        h,f=c.heading_true_north_deg,c.horizontal_fov_deg
        if h is None or f is None: return result(c,"missing_metadata",**base)
        if not finite(h) or not 0<=h<360 or not finite(f) or not 0<f<180:
            raise ValueError("true-north heading [0,360) and horizontal FoV (0,180) required")
        if span>=180 or span<=EPS:
            return result(c,"perspective_ambiguous",**base)
        pos=DEFAULT_GPS_ERROR_M if c.position_accuracy_m is None else c.position_accuracy_m
        yaw=DEFAULT_HEADING_ERROR_DEG if c.heading_accuracy_deg is None else c.heading_accuracy_deg
        if not finite(pos) or pos<0 or not finite(yaw) or yaw<0 or yaw>180:
            raise ValueError("invalid uncertainty")
        # Conservative bearing dilation. If location uncertainty reaches footprint,
        # stable line of sight cannot be asserted.
        positional_margin=math.degrees(math.asin(min(1,(pos+GEOMETRY_MARGIN_M)/distance)))
        margin=yaw+positional_margin
        coverage=overlap(arc,h,f/2)/span
        center=abs(wrap(middle-h))
        fill=span/f
        base.update(frame_coverage=coverage,angular_frame_fill=fill,
                    center_offset_deg=center,uncertainty_deg=margin,
                    assumed_accuracy=(c.position_accuracy_m is None or c.heading_accuracy_deg is None))
        if coverage<=EPS and overlap(arc,h,f/2+margin)<=EPS:
            return result(c,"not_framed",**base)
        if coverage<1-EPS:
            return result(c,"partial_frame",**base)
        if center+span/2+margin>f/2:
            return result(c,"uncertainty_margin",**base)
        if span<3.0:
            return result(c,"perspective_ambiguous",**base)
        if neighbors is None:
            return result(c,"framed_without_occlusion_data",**base)
        if not isinstance(neighbors,(tuple,list)) or len(neighbors)>64:
            raise ValueError("neighbors list capped at 64")
        near=[]
        for geom in neighbors:
            other=project_polygon(geom,c)
            nd,ni=nearest_and_inside(other)
            if ni: return result(c,"perspective_ambiguous",**base,reason="camera_inside_neighbor")
            if nd>=500: continue
            near.append((other,nd))
        occluded=uncertain=total=0
        for i in range(RAY_COUNT):
            angle=arc[0]+span*(i+.5)/RAY_COUNT
            td=ray_hit(ring,angle)
            if not math.isfinite(td): continue
            total+=1
            od=min((ray_hit(o,angle) for o,_ in near),default=math.inf)
            if od+GEOMETRY_MARGIN_M<td: occluded+=1
            elif math.isfinite(od) and od-GEOMETRY_MARGIN_M<td: uncertain+=1
        if total==0:
            return result(c,"perspective_ambiguous",**base,reason="no_ray_intersections")
        base.update(occluded_ray_fraction=occluded/total,uncertain_ray_fraction=uncertain/total)
        if occluded or uncertain:
            return result(c,"potentially_occluded",**base)
        # Neighbor may dominate the frame without physically intercepting target.
        for other,nd in near:
            oa=angular_arc(other); width=overlap(oa,h,f/2)
            ocenter=abs(wrap(oa[0]+oa[1]/2-h))
            if nd<distance and width>=.65*span and ocenter<=center+10:
                return result(c,"perspective_ambiguous",**base,reason="nearer_comparable_neighbor_in_frame")
        return result(c,"framed_candidate",**base)
    except (TypeError,ValueError,IndexError,OverflowError) as e:
        return result(c,"invalid_input",reason=str(e))


def rank_candidates(target,cameras,neighbors=None):
    """Not a probability, list ordered for *manual inspection*, never acceptance.
    Stable IDs required; sorting does not modify source candidates.
    """
    cameras=list(cameras)
    ids=[c.candidate_id for c in cameras]
    if len(ids)!=len(set(ids)):
        raise ValueError("duplicate candidate IDs")
    rows=[evaluate(target,c,neighbors) for c in cameras]
    return sorted(rows,key=lambda r:(
        ORDER[r["status"]],-r.get("frame_coverage",0),
        r.get("occluded_ray_fraction",0)+r.get("uncertain_ray_fraction",0),
        r.get("center_offset_deg",math.inf),
        -r.get("angular_span_deg",0),r.get("nearest_distance_m",math.inf),
        r["candidate_id"]))
