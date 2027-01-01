package houses

import "testing"

func TestMytishchiDrawingCapabilityMatchesMoscow(t *testing.T) {
	for _, tc := range []struct {
		name, address string
		photo         *Photo
		want          bool
	}{
		{"", "улица Мира, 10", nil, true},
		{"Театр ФЭСТ", "", nil, true},
		{"Здание", "", nil, false},
		{"", "улица Мира", nil, false},
		{"", "", &Photo{}, true},
	} {
		for _, district := range []string{"", "mytishchi"} {
			h := House{CityID: "msk", DistrictID: district, FeatureID: "msk-osm-way-2", Name: tc.name, Address: tc.address, Photo: tc.photo}
			if got := h.CanGenerateIllustration(); got != tc.want {
				t.Fatalf("district %q, name %q, address %q: got %t, want %t", district, tc.name, tc.address, got, tc.want)
			}
		}
	}
}
