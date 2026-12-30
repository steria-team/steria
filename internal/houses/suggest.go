package houses

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Suggestion completes what a person has typed so far. A street puts Query
// into the search field; a house is opened by passing Query to Find.
type Suggestion struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Query    string `json:"query"`
}

const (
	maxSuggestions = 6
	// Places left for named houses when enough streets match as well.
	namesAfterStreets = 2
	// A name shared by more houses than this is a description, such as
	// "Жилой дом", and does not help to find any of them.
	maxSameName = 5
	// A shorter beginning of "улица" or "набережная" fits half of the city.
	minTypePrefix = 3
	// Longer text is not an address, and every word of it costs a scan.
	maxQueryRunes = 100
)

// street groups the houses with the same address up to the number.
type street struct {
	words    []string
	kind     string
	title    string
	locality string
	label    string
	houses   []*entry
}

type namedHouse struct {
	entry *entry
	// words is the name in lower case, with a space before every word.
	words string
}

type suggester struct {
	streets  []*street
	streetOf map[*entry]*street
	names    []namedHouse
}

const houseMark = ", дом "

var labelPrefix = regexp.MustCompile(`^(?:[0-9]{6},\s*)?(?:г\.\s*)?Санкт-Петербург,\s*`)
var nameWords = regexp.MustCompile(`[а-яa-z0-9]+`)

func newSuggester(entries []*entry) suggester {
	result := suggester{streetOf: make(map[*entry]*street, len(entries))}
	groups := make(map[string]*street)
	sameName := make(map[string]int)
	for _, item := range entries {
		key := item.kind + " " + strings.Join(item.street, " ")
		group := groups[key]
		if group == nil {
			group = &street{words: item.street, kind: item.kind}
			groups[key] = group
			result.streets = append(result.streets, group)
		}
		group.houses = append(group.houses, item)
		result.streetOf[item] = group
		if group.label == "" {
			// The rest of the dataset runs the parts of an address together.
			if before, _, ok := strings.Cut(item.house.Address, houseMark); ok {
				group.setLabel(labelPrefix.ReplaceAllString(before, ""))
			}
		}
		sameName[strings.ToLower(item.house.Name)]++
	}
	result.streets = slices.DeleteFunc(result.streets, func(group *street) bool {
		return group.label == ""
	})
	for _, item := range entries {
		name := strings.ToLower(item.house.Name)
		if name == "" || sameName[name] > maxSameName || result.streetOf[item].label == "" {
			continue
		}
		if words := splitName(name); len(words) > 0 {
			result.names = append(result.names, namedHouse{item, " " + strings.Join(words, " ")})
		}
	}
	return result
}

func (group *street) setLabel(label string) {
	group.label = label
	group.title = label
	if at := strings.LastIndex(label, ", "); at >= 0 {
		group.locality, group.title = label[:at], label[at+2:]
	}
}

func splitName(text string) []string {
	return nameWords.FindAllString(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), -1)
}

// Suggest returns streets and houses that match the beginning of an address
// or of a house name, best first.
func (index *Index) Suggest(text string) []Suggestion {
	result := []Suggestion{}
	if utf8.RuneCountInString(text) > maxQueryRunes {
		return result
	}
	tokens := joinOrdinals(addressTokens(normalizeText(text)))
	if len(tokens) == 0 {
		return result
	}

	if words, number, ok := splitNumber(tokens); ok {
		if found := index.suggestHouses(words, number); len(found) > 0 {
			return found
		}
	}

	streets := index.matchStreets(tokens)
	if strings.HasSuffix(text, " ") || strings.HasSuffix(text, ",") {
		// The street is complete, so the house comes next.
		for _, group := range streets {
			if group.isNamed(tokens) {
				return index.suggestHouses(tokens, houseNumber{})
			}
		}
	}
	names := index.suggestNames(text)
	room := maxSuggestions - min(len(names), namesAfterStreets)
	for _, group := range streets[:min(len(streets), room)] {
		result = append(result, Suggestion{"street", group.title, group.locality, group.label + ", "})
	}
	return append(result, names[:min(len(names), maxSuggestions-len(result))]...)
}

