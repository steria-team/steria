package pictures

import (
	"regexp"
	"strings"
)

// YEAR SEARCH, PROTECTED: see "Protected year search" in AGENTS.md.
//
// House numbers that the photo matcher's parser (mskHouseAt) does not know. An
// address that is not understood gets neither the query to Правдом and MoscowMap
// nor a comparison with their pages, so its year can never be found. This was
// the cause for Космодамианская набережная, 4/22 кВ on 1 January 2027.
//
//	4/22 кВ, 4/22, к. В, 4/22 корпус В   a letter instead of a number
//	6 к3 с1                              корпус and строение together
//	вл14, владение 14                    a plot, which is never house 14
//	51А/14, 4/2/5                        longer corner numbers
//	3 c7                                 a Latin letter typed for a Cyrillic one
//
// Every form stays exact: корпус В is not корпус Б, house 4/22 or 4/22 с8.
const researchPlot = "0вл" // begins with a digit, as every house number does

var (
	// Only a capital letter: "дом 5, корпус в центре" and "кв. 5" are no корпус В.
	researchLetterPart = regexp.MustCompile(`([0-9][а-яёА-ЯЁA-Z]?[ \t,]*)([Кк]орпус|[Кк]орп\.?|к|[Сс]троение|[Сс]тр\.?|с)([ \t.]*)[«"]?([А-ЯЁABCEHKMOPTX])($|[^\p{L}\p{N}])`)
	researchPlotWord   = regexp.MustCompile(`(^|[^\p{L}\p{N}])(?:[Вв]ладение|[Вв]лад\.|[Вв]л\.?)[ \t]*([0-9])`)
	researchLatinPart  = regexp.MustCompile(`([0-9][а-яёА-ЯЁA-Z]?[ \t,]+)c([0-9])`)
	researchLatinHouse = regexp.MustCompile(`([0-9])([ABEHMOPTX])($|[^\p{L}\p{N}])`)
	researchLongHouse  = regexp.MustCompile(`^[0-9]{1,4}[а-яё]?(?:/[0-9]{1,4}[а-яё]?){1,3}$`)
	researchPartStart  = regexp.MustCompile(`^(?:корпус|корп|к|строение|стр|с)[0-9]`)
	researchTwins      = strings.NewReplacer("A", "А", "B", "В", "C", "С", "E", "Е", "H", "Н", "K", "К", "M", "М", "O", "О", "P", "Р", "T", "Т", "X", "Х")
)

// researchPrintedNumber runs before the text is lowercased. A letter becomes
// "корпус0в", which the number parser reads as a part and researchHouseAt
// turns back into "в".
func researchPrintedNumber(raw string) string {
	raw = researchLatinPart.ReplaceAllString(raw, "${1}с${2}")
	raw = researchLatinHouse.ReplaceAllStringFunc(raw, researchTwins.Replace)
	raw = researchPlotWord.ReplaceAllString(raw, "${1}"+researchPlot+"${2}")
	var b strings.Builder
	last := 0
	for _, m := range researchLetterPart.FindAllStringSubmatchIndex(raw, -1) {
		kind, gap, next := strings.ToLower(raw[m[4]:m[5]]), raw[m[6]:m[7]], raw[m[10]:m[11]]
		// "дом 5 к В. Иванову", "дом 5, с А. Ивановым": a bare letter needs
		// the end of the address after it.
		if (kind == "к" || kind == "с") && gap != "" && !strings.Contains(gap, ".") && next != "" && next != "," && next != ")" {
			continue
		}
		word := "корпус0"
		if kind[:len("с")] == "с" {
			word = "строение0"
		}
		b.WriteString(raw[last:m[3]] + " " + word + researchTwins.Replace(raw[m[8]:m[9]]))
		last = m[9]
	}
	return b.String() + raw[last:]
}

func researchHouseAt(words []string) (house, kind, part string, consumed int) {
	if len(words) == 0 {
		return
	}
	first, plot := strings.CutPrefix(words[0], researchPlot)
	words = append([]string{first}, words[1:]...)
	long := !mskHouse.MatchString(first) && researchLongHouse.MatchString(first)
	if long {
		words[0] = "1"
	}
	house, kind, part, consumed = mskHouseAt(words)
	if consumed == 0 {
		return
	}
	if long {
		house = first
	}
	if plot {
		house = "вл" + house
	}
	part = strings.TrimPrefix(part, "0")
	if kind == "corpus" {
		rest := append([]string{"1"}, words[consumed:]...)
		if _, k, p, n := mskHouseAt(rest); k == "structure" && n > 1 {
			part, consumed = part+"+"+strings.TrimPrefix(p, "0"), consumed+n-1
		}
	}
	return
}
