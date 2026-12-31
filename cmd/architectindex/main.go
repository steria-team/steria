package main

import (
	"flag"
	"github.com/steria-team/steria/internal/citymap"
	"log"
)

func main() {
	city := flag.String("city", "", "msk, bangkok or nyc")
	packs := flag.String("packs", "", "validated pack parent directory")
	out := flag.String("out", "", "architect index output")
	flag.Parse()
	if e := citymap.BuildArchitectIndex(*packs, *city, *out); e != nil {
		log.Fatal(e)
	}
}
