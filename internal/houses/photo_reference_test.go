package houses

import "testing"

func TestPhotoReferenceSourceOnlyValidation(t *testing.T) {
	const title = "File:Exact house.jpg"
	const page = "https://commons.wikimedia.org/wiki/File:Exact_house.jpg"
	r := NewCommonsReference(title, page, "strict_commons_identity_coordinates", "")
	if !r.ValidDiscovery() || r.SourcePage != page || !r.DiscoveryOnly || r.LicenseStatus != "unverified" {
		t.Fatal(r)
	}
	for _, bad := range []string{"http://commons.wikimedia.org/wiki/File:Exact_house.jpg", "https://evil.example/wiki/File:Exact_house.jpg", "https://commons.wikimedia.org@evil.example/wiki/File:Exact_house.jpg", "https://commons.wikimedia.org:443/wiki/File:Exact_house.jpg", page + "?access_token=x", page + "#secret", "https://commons.wikimedia.org/wiki/File:Other.jpg"} {
		if r := NewCommonsReference(title, bad, "strict_commons_identity_coordinates", ""); r != nil {
			t.Fatal("accepted", bad)
		}
	}
	if r := NewCommonsReference(title, page, "wlm_exact_address_point", "https://evil.example"); r != nil {
		t.Fatal("unsafe attribution")
	}
	published := PublishedPhotoReference(&Photo{Page: page, CaptureDate: "2015-07-30"})
	if published == nil || published.DiscoveryOnly || published.LicenseStatus != "unverified" || published.CaptureDate != "2015-07-30" {
		t.Fatal(published)
	}
	if NewCommonsReference("File:../Exact house.jpg", page, "strict_commons_identity_coordinates", "") != nil {
		t.Fatal("bad file title")
	}
}
