package birds

import "testing"

func TestProtocolRelativeVoiceLicenseAndExactDownload(t *testing.T) {
	valid := voice{
		ID: "2002", Gen: "Alcedo", Sp: "atthis", Rec: "Fixture",
		Lic:  "//creativecommons.org/licenses/by-nc-sa/4.0/",
		File: "//www.xeno-canto.org/2002/download",
		Type: "call", Length: "0:41", Q: "A",
	}
	wantLicense := "https://creativecommons.org/licenses/by-nc-sa/4.0/"
	for _, file := range []string{
		"//www.xeno-canto.org/2002/download",
		"https://www.xeno-canto.org/2002/download",
		"//xeno-canto.org/2002/download",
		"https://xeno-canto.org/2002/download",
	} {
		v := valid
		v.File = file
		got, ok := parseVoice(fixtureMediaSci, v)
		if !ok || got.LicenseURL != wantLicense || got.License != "CC BY-NC-SA 4.0" || got.SourceURL != "https://xeno-canto.org/2002" || !licensedBirdMedia(got) {
			t.Fatal("valid compatibility URL not canonicalized")
		}
	}
	if label, link := creativeCommons("//www.creativecommons.org/licenses/by-sa/4.0/"); label != "CC BY-SA 4.0" || link != "https://creativecommons.org/licenses/by-sa/4.0/" {
		t.Fatal("valid allowed CC host not canonicalized")
	}
	for _, bad := range []string{
		"//evil.invalid/licenses/by-nc-sa/4.0/",
		"//creativecommons.org.evil.invalid/licenses/by-nc-sa/4.0/",
		"//www.creativecommons.org.evil.invalid/licenses/by-nc-sa/4.0/",
		"//evil@creativecommons.org/licenses/by-nc-sa/4.0/",
		"//creativecommons.org:443/licenses/by-nc-sa/4.0/",
		"//creativecommons.org/licenses/by-nc-sa/4.0/?evil=1",
		"//creativecommons.org/licenses/by-nc-sa/4.0/#evil",
		"///creativecommons.org/licenses/by-nc-sa/4.0/",
		"//creativecommons.org/licenses/xx/4.0/",
	} {
		v := valid
		v.Lic = bad
		if _, ok := parseVoice(fixtureMediaSci, v); ok {
			t.Fatal("invalid relative license accepted", bad)
		}
	}
	for _, bad := range []string{
		"//www.xeno-canto.org.evil.invalid/2002/download",
		"//www.xeno-canto.org/2003/download",
		"//www.xeno-canto.org/2002/download/",
		"//www.xeno-canto.org/2002/download?evil=1",
		"//www.xeno-canto.org/2002/download#evil",
		"//user@www.xeno-canto.org/2002/download",
		"https://www.xeno-canto.org:443/2002/download",
		"http://www.xeno-canto.org/2002/download",
		"//www.xeno-canto.org/2002/%64ownload",
	} {
		v := valid
		v.File = bad
		if _, ok := parseVoice(fixtureMediaSci, v); ok {
			t.Fatal("invalid alternate download accepted", bad)
		}
	}
}
