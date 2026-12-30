package houses

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Two houses with one address and one name are the same house only when they
// are this close, in metres: some streets of different suburbs share a name.
const sameHouseMetres = 300

var (
	architectWords = regexp.MustCompile(`[\p{L}\d]+`)
	firstYear      = regexp.MustCompile(`\d{4}`)
	// Not names: a standard design and an unknown architect.
	notArchitect = regexp.MustCompile(`^(?i:тп($|\P{L})|не ?установлен|неизвест)`)
)

// sameArchitect joins the spellings that architectKey cannot, for the
// architects where there is no doubt.
var sameArchitect = map[string]string{
	"дж кваренги":      "кваренги д",
	"джакомо кваренги": "кваренги д",
	"руска л и":        "руска л",
	"росси к":          "росси к и",
	"герасимов е":      "герасимов е л",
	"андрей иванович штакеншнейдер": "штакеншнейдер а и",
	"архимандрит игнатий":           "игнатий",
}

// architectKey is equal for the spellings of one name, such as "Сюзор П. Ю."
// and "П.Ю. Сюзор". It is empty when the text does not name an architect.
func architectKey(name string) string {
	name = strings.TrimSpace(name)
	if notArchitect.MatchString(name) {
		return ""
	}
	var words, initials []string
	for _, word := range architectWords.FindAllString(strings.ReplaceAll(strings.ToLower(name), "ё", "е"), -1) {
		if utf8.RuneCountInString(word) > 1 {
			words = append(words, word)
		} else {
			// Their order matters: "А. В." and "В. А." are different people.
			initials = append(initials, word)
		}
	}
	if len(words) == 0 {
		return ""
	}
	slices.Sort(words)
	key := strings.Join(append(words, initials...), " ")
	return cmp.Or(sameArchitect[key], key)
}

func (index *Index) addArchitects(item *entry) {
	if item.house.Architect == nil {
		return
	}
	for _, name := range strings.FieldsFunc(*item.house.Architect, func(r rune) bool { return r == ',' || r == ';' }) {
		key := architectKey(name)
		if works := index.byArchitect[key]; key != "" && !slices.Contains(works, item) {
			index.byArchitect[key] = append(works, item)
		}
	}
}

// Works returns the houses of the architect, the oldest first and those without
// a year last. All letters of a house count as one, unless they have names of
// their own.
func (index *Index) Works(architect string) []House {
	found := map[string][]*entry{}
	for _, item := range index.byArchitect[architectKey(architect)] {
		key := item.key()
		same := slices.IndexFunc(found[key], item.sameWork)
		if same < 0 {
			found[key] = append(found[key], item)
		} else if item.showsMoreThan(found[key][same]) {
			found[key][same] = item
		}
	}
	works := []House{}
	for _, items := range found {
		for _, item := range items {
			works = append(works, item.house)
		}
	}
	slices.SortFunc(works, func(a, b House) int {
		return cmp.Or(cmp.Compare(a.begun(), b.begun()), cmp.Compare(a.Address, b.Address), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID(), b.ID()))
	})
	return works
}

func (item *entry) sameWork(other *entry) bool {
	if !strings.EqualFold(item.house.Name, other.house.Name) {
		return false
	}
	here, ok := item.point()
	there, both := other.point()
	return !ok || !both || here.distance(there) <= sameHouseMetres
}

func (item *entry) showsMoreThan(other *entry) bool {
	if (item.house.Photo == nil) != (other.house.Photo == nil) {
		return item.house.Photo != nil
	}
	return item.preferredTo(other)
}

// begun is the first year in the text about the construction.
func (house House) begun() string {
	if house.Years != nil {
		if year := firstYear.FindString(*house.Years); year != "" {
			return year
		}
	}
	return "9999"
}

// ArchitectID is the same for all spellings of a name.
func ArchitectID(name string) string {
	sum := sha256.Sum256([]byte(architectKey(name)))
	return hex.EncodeToString(sum[:8])
}
