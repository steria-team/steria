package houses

import "regexp"

var prawdomPage = regexp.MustCompile(`^https://prawdom\.ru/dom\.php\?hm=[a-z0-9-]{1,60}_[0-9](?:[0-9.-]|%(?:2F|2C|20|[C-F][0-9A-F]|[AB]8)){0,40}$`)

// PrawdomPage tells if the link is the canonical address of one house page of
// prawdom.ru. The site has no other address for a house, so this is the one
// source whose link keeps a query. The owner approved it on 1 January 2027.
func PrawdomPage(raw string) bool { return prawdomPage.MatchString(raw) }
