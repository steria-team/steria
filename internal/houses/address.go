package houses

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type address struct {
	street   []string
	kind     string
	number   string
	building string
	section  string
	letter   string
}

var streetTypes = map[string]string{
	"улица": "улица", "ул": "улица",
	"проспект": "проспект", "просп": "проспект", "пр-т": "проспект", "пр-кт": "проспект", "пр": "проспект",
	"переулок": "переулок", "пер": "переулок",
	"набережная": "набережная", "наб": "набережная",
	"площадь": "площадь", "пл": "площадь",
	"шоссе": "шоссе", "ш": "шоссе",
	"бульвар": "бульвар", "бул": "бульвар", "б-р": "бульвар",
	"линия": "линия", "лин": "линия",
	"проезд": "проезд", "аллея": "аллея", "дорога": "дорога",
}

var normalize = strings.NewReplacer(
	"ё", "е", "–", "-", "—", "-", "\\", "/",
	" - ", "-", " / ", "/", "санкт петербург", "санкт-петербург",
	"васильевского острова", "во", "петроградской стороны", "пс",
)

var postalCode = regexp.MustCompile(`\b[0-9]{6}\b`)
var words = regexp.MustCompile(`(?:г\.\s*)?[а-яa-z]+(?:-[а-яa-z]+)*(?:-[0-9]+)?|[0-9]+-?(?:ая|ый|ой|ий|я|й)|[0-9]+(?:[а-я]?[-/,][0-9]+)*`)

func normalizeText(text string) string {
	text, _, _ = strings.Cut(text, ", (")
	text = strings.TrimPrefix(text, "RU")
	var separated strings.Builder
	separated.Grow(len(text))
	var previous rune
	for _, letter := range text {
		if previous >= 'а' && previous <= 'я' && letter >= 'А' && letter <= 'Я' {
			separated.WriteByte(' ')
		}
		separated.WriteRune(letter)
		previous = letter
	}
	return separated.String()
}

func addressTokens(text string) []string {
	text = normalize.Replace(strings.ToLower(text))
	raw := words.FindAllString(postalCode.ReplaceAllString(text, " "), -1)
	tokens := raw[:0]
	for position, token := range raw {
		if name, ok := strings.CutPrefix(token, "г."); ok {
			token = strings.TrimSpace(name)
		}
		last := len(tokens) - 1
		switch token {
		case "россия", "город", "санкт-петербург", "санктпетербург", "спб":
			continue
		case "с", "о":
			if last >= 0 && (tokens[last] == "п" && token == "с" || tokens[last] == "в" && token == "о") {
				tokens[last] += token
				continue
			}
		case "я", "й", "ая", "ый", "ой", "ий":
			if last >= 0 && numeric(tokens[last]) && position+1 < len(raw) && streetTypes[raw[position+1]] != "" {
				tokens[last] += "-" + token
				continue
			}
		}
		tokens = append(tokens, token)
	}
	return tokens
}

func parse(text string) (address, bool) {
	tokens := addressTokens(text)
	var result address
	for position, token := range tokens {
		switch token {
		case "г", "поселок", "пос", "п":
			continue
		case "дом", "д":
			return result.withHouse(tokens[position+1:])
		}
		if kind, ok := streetTypes[token]; ok {
			result.kind = kind
			continue
		}
		if numeric(token) {
			if position == len(tokens)-1 || isUnit(tokens[position+1]) || singleLetter(tokens[position+1]) {
				return result.withHouse(tokens[position:])
			}
		}
		if digit(token[0]) {
			token = strings.TrimRight(token, "-аяыоий")
		}
		result.street = append(result.street, token)
	}
	return address{}, false
}

func digit(value byte) bool {
	return value >= '0' && value <= '9'
}

func numeric(token string) bool {
	return digit(token[0]) && digit(token[len(token)-1])
}

func singleLetter(token string) bool {
	return !digit(token[0]) && utf8.RuneCountInString(token) == 1
}

func isUnit(token string) bool {
	switch token {
	case "корпус", "корп", "к", "строение", "стр", "с", "сооружение", "соор", "литера", "литер", "лит":
		return true
	}
	return false
}

func (result address) withHouse(tokens []string) (address, bool) {
	if len(result.street) == 0 || len(tokens) == 0 || !numeric(tokens[0]) {
		return address{}, false
	}
	slices.Sort(result.street)
	result.street = slices.Compact(result.street)
	result.number = tokens[0]
	tokens = tokens[1:]
	if len(tokens) > 0 && singleLetter(tokens[0]) && (len(tokens) == 1 || !isUnit(tokens[0])) {
		result.number += tokens[0]
		tokens = tokens[1:]
	}

	for len(tokens) >= 2 {
		key, value := tokens[0], tokens[1]
		tokens = tokens[2:]
		switch key {
		case "корпус", "корп", "к":
			if result.building != "" || !numeric(value) {
				return address{}, false
			}
			if len(tokens) == 1 && singleLetter(tokens[0]) {
				value += tokens[0]
				tokens = tokens[1:]
			}
			result.building = value
		case "строение", "стр", "с", "сооружение", "соор":
			if result.section != "" || !numeric(value) {
				return address{}, false
			}
			if key == "сооружение" || key == "соор" {
				value = "соор" + value
			}
			result.section = value
		case "литера", "литер", "лит":
			if result.letter != "" {
				return address{}, false
			}
			if len(tokens) > 0 && numeric(tokens[0]) {
				value += tokens[0]
				tokens = tokens[1:]
			}
			result.letter = value
		default:
			return address{}, false
		}
	}
	return result, len(tokens) == 0
}
