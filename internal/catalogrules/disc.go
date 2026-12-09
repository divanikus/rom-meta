package catalogrules

import (
	"regexp"
	"strings"
)

var explicitDisc = regexp.MustCompile(`(?i)^(?:disc|disk) ([0-9]+|[ivx]+|[a-z])(?: of ([0-9]+|[ivx]+|[a-z]))?$`)

// DiscQualifier recognizes a whole authority-name qualifier, never a sequel
// number, track number or a free-form title.
func DiscQualifier(value string) (token, total string, ok bool) {
	match := explicitDisc.FindStringSubmatch(strings.Join(strings.Fields(value), " "))
	if match == nil {
		return "", "", false
	}
	return strings.ToUpper(match[1]), strings.ToUpper(match[2]), true
}

// RomanDisc formats the small positive slot numbers used by optical catalogs.
func RomanDisc(n int) string {
	var out strings.Builder
	for i, value := range []int{10, 9, 5, 4, 1} {
		for n >= value {
			out.WriteString([]string{"X", "IX", "V", "IV", "I"}[i])
			n -= value
		}
	}
	return out.String()
}
