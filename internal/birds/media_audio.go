package birds

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type voice struct {
	ID, Gen, Sp, Rec, Lic, File, Type, Length, Q string
	FileName                                     string `json:"file-name"`
	Sono                                         struct{ Small string }
}

var sonogramURL = regexp.MustCompile(`^https://xeno-canto\.org/sounds/spectrograms/[a-zA-Z0-9_-]+/([0-9]+)/[a-zA-Z0-9_-]+\.png$`)

// Prefer compact originals within each class. WAV files can be tens of MB.
func (v voice) rank() int {
	rank := songRank(v.Type) * 2
	if strings.HasSuffix(strings.ToLower(v.FileName), ".mp3") {
		return rank
	}
	return rank + 1
}

func songRank(t string) int {
	t = strings.ToLower(t)
	if strings.Contains(t, "song") {
		return 0
	}
	if strings.Contains(t, "call") {
		return 1
	}
	return 2
}
func parseVoice(sci string, v voice) (Media, bool) {
	label, link := creativeCommons(v.Lic)
	id, err := strconv.ParseUint(v.ID, 10, 64)
	if err != nil || id == 0 || label == "" || strings.TrimSpace(v.Rec) == "" || !strings.EqualFold(strings.TrimSpace(v.Gen+" "+v.Sp), sci) {
		return Media{}, false
	}
	src := "https://xeno-canto.org/" + v.ID
	file := v.File
	if strings.HasPrefix(file, "//") {
		file = "https:" + file
	}
	u, err := url.Parse(file)
	// The two provider hosts must point to the exact recording download.
	// Comparing complete strings also rejects queries, fragments, ports
	// and userinfo on this alternative; the static-file rule is unchanged.
	download := file == src+"/download" || file == "https://www.xeno-canto.org/"+v.ID+"/download"
	if err != nil || !safeBirdMedia(u) || !(download || u.Host == "static.xeno-canto.org" && strings.Contains(u.Path, "/XC"+v.ID+"-")) {
		return Media{}, false
	}
	length := 0
	for _, part := range strings.Split(v.Length, ":") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > 3600 {
			length = 0
			break
		}
		length = length*60 + n
	}
	sonogram := ""
	if m := sonogramURL.FindStringSubmatch(v.Sono.Small); len(m) == 2 && m[1] == v.ID {
		sonogram = v.Sono.Small
	}
	return Media{URL: file, Sonogram: sonogram, Author: strings.TrimSpace(v.Rec), Source: "xeno-canto", SourceURL: src, License: label, LicenseURL: link, Type: v.Type, Duration: length, Quality: v.Q}, true
}
func (m *MediaService) voices(ctx context.Context, sci string, r *MediaResult) error {
	for _, filter := range []string{" cnt:Thailand q:A", " cnt:Thailand q:B", ""} {
		var response struct{ Recordings []voice }
		q := url.Values{"query": {`sp:"` + sci + `"` + filter}, "key": {m.token}, "per_page": {"50"}}
		if err := m.read(ctx, "xeno-canto", "https://xeno-canto.org/api/3/recordings", q, &response); err != nil {
			return err
		}
		if response.Recordings == nil {
			return errMedia
		}
		slices.SortStableFunc(response.Recordings, func(a, b voice) int { return a.rank() - b.rank() })
		seen := map[string]bool{}
		// Check metadata before selecting the first five usable files.
		// A known withdrawn/invalid recording is never retained on error.
		for _, rec := range response.Recordings {
			if _, ok := parseVoice(sci, rec); !ok {
				if id, err := strconv.ParseUint(rec.ID, 10, 64); err == nil && id > 0 {
					r.exclude("https://xeno-canto.org/" + rec.ID)
				}
			}
		}
		var failure error
		for _, rec := range response.Recordings {
			if seen[rec.ID] {
				continue
			}
			v, ok := parseVoice(sci, rec)
			if !ok || r.excluded[v.SourceURL] {
				continue
			}
			seen[rec.ID] = true
			item, err := m.save(ctx, sci, v, true, r.reused)
			if errors.Is(err, errLargeRecording) {
				continue
			}
			if err != nil {
				failure = err
				continue
			}
			r.Recordings = append(r.Recordings, item)
			if len(r.Recordings) == 5 {
				break
			}
		}
		if len(r.Recordings) > 0 || failure != nil {
			r.markChecked("xeno-canto")
			return failure
		}
	}
	r.markChecked("xeno-canto")
	return nil
}