// joinOrdinals turns "4", "я" into "4-я", also before the type of the street
// is typed. In "4", "а" the letter belongs to the house.
func joinOrdinals(tokens []string) []string {
	result := tokens[:0]
	for position, token := range tokens {
		switch token {
		case "я", "й", "ая", "ый", "ой", "ий":
			if last := len(result) - 1; last >= 0 && position+1 < len(tokens) && numeric(result[last]) && !isUnit(tokens[position+1]) {
				result[last] += "-" + token
				continue
			}
		}
		result = append(result, token)
	}
	return result
}

// matches tells whether every token begins a word of the street.
func (group *street) matches(tokens []string) bool {
	for _, token := range tokens {
		if group.kind != "" && (streetTypes[token] == group.kind ||
			utf8.RuneCountInString(token) >= minTypePrefix && strings.HasPrefix(group.kind, token)) {
			continue
		}
		token = streetWord(token)
		if !slices.ContainsFunc(group.words, func(word string) bool {
			// "1" must not match "10-я линия".
			return word == token || !digit(token[0]) && strings.HasPrefix(word, token)
		}) {
			return false
		}
	}
	return true
}

// isNamed tells whether the tokens hold every word of the street.
func (group *street) isNamed(tokens []string) bool {
	for _, word := range group.words {
		if !slices.ContainsFunc(tokens, func(token string) bool { return streetWord(token) == word }) {
			return false
		}
	}
	return true
}

// streetWord writes a word the way parse keeps it.
func streetWord(token string) string {
	if digit(token[0]) {
		return strings.TrimRight(token, "-аяыоий")
	}
	return token
}

func (index *Index) matchStreets(tokens []string) []*street {
	tokens = slices.DeleteFunc(slices.Clone(tokens), isFiller)
	if len(tokens) == 0 {
		return nil
	}
	var found []*street
	for _, group := range index.suggest.streets {
		if group.matches(tokens) {
			found = append(found, group)
		}
	}
	slices.SortStableFunc(found, func(a, b *street) int {
		return cmp.Or(
			cmp.Compare(len(a.words), len(b.words)),
			cmp.Compare(len(b.houses), len(a.houses)),
			cmp.Compare(a.label, b.label),
		)
	})
	return found
}

// isFiller finds the words that parse leaves out of the street.
func isFiller(token string) bool {
	switch token {
	case "г", "поселок", "пос", "п", "дом", "д":
		return true
	}
	return false
}

// houseNumber is the end of an address, of which any part may be unfinished.
type houseNumber struct {
	number, building, section, letter string
}

// splitNumber separates the house number from the words of the street.
func splitNumber(tokens []string) ([]string, houseNumber, bool) {
	for position := 1; position < len(tokens); position++ {
		if !numeric(tokens[position]) {
			continue
		}
		if number, ok := parseNumber(tokens[position:]); ok {
			return tokens[:position], number, true
		}
	}
	return nil, houseNumber{}, false
}

func parseNumber(tokens []string) (houseNumber, bool) {
	result := houseNumber{number: tokens[0]}
	target := &result.letter
	for position, token := range tokens[1:] {
		if position == len(tokens)-2 && utf8.RuneCountInString(token) > 1 && beginsUnit(token) {
			break
		}
		switch token {
		case "корпус", "корп", "к":
			target = &result.building
		case "строение", "стр", "с":
			target = &result.section
		case "литера", "литер", "лит":
			target = &result.letter
		default:
			if *target != "" || !numeric(token) && !singleLetter(token) {
				return houseNumber{}, false
			}
			*target = token
			target = &result.letter
		}
	}
	return result, true
}

// beginsUnit finds "корп" or "ли": the word has no value yet.
func beginsUnit(token string) bool {
	return slices.ContainsFunc([]string{"корпус", "строение", "литера"}, func(unit string) bool {
		return strings.HasPrefix(unit, token)
	})
}

func (query houseNumber) matches(actual address) bool {
	if query == (houseNumber{}) {
		return true
	}
	if query.building == "" && query.section == "" && query.letter == "" {
		return strings.HasPrefix(actual.number, query.number)
	}
	primary, _, _ := strings.Cut(actual.number, "/")
	number, letter := actual.number, query.letter
	if number == query.number+letter {
		letter = ""
	} else if number != query.number && primary != query.number {
		return false
	}
	return strings.HasPrefix(actual.building, query.building) &&
		strings.HasPrefix(actual.section, query.section) &&
		(letter == "" || actual.letter == letter)
}

