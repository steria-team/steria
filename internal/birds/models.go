// Package birds serves a private, cached list of the birds of Thailand.
// Only the projected fields below cross the HTTP boundary.
package birds

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const home = "TH-84"

var thai = time.FixedZone("Asia/Bangkok", 7*3600)
var speciesID = regexp.MustCompile("^[a-z0-9]{2,20}$")
var placeID = regexp.MustCompile("^L[0-9]{1,14}$")

type Species struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	NameSource string  `json:"name_source"`
	Scientific string  `json:"scientific"`
	English    string  `json:"english"`
	Family     string  `json:"family"`
	Order      string  `json:"order"`
	Frequency  int     `json:"frequency"`
	LastSeen   string  `json:"last_seen"`
	Location   string  `json:"location"`
	HasAudio   bool    `json:"has_audio"`
	IconURL    string  `json:"icon_url"`
	Photos     []Media `json:"photos"`
	Recordings []Media `json:"recordings"`
}
type Observation struct {
	Code       string  `json:"code"`
	LocationID string  `json:"location_id"`
	Location   string  `json:"location"`
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	ObservedAt string  `json:"observed_at"`
	Count      int     `json:"count"`
	Notable    bool    `json:"notable"`
	Valid      bool    `json:"valid"`
}
type Hotspot struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Lat          float64 `json:"lat"`
	Lng          float64 `json:"lng"`
	Region       string  `json:"region"`
	SpeciesCount int     `json:"species_count"`
	LastSeen     string  `json:"last_seen"`
	DistanceKM   float64 `json:"distance_km"`
	TopSpecies   string  `json:"top_species"`
}
type Region struct {
	Code string `json:"code"`
	Name string `json:"name"`
}
type taxon struct {
	Code                   string  `json:"speciesCode"`
	Scientific             string  `json:"sciName"`
	English                string  `json:"comName"`
	Family                 string  `json:"familyComName"`
	ScientificFamily       string  `json:"familySciName"`
	Order                  string  `json:"order"`
	Sort                   float64 `json:"taxonOrder"`
	Russian, RussianFamily string
}
type correction struct{ Name, Family, Author, UpdatedAt string }

func russian(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) < 0 {
		return ""
	}
	return strings.TrimSpace(s)
}
func display(manual, ru, inaturalist, en, scientific string) (string, string) {
	for i, s := range []string{manual, russian(ru), russian(inaturalist), en, scientific} {
		if name := strings.TrimSpace(s); name != "" {
			return name, []string{"manual", "ebird", "inaturalist", "en", "scientific"}[i]
		}
	}
	return "", ""
}
func (s *Service) project(t taxon, m MediaResult, detail bool) Species {
	c := s.corrections[t.Code]
	name, source := display(c.Name, t.Russian, m.Russian, t.English, t.Scientific)
	family, _ := display(c.Family, t.RussianFamily, m.Family, t.Family, t.ScientificFamily)
	photos := m.Photos
	if !detail && len(photos) > 1 {
		photos = photos[:1]
	}
	item := Species{Code: t.Code, IconURL: s.iconURL(t), Name: name, NameSource: source, English: t.English, Scientific: t.Scientific, Family: family, Order: t.Order, Photos: s.media.Public(slices.Clone(photos)), HasAudio: s.media.AudioEnabled() && len(m.Recordings) > 0, Recordings: []Media{}}
	if detail && item.HasAudio {
		item.Recordings = s.media.Public(slices.Clone(m.Recordings))
		item.HasAudio = len(item.Recordings) > 0
	}
	return item
}
func thaiDate(value string) string {
	if t, err := time.ParseInLocation("2006-01-02 15:04", value, thai); err == nil {
		return t.Format(time.RFC3339)
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.In(thai).Format(time.RFC3339)
	}
	if _, err := time.Parse(time.DateOnly, value); err == nil {
		return value
	}
	return ""
}
func pointOK(lat, lng float64) bool { return lat >= 5 && lat <= 21 && lng >= 97 && lng <= 106 }
func distance(lat, lng, otherLat, otherLng float64) float64 {
	const rad = math.Pi / 180
	a, b := math.Sin((lat-otherLat)*rad/2), math.Sin((lng-otherLng)*rad/2)
	return 12742 * math.Asin(math.Sqrt(a*a+math.Cos(lat*rad)*math.Cos(otherLat*rad)*b*b))
}
func regionList() []Region {
	out := []Region{{"TH", "Таиланд"}}
	for code, name := range provinces {
		out = append(out, Region{code, name})
	}
	slices.SortFunc(out[1:], func(a, b Region) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// ISO 3166-2 subdivision codes used by eBird. Pattaya is part of Chon Buri.
var provinces = map[string]string{
	"TH-10": "Бангкок", "TH-11": "Самутпракан", "TH-12": "Нонтхабури", "TH-13": "Патхумтхани", "TH-14": "Аюттхая", "TH-15": "Ангтхонг", "TH-16": "Лопбури", "TH-17": "Сингбури", "TH-18": "Чайнат", "TH-19": "Сарабури",
	"TH-20": "Чонбури", "TH-21": "Районг", "TH-22": "Чантхабури", "TH-23": "Трат", "TH-24": "Чаченгсау", "TH-25": "Прачинбури", "TH-26": "Накхоннайок", "TH-27": "Сакэу",
	"TH-30": "Накхонратчасима", "TH-31": "Бурирам", "TH-32": "Сурин", "TH-33": "Сисакет", "TH-34": "Убонратчатхани", "TH-35": "Ясотхон", "TH-36": "Чайяпхум", "TH-37": "Амнатчарен", "TH-38": "Бынгкан", "TH-39": "Нонгбуалампху",
	"TH-40": "Кхонкэн", "TH-41": "Удонтхани", "TH-42": "Лей", "TH-43": "Нонгкхай", "TH-44": "Махасаракхам", "TH-45": "Ройет", "TH-46": "Каласин", "TH-47": "Саконнакхон", "TH-48": "Накхонпханом", "TH-49": "Мукдахан",
	"TH-50": "Чиангмай", "TH-51": "Лампхун", "TH-52": "Лампанг", "TH-53": "Уттарадит", "TH-54": "Пхрэ", "TH-55": "Нан", "TH-56": "Пхаяу", "TH-57": "Чианграй", "TH-58": "Мэхонгсон",
	"TH-60": "Накхонсаван", "TH-61": "Утхайтхани", "TH-62": "Кампхэнгпхет", "TH-63": "Так", "TH-64": "Сукхотхай", "TH-65": "Пхитсанулок", "TH-66": "Пхичит", "TH-67": "Пхетчабун",
	"TH-70": "Ратбури", "TH-71": "Канчанабури", "TH-72": "Супханбури", "TH-73": "Накхонпатхом", "TH-74": "Самутсакхон", "TH-75": "Самутсонгкхрам", "TH-76": "Пхетбури", "TH-77": "Прачуапкхирикхан",
	"TH-80": "Накхонситхаммарат", "TH-81": "Краби", "TH-82": "Пхангнга", "TH-83": "Пхукет", "TH-84": "Сураттани", "TH-85": "Ранонг", "TH-86": "Чумпхон",
	"TH-90": "Сонгкхла", "TH-91": "Сатун", "TH-92": "Транг", "TH-93": "Пхаттхалунг", "TH-94": "Паттани", "TH-95": "Яла", "TH-96": "Наратхиват",
}
