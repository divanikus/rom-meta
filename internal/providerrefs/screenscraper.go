package providerrefs

import "strings"

// ScreenScraperNonGameTitle reports a shared service bucket label.
func ScreenScraperNonGameTitle(title string) bool {
	title = strings.ToLower(strings.TrimSpace(title))
	return title == "#nongame" || strings.HasPrefix(title, "zzz(notgame):")
}