func (index *Index) suggestHouses(words []string, number houseNumber) []Suggestion {
	type place struct {
		street                    *street
		number, building, section string
		letter                    string
	}
	streets := index.matchStreets(words)
	// An address is offered once, not once for every part of the building.
	best := make(map[place]*entry)
	for _, group := range streets {
		for _, item := range group.houses {
			if !number.matches(item.address) {
				continue
			}
			key := place{street: group, number: item.number, building: item.building, section: item.section}
			if number.letter != "" {
				key.letter = item.letter
			}
			if best[key] == nil || item.preferredTo(best[key]) {
				best[key] = item
			}
		}
	}
	found := make([]*entry, 0, len(best))
	for _, item := range best {
		found = append(found, item)
	}
	rank := make(map[*street]int, len(streets))
	for position, group := range streets {
		rank[group] = position
	}
	inexact := func(item *entry) int {
		primary, _, _ := strings.Cut(item.number, "/")
		if number.number == "" || item.number == number.number || primary == number.number {
			return 0
		}
		return 1
	}
	slices.SortFunc(found, func(a, b *entry) int {
		first, second := index.suggest.streetOf[a], index.suggest.streetOf[b]
		return cmp.Or(
			cmp.Compare(inexact(a), inexact(b)),
			cmp.Compare(rank[first], rank[second]),
			cmp.Compare(leadingNumber(a.number), leadingNumber(b.number)),
			cmp.Compare(a.number, b.number),
			cmp.Compare(leadingNumber(a.building), leadingNumber(b.building)),
			cmp.Compare(a.building, b.building),
			cmp.Compare(a.section, b.section),
			cmp.Compare(a.letter, b.letter),
			cmp.Compare(a.house.Address, b.house.Address),
		)
	})
	result := make([]Suggestion, 0, maxSuggestions)
	for _, item := range found[:min(len(found), maxSuggestions)] {
		group := index.suggest.streetOf[item]
		title := group.title + ", " + item.shortNumber(number.letter != "")
		result = append(result, Suggestion{"house", title, join(group.locality, item.house.Name), item.house.Address})
	}
	return result
}

func leadingNumber(text string) int {
	end := 0
	for end < len(text) && digit(text[end]) {
		end++
	}
	number, _ := strconv.Atoi(text[:end])
	return number
}

func (actual address) shortNumber(withLetter bool) string {
	text := actual.number
	if actual.building != "" {
		text += " к" + actual.building
	}
	if section, ok := strings.CutPrefix(actual.section, "соор"); ok {
		text += " соор. " + section
	} else if actual.section != "" {
		text += " стр. " + actual.section
	}
	if withLetter && actual.letter != "" {
		text += " лит. " + strings.ToUpper(actual.letter)
	}
	return text
}

func join(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " · ")
}

func (index *Index) suggestNames(text string) []Suggestion {
	words := splitName(text)
	if utf8.RuneCountInString(strings.Join(words, "")) < 3 {
		return nil
	}
	var found []namedHouse
	for _, item := range index.suggest.names {
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(item.words, " "+word) }) {
			found = append(found, item)
		}
	}
	missing := func(value *string) int {
		if value == nil {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(found, func(a, b namedHouse) int {
		return cmp.Or(
			// Known buildings have an architect in the dataset.
			cmp.Compare(missing(a.entry.house.Architect), missing(b.entry.house.Architect)),
			cmp.Compare(len(a.words), len(b.words)),
			cmp.Compare(a.entry.house.Address, b.entry.house.Address),
		)
	})
	result := make([]Suggestion, 0, maxSuggestions)
	for _, item := range found[:min(len(found), maxSuggestions)] {
		group := index.suggest.streetOf[item.entry]
		address := join(group.locality, group.title+", "+item.entry.shortNumber(false))
		result = append(result, Suggestion{"house", item.entry.house.Name, address, item.entry.house.Address})
	}
	return result
}
