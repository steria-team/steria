package citymap

import (
	"regexp"
	"strings"
	"unicode"
)

// A footprint or POI label can be a unit designation, not the name of a
// public institution. Conservatively abstain on short Latin/alphanumeric
// labels rather than promote "Building A" to a hotel identity. The original
// OSM name, contour, category and address are never edited.
var unitLabel = regexp.MustCompile(`(?i)^(?:(?:building|bldg|block|unit|room|wing|annex|house|villa|bungalow|hotel|tower|section|phase|корпус|блок|секция|дом|номер|อาคาร|ตึก|ห้อง|บ้าน)[[:space:][:punct:]]+)?(?:[\p{L}]{1,2}[[:space:][:punct:]]*)?\p{N}{1,6}(?:[[:space:][:punct:]]*[\p{L}]{1,2})?$`)
var letterUnitLabel = regexp.MustCompile(`(?i)^(building|bldg|block|unit|room|wing|annex|house|villa|bungalow|hotel|tower|section|phase|корпус|блок|секция|дом|номер|อาคาร|ตึก|ห้อง|บ้าน)[[:space:][:punct:]]+[\p{L}]{1,2}$`)

func anonymousOSMName(raw string) bool {
	name := strings.TrimSpace(raw)
	if name == "" {
		return false
	}
	var letterCount, digitCount int
	latinOnly := true
	for _, r := range name {
		if unicode.IsLetter(r) {
			letterCount++
			if !unicode.Is(unicode.Latin, r) {
				latinOnly = false
			}
		} else if unicode.IsNumber(r) {
			digitCount++
		}
	}
	// A/B, single letters in any script, numeric-only and punctuation-only.
	// Two-letter Latin codes are ambiguous regardless of punctuation.
	if letterCount == 0 || letterCount == 1 && digitCount == 0 || latinOnly && letterCount <= 2 && digitCount == 0 {
		return true
	}
	return unitLabel.MatchString(name) || letterUnitLabel.MatchString(name)
}
func publicOSMName(raw string) bool { return strings.TrimSpace(raw) != "" && !anonymousOSMName(raw) }
func samuiSearchName(raw string) string {
	if anonymousOSMName(raw) {
		return ""
	}
	return strings.TrimSpace(raw)
}
func publicOSMAliases(values []string) []string {
	var aliases []string
	for _, a := range values {
		if publicOSMName(a) {
			aliases = append(aliases, a)
		}
	}
	return aliases
}
