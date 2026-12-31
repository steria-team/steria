package citymap

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

const architectIndexMaxBytes = 2 << 20
const architectWorksLimit = 100

type architectIndex struct {
	Version        int                 `json:"version"`
	City           string              `json:"city"`
	ManifestSHA256 string              `json:"manifest_sha256"`
	Labels         map[string][]string `json:"labels"`
}
type ArchitectWorks struct {
	Works           []houses.House `json:"works"`
	IdentityStatus  string         `json:"identity_status"`
	BiographyStatus string         `json:"biography_status"`
	Attribution     string         `json:"attribution"`
	Truncated       bool           `json:"truncated,omitempty"`
}

func architectLabel(s string) string {
	if !safeMetroLabel(s, 600) {
		return ""
	}
	// Whitespace and case only; no abbreviation, transliteration, substring,
	// splitting a joint credit, or equivalence between alternate spellings.
	return searchKey(s)
}
func architectFact(f Fact) bool {
	return architectLabel(f.Value) != "" && publicSourceURL(f.Source.URL) &&
		(f.Confidence == "source_reported" && f.Verified != nil && !*f.Verified || f.IsVerified())
}
func architectManifestDigest(dir, city string) (string, error) {
	d, e := fileDigest(filepath.Join(dir, city+".pack", "manifest.json"))
	return d.SHA256, e
}

// BuildArchitectIndex is an offline companion to an existing validated pack:
// only known records are decoded and only explicit building-level credits
// collected. The resulting tiny index is bound to the exact pack manifest.
func BuildArchitectIndex(dir, city, output string) error {
	if !MetroCity(city) {
		return errors.New("unsupported architect city")
	}
	d, e := openDiskCity(dir, city)
	if e != nil {
		return e
	}
	defer d.close()
	sum, e := architectManifestDigest(dir, city)
	if e != nil {
		return e
	}
	idx := architectIndex{Version: 1, City: city, ManifestSHA256: sum, Labels: map[string][]string{}}
	var b [4]byte
	for i := 0; i < d.manifest.KnownCount; i++ {
		if _, e = d.known.ReadAt(b[:], int64(i)*4); e != nil {
			return e
		}
		f, ok := d.feature(int(binary.BigEndian.Uint32(b[:])))
		if !ok {
			return errors.New("invalid known feature")
		}
		fact := f.Properties.Reported["architect"]
		if !architectFact(fact) {
			continue
		}
		k := architectLabel(fact.Value)
		idx.Labels[k] = append(idx.Labels[k], f.ID)
	}
	for k, ids := range idx.Labels {
		sort.Strings(ids)
		idx.Labels[k] = ids
	}
	raw, e := json.MarshalIndent(idx, "", "  ")
	if e != nil {
		return e
	}
	if len(raw) > architectIndexMaxBytes {
		return errors.New("architect index too large")
	}
	// Output is a separate artifact and must not alter the pack manifest.
	return os.WriteFile(output, append(raw, '\n'), 0644)
}

func loadArchitectIndex(dir, city string, count int) (map[string][]string, error) {
	p := filepath.Join(dir, city+"-architects.json")
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, architectIndexMaxBytes+1))
	if e != nil {
		return nil, e
	}
	var idx architectIndex
	sum, e := architectManifestDigest(dir, city)
	if e != nil {
		return nil, e
	}
	if len(raw) > architectIndexMaxBytes || json.Unmarshal(raw, &idx) != nil || idx.Version != 1 || idx.City != city || idx.ManifestSHA256 != sum || idx.Labels == nil {
		return nil, errors.New("invalid architect index or snapshot")
	}
	n := 0
	for key, ids := range idx.Labels {
		if key == "" || architectLabel(key) != key || len(ids) == 0 || n+len(ids) > count {
			return nil, errors.New("invalid architect index label or count")
		}
		n += len(ids)
		for i, id := range ids {
			validPrefix := strings.HasPrefix(id, city+"-osm-")
			if city == NYCCityID {
				oid, ok := strings.CutPrefix(id, "nyc-oti-")
				validPrefix = ok && nycNumeric.MatchString(oid)
			}
			if !validPrefix || !validID.MatchString(id) || i > 0 && id <= ids[i-1] {
				return nil, errors.New("invalid architect feature ID")
			}
		}
	}
	return idx.Labels, nil
}

// ArchitectWorks lists same source-credit labels, not a resolved person.
// A credited partnership or namesake remains an unresolved label. No paid
// biography or inference, no site credits, and no cross-city identity merge.
func (m *Map) ArchitectWorks(city, name string) (ArchitectWorks, error) {
	out := ArchitectWorks{Works: []houses.House{}, IdentityStatus: "unresolved_source_label", BiographyStatus: "unavailable", Attribution: "source_reported_labels"}
	key := architectLabel(name)
	if m == nil || key == "" || city == "spb" || !m.CityAvailable(city) {
		return out, nil
	}
	var ids []string
	if d := m.metro[city]; d != nil {
		if d.architects == nil {
			return out, errors.New("architect index unavailable")
		}
		if d.slots != nil {
			select {
			case d.slots <- struct{}{}:
				defer func() { <-d.slots }()
			default:
				return out, ErrNearbyBusy
			}
		}
		ids = d.architects[key]
	} else if city == "samui" && m.research != nil {
		r := m.research
		r.mu.Lock()
		for k, rec := range r.db.Records {
			id, ok := strings.CutPrefix(k, "samui/")
			fact := rec.Info["architect"]
			if ok && architectFact(fact) && architectLabel(fact.Value) == key {
				ids = append(ids, id)
			}
		}
		r.mu.Unlock()
		sort.Strings(ids)
	}
	for _, id := range ids {
		if len(out.Works) >= architectWorksLimit {
			out.Truncated = true
			break
		}
		d, ok := m.Detail(city, id)
		if !ok {
			continue
		}
		h, ok := d.House.(houses.House)
		if !ok || h.Architect == nil || !architectFact(h.ResearchInfo["architect"]) || architectLabel(*h.Architect) != key || architectLabel(h.ResearchInfo["architect"].Value) != key {
			continue
		}
		out.Works = append(out.Works, h)
	}
	// Stable ordering without deriving a construction date from an ambiguous
	// source string. Unknown dates go last.
	sort.SliceStable(out.Works, func(i, j int) bool {
		a, b := out.Works[i], out.Works[j]
		if (a.Years == nil) != (b.Years == nil) {
			return b.Years == nil
		}
		if a.Years != nil && b.Years != nil && *a.Years != *b.Years {
			return *a.Years < *b.Years
		}
		return a.FeatureID < b.FeatureID
	})
	return out, nil
}

func architectIndexNotice(city string, err error) string {
	return fmt.Sprintf("%s architect index unavailable: %v", city, err)
}
