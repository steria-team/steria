package citymap

import (
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

// The link of this source is its query; every other link loses it.
func TestPrawdomLinkKeepsTheHouse(t *testing.T) {
	const page = "https://prawdom.ru/dom.php?hm=772750_9%2F1%20%F1%F2%F0.1"
	if got := safeTraceURL(page); got != page {
		t.Fatal(got)
	}
	const mapPage = "https://www.moscowmap.ru/adress_all.asp?dom=98655"
	if got := safeTraceURL(mapPage); got != mapPage || houses.MoscowMapPage(mapPage+"&a=1") || houses.MoscowMapPage("https://www.moscowmap.ru/a.asp?dom=1") {
		t.Fatal(got)
	}
	for _, raw := range []string{page + "&token=1", "https://prawdom.ru/bld_pupl.php?hm=1_1", "https://example.org/dom.php?hm=1_1"} {
		if houses.PrawdomPage(raw) || safeTraceURL(raw) == raw {
			t.Error(raw)
		}
	}
	fact := Fact{Value: "1966", Source: Source{URL: page, Title: "Правдом"}}.WithProvenance(false)
	if got := mergeMissing(nil, map[string][]Fact{"years": {fact}}); got["years"].Value != "1966" {
		t.Fatalf("%+v", got)
	}
}
