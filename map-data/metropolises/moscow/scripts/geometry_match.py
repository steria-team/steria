"""Conservative geometry-only candidate scoring, followed by identity checks."""
def choose_overlap(overlap):
    """Each entry is (IoU, source coverage, footprint coverage, feature_id, data).

    Returns a single strong geometric candidate or an explicit rejection.
    The caller still must verify exact identity and reverse uniqueness.
    """
    if not overlap:return None,'no_overlap'
    ordered=sorted(overlap,key=lambda v:(-v[0],v[3]))
    iou,source_coverage,footprint_coverage,*_=ordered[0]
    if iou<.65 or source_coverage<.75 or footprint_coverage<.75:
        return None,'geometry_below_threshold'
    if sum(v[1] for v in ordered[1:] if v[2]>=.15)>.15 or any(v[0]>.2 for v in ordered[1:]):
        return None,'ambiguous_multiple_footprints'
    return ordered[0],None
