#!/usr/bin/env python3
"""Download only the three pinned NYC Open Data snapshots, fail on revisions.
The portal may replace a historical snapshot; in that case use the original
verified archive outside Git or perform a new separately reviewed import.
"""
import argparse
import concurrent.futures
import gzip
import json
from pathlib import Path
import time
from urllib.parse import urlencode
from urllib.request import Request, urlopen

from import_nyc import PINS, pinned_rows

BASE = "https://data.cityofnewyork.us"
DATASETS = {
    "lpc": ("gpmc-yuvp", 1796316024, 5000, { "$order": ":id" }),
    "foot": ("5zhs-2jue", 1798504759, 5000, { "$order": "objectid",
        "$select": "the_geom,bin,doitt_id,base_bbl,mappluto_bbl,feature_code,name,objectid",
        "$where": "(bin >= 1000000 AND bin < 2000000) OR starts_with(base_bbl,'1')" }),
    "addr": ("uf93-f8nk", 1783411805, 10000, { "$order": "objectid",
        "$select": "the_geom,bin,boroughcode,addresspointid,house_number,house_number_suffix,house_number_range,house_number_range_suffix,hyphen_type,full_street_name,address_status,validation",
        "$where": "boroughcode='1'" }),
}

def read(url):
    req = Request(url, headers={"User-Agent":"Steria NYC public-data audit; offline snapshot", "Accept-Encoding":"gzip"})
    with urlopen(req, timeout=90) as response:
        raw = response.read()
        return gzip.decompress(raw) if response.headers.get("Content-Encoding") == "gzip" else raw

def metadata(id_, revision, out):
    raw = read(f"{BASE}/api/views/{id_}.json")
    if json.loads(raw).get("rowsUpdatedAt") != revision:
        raise RuntimeError(f"{id_}: snapshot has changed; historical pinned archive required")
    (out / f"{id_}-metadata.json").write_bytes(raw)

def page(out, prefix, id_, params, offset):
    raw = read(f"{BASE}/resource/{id_}.json?" + urlencode(params))
    if not isinstance(json.loads(raw),list):
        raise RuntimeError("not a row list")
    (out / f"{prefix}-{offset:05}.json").write_bytes(raw)

def main():
    arg = argparse.ArgumentParser()
    arg.add_argument("--out", type=Path, required=True)
    a = arg.parse_args()
    a.out.mkdir(parents=True, exist_ok=True)
    for prefix,(id_,revision,step,baseparams) in DATASETS.items():
        metadata(id_,revision,a.out)
        # A bounded, one-time snapshot; no live API dependency or repeated
        # city crawling. Respect provider failure/rate limits and stop.
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            jobs = [pool.submit(page,a.out,prefix,id_,dict(baseparams,**{"$limit":step,"$offset":off}),off)
                    for off in range(0,PINS[prefix][0],step)]
            for j in concurrent.futures.as_completed(jobs):
                j.result()
        metadata(id_,revision,a.out)
        pinned_rows(a.out,prefix)
        print(prefix, "verified")
        time.sleep(1)

if __name__ == "__main__":
    main()
