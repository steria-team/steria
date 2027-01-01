package main

import (
	"flag"
	"github.com/steria-team/steria/internal/citymap"
	"log"
)

func main() {
	var o citymap.PackBuildOptions
	flag.StringVar(&o.City, "city", "", "msk, bangkok or nyc")
	flag.StringVar(&o.Input, "input", "", "GeoJSON or gzip")
	flag.StringVar(&o.OutputDir, "out", "", "parent pack directory")
	flag.StringVar(&o.Snapshot, "snapshot", "", "RFC3339 snapshot")
	flag.StringVar(&o.HOITH, "hoith", "", "HOITH matched sidecar")
	flag.StringVar(&o.Landmarks, "landmarks", "", "landmark JSON")
	flag.StringVar(&o.OSM, "osm", "", "public POI sidecar")
	flag.BoolVar(&o.Mytishchi, "mytishchi", false, "import building-tag facts only for the audited Mytishchi extension")
	flag.Parse()
	if e := citymap.BuildMetroPack(o); e != nil {
		log.Fatal(e)
	}
}
