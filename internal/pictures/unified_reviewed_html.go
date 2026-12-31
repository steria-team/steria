package pictures

import (
	"bytes"
	"io"
	"strings"
	"unicode/utf8"

	html5 "golang.org/x/net/html"
)

// Page-level signals apply to the entire document, including a restricted
// subtree. A finite snippet allowance is not safely measurable here, so
// treat it as a denial. Ordinary robots and URL permissions remain mandatory.
func unifiedDirectiveDenied(raw string) bool {
	low := strings.ToLower(raw)
	if strings.Contains(low, "noai") || strings.Contains(low, "nosnippet") || strings.Contains(low, "noindex") {
		return true
	}
	low = strings.NewReplacer(",", " ", ";", " ", ":", " : ").Replace(low)
	fields := strings.Fields(low)
	sawMaxSnippet := 0
	for i, v := range fields {
		if v == "none" {
			return true
		}
		if v == "max-snippet" {
			sawMaxSnippet++
			if i+2 >= len(fields) || fields[i+1] != ":" || fields[i+2] != "-1" {
				return true
			}
		}
	}
	return strings.Count(low, "max-snippet") != sawMaxSnippet
}
func unifiedPaywallAllowed(raw string) bool {
	low := strings.ToLower(raw)
	for _, bad := range []string{`"isaccessibleforfree":false`, `"isaccessibleforfree": false`, "subscribe to continue reading", "sign in to continue reading", "подпишитесь, чтобы продолжить чтение"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	return true
}
func reviewedHTMLHost(host string) bool { return host == "ru.wikipedia.org" || host == "um.mos.ru" }
func htmlVoid(name string) bool {
	switch name {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}

// The HTML5 tokenizer deliberately discards duplicate attributes. That is
// correct for browser rendering, but unsafe for policy decisions (e.g.
// content="index" followed by content="nosnippet"). Validate the already
// delimited raw token against the parser's attribute set. This scanner
// only rejects non-canonical/duplicate attribute syntax; the official
// tokenizer and parser determine element boundaries and decoded values.
func reviewedRawTagsValid(raw []byte, token html5.Token) bool {
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
	if len(raw) < 3 || raw[0] != '<' || raw[len(raw)-1] != '>' {
		return false
	}
	i := 1
	if raw[i] == '/' {
		i++
	}
	start := i
	for i < len(raw) && !space(raw[i]) && raw[i] != '/' && raw[i] != '>' {
		i++
	}
	if start == i || !strings.EqualFold(string(raw[start:i]), token.Data) {
		return false
	}
	seen := map[string]bool{}
	for i < len(raw) {
		for i < len(raw) && space(raw[i]) {
			i++
		}
		if i == len(raw)-1 && raw[i] == '>' {
			break
		}
		if i == len(raw)-2 && raw[i] == '/' && raw[i+1] == '>' {
			break
		}
		if i >= len(raw)-1 {
			return false
		}
		start = i
		for i < len(raw) && !space(raw[i]) && raw[i] != '=' && raw[i] != '/' && raw[i] != '>' {
			if raw[i] == '"' || raw[i] == '\'' || raw[i] == '<' || raw[i] == '\x00' || raw[i] == '`' {
				return false
			}
			i++
		}
		if i == start {
			return false
		}
		name := strings.ToLower(string(raw[start:i]))
		if seen[name] {
			return false
		}
		seen[name] = true
		before := i
		for i < len(raw) && space(raw[i]) {
			i++
		}
		if i < len(raw) && raw[i] == '=' {
			i++
			for i < len(raw) && space(raw[i]) {
				i++
			}
			if i >= len(raw)-1 {
				return false
			}
			if q := raw[i]; q == '"' || q == '\'' {
				i++
				for i < len(raw) && raw[i] != q {
					i++
				}
				if i >= len(raw)-1 {
					return false
				}
				i++
				if !space(raw[i]) && raw[i] != '/' && raw[i] != '>' {
					return false
				}
			} else {
				begin := i
				for i < len(raw) && !space(raw[i]) && raw[i] != '>' {
					if raw[i] == '"' || raw[i] == '\'' || raw[i] == '<' || raw[i] == '=' || raw[i] == '`' || raw[i] == '\x00' {
						return false
					}
					i++
				}
				if begin == i {
					return false
				}
			}
		} else if i == before && i < len(raw) && raw[i] != '/' && raw[i] != '>' {
			return false
		}
	}
	if len(seen) != len(token.Attr) {
		return false
	}
	for _, a := range token.Attr {
		if !seen[strings.ToLower(a.Key)] {
			return false
		}
	}
	return true
}

// Remove every marked subtree *before* tree building. HTML5 foster parenting
// and implicit closing can otherwise reparent restricted text outside its
// annotated ancestor. Explicit, balanced subtree nesting is required;
// malformed or uncertain restrictions fail the whole page. No original
// restricted bytes are handed to parsers, windows, models or storage.
const reviewedGap = "STERIA_RESTRICTED_GAP_6b7304"

func reviewedHTML(page string) (string, *html5.Node, bool) {
	if len(page) > 1<<20 || !utf8.ValidString(page) || !unifiedPaywallAllowed(page) || strings.Contains(page, reviewedGap) {
		return "", nil, false
	}
	z := html5.NewTokenizer(strings.NewReader(page))
	z.SetMaxBuf(1 << 20)
	var kept bytes.Buffer
	stack := []string{}
	tokens := 0
	for {
		typ := z.Next()
		if typ == html5.ErrorToken {
			if z.Err() != io.EOF || len(stack) != 0 {
				return "", nil, false
			}
			break
		}
		tokens++
		if tokens > 60000 {
			return "", nil, false
		}
		raw := append([]byte(nil), z.Raw()...)
		if typ == html5.StartTagToken || typ == html5.SelfClosingTagToken || typ == html5.EndTagToken {
			t := z.Token()
			if !reviewedRawTagsValid(raw, t) {
				return "", nil, false
			}
			restricted := false
			attrs := map[string]bool{}
			for _, a := range t.Attr {
				key := strings.ToLower(a.Key)
				if attrs[key] {
					return "", nil, false
				}
				attrs[key] = true
				if key == "data-nosnippet" {
					restricted = true
				}
				if key == "noai" || key == "data-noai" || key == "nosnippet" || key == "data-noindex" || key == "noindex" {
					return "", nil, false
				}
				if t.Data == "meta" && unifiedDirectiveDenied(a.Val) {
					return "", nil, false
				}
			}
			if typ == html5.EndTagToken && len(t.Attr) > 0 {
				return "", nil, false
			}
			if len(stack) > 0 || restricted {
				if len(stack) == 0 && restricted {
					// Never join visible text across a removed interval. A
					// marker has no source content; evidence blocks
					// containing it are inadmissible.
					kept.WriteString(" " + reviewedGap + " ")
				}
				// A marked void element has no content. A self-closing
				// nonvoid HTML element is ambiguous; never assume it ended.
				switch typ {
				case html5.StartTagToken:
					if !htmlVoid(t.Data) {
						stack = append(stack, t.Data)
					}
				case html5.SelfClosingTagToken:
					if !htmlVoid(t.Data) {
						return "", nil, false
					}
				case html5.EndTagToken:
					if len(stack) == 0 || stack[len(stack)-1] != t.Data {
						return "", nil, false
					}
					stack = stack[:len(stack)-1]
				}
				if len(stack) > 64 {
					return "", nil, false
				}
				continue
			}
		}
		if len(stack) == 0 {
			kept.Write(raw)
		}
	}
	// Parse and re-render the sanitized bytes. Use only that tree for trust
	// decisions, never tokenize original strings a second time.
	root, e := html5.Parse(bytes.NewReader(kept.Bytes()))
	if e != nil {
		return "", nil, false
	}
	count := 0
	bad := false
	var check func(*html5.Node, int)
	check = func(n *html5.Node, depth int) {
		count++
		if depth > 128 || count > 60000 {
			bad = true
			return
		}
		if n.Type == html5.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "data-nosnippet" || n.Data == "meta" && unifiedDirectiveDenied(a.Val) {
					bad = true
					return
				}
			}
		}
		for ch := n.FirstChild; ch != nil && !bad; ch = ch.NextSibling {
			check(ch, depth+1)
		}
	}
	check(root, 0)
	if bad {
		return "", nil, false
	}
	kept.Reset()
	if html5.Render(&kept, root) != nil || kept.Len() > 2<<20 {
		return "", nil, false
	}
	safe := kept.String()
	// Preserve the existing fail-closed signals in any remaining content.
	if !unifiedPageAllowed(safe) {
		return "", nil, false
	}
	return safe, root, true
}
