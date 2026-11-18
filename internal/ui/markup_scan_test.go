package ui

import (
	"regexp"
	"strings"
)

var (
	sinkWords = []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "DOMParser", "new Tpl("}
	markupRE  = regexp.MustCompile(`<[A-Za-z/!]`)
	escRE     = regexp.MustCompile(`(^|[^A-Za-z0-9_$.])esc\(`)
)

func isIdent(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// scanMarkup counts, in one JS source, the violations of the escaping rules:
// sink words, untagged template literals holding markup, quoted strings
// holding markup, calls of esc(, and href="${ not wrapped in attrURL(.
func scanMarkup(src string) budget {
	var b budget
	s := &scanner{src: src, clean: []byte(src), b: &b}
	s.code(false)
	clean := string(s.clean) // the source with comments blanked
	for _, w := range sinkWords {
		b.sinks += strings.Count(clean, w)
	}
	b.esc = len(escRE.FindAllString(clean, -1))
	return b
}

type scanner struct {
	src   string
	clean []byte
	i     int
	b     *budget
}

// code scans JS code. When inExpr, it stops at the "}" closing a ${ and consumes it.
func (s *scanner) code(inExpr bool) {
	depth := 0
	for s.i < len(s.src) {
		c := s.src[s.i]
		switch {
		case c == '/' && s.i+1 < len(s.src) && s.src[s.i+1] == '/':
			for s.i < len(s.src) && s.src[s.i] != '\n' {
				s.clean[s.i] = ' '
				s.i++
			}
		case c == '/' && s.i+1 < len(s.src) && s.src[s.i+1] == '*':
			end := len(s.src)
			if k := strings.Index(s.src[s.i+2:], "*/"); k >= 0 {
				end = s.i + 2 + k + 2
			}
			for ; s.i < end; s.i++ {
				s.clean[s.i] = ' '
			}
		case c == '\'' || c == '"':
			s.quoted(c)
		case c == '`':
			s.template()
		case c == '{':
			depth++
			s.i++
		case c == '}':
			if inExpr && depth == 0 {
				s.i++
				return
			}
			depth--
			s.i++
		default:
			s.i++
		}
	}
}

func (s *scanner) quoted(q byte) {
	start := s.i + 1
	s.i++
	for s.i < len(s.src) && s.src[s.i] != q && s.src[s.i] != '\n' {
		if s.src[s.i] == '\\' {
			s.i++
		}
		s.i++
	}
	if s.i > len(s.src) {
		s.i = len(s.src)
	}
	if markupRE.MatchString(s.src[start:min(s.i, len(s.src))]) {
		s.b.quoted++
	}
	s.i++
}

func (s *scanner) template() {
	tagged := strings.HasSuffix(s.src[:s.i], "html") && (s.i == 4 || !isIdent(s.src[s.i-5]))
	s.i++
	var text strings.Builder
	for s.i < len(s.src) {
		c := s.src[s.i]
		if c == '\\' {
			s.i += 2
			continue
		}
		if c == '`' {
			s.i++
			break
		}
		if c == '$' && s.i+1 < len(s.src) && s.src[s.i+1] == '{' {
			s.i += 2
			if strings.HasSuffix(text.String(), `href="`) && !strings.HasPrefix(s.src[s.i:], "attrURL(") {
				s.b.href++
			}
			text.WriteString("${")
			s.code(true)
			continue
		}
		text.WriteByte(c)
		s.i++
	}
	t := text.String()
	if !tagged && markupRE.MatchString(t) {
		s.b.untagged++
	}
}
