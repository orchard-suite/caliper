// Package typescript works out the packages of a TypeScript or JavaScript
// repository and what each of its files imports. It is given the files and
// what they hold: it runs no git, no Node, and no type check.
package typescript

import (
	"regexp"
	"slices"
	"strings"
)

// imports answers what a source file imports, each name once, in the order
// the file first writes it: imports, exports from another file, import(),
// require(), import types, and reference paths. jsx says that a "<" where a
// value belongs starts an element, as it does in every kind of file but .ts.
//
// It reads the text as tokens and builds no tree. What makes that exact is
// knowing where code stops: in comments, strings, templates, regular
// expressions, and the text of a JSX element.
func imports(text string, jsx bool) []string {
	s := scanner{text: text, jsx: jsx, notElement: map[int]bool{}}
	if strings.HasPrefix(text, "#!") {
		s.line()
	}
	s.code(false)
	var once []string
	seen := map[string]bool{}
	for _, name := range s.found {
		if name != "" && !seen[name] {
			seen[name] = true
			once = append(once, name)
		}
	}
	return once
}

type scanner struct {
	text  string
	jsx   bool
	found []string
	// notElement holds each "<" that turned out to start no element, so none
	// is tried twice.
	notElement map[int]bool
	state
}

// state is all that moves as the text is read, so a wrong turn can be undone.
type state struct {
	at     int
	clause clause
	// value says the last token ended a value, so a "/" divides and a "<"
	// compares. Otherwise the first starts a regular expression and the
	// second an element.
	value bool
	// member says the last token was a dot, so a word is no keyword.
	member bool
	// control says the last token was a word such as if, whose parentheses
	// end no value.
	control bool
}

// peek is the byte some way ahead, or 0 past the end.
func (s *scanner) peek(ahead int) byte {
	if s.at+ahead < len(s.text) {
		return s.text[s.at+ahead]
	}
	return 0
}

// before is the set of words that a value follows.
var before = map[string]bool{
	"return": true, "typeof": true, "instanceof": true, "in": true, "of": true, "new": true, "delete": true,
	"void": true, "throw": true, "case": true, "do": true, "else": true, "yield": true, "await": true, "default": true,
}

// code reads code to the end of the text or, when it is nested in a template
// or an element, past the brace that closes it. It says whether it found
// that brace.
func (s *scanner) code(nested bool) bool {
	depth := 0
	var parens []bool // for each open one, whether it belongs to a control word
	for s.at < len(s.text) {
		c := s.text[s.at]
		switch {
		case c <= ' ':
			s.at++
			continue
		case c == '/' && (s.peek(1) == '/' || s.peek(1) == '*'):
			s.comment()
			continue
		case c == '"' || c == '\'':
			s.token(kindString, s.quoted(c))
			s.value = true
			continue
		case c == '`':
			s.template()
			s.value = true
			continue
		case wordByte(c):
			s.word()
			continue
		case c == '/' && !s.value && s.regex(), c == '<' && s.jsx && !s.value && s.element():
			s.token(kindOther, "")
			s.value = true
			continue
		}
		width, value := 1, false
		control := s.control
		switch c {
		case '{':
			depth++
		case '}':
			if depth == 0 && nested {
				s.at++
				return true
			}
			depth = max(0, depth-1)
			value = true
		case '(':
			parens = append(parens, control)
		case ')':
			value = true
			if n := len(parens); n > 0 {
				value = !parens[n-1]
				parens = parens[:n-1]
			}
		case ']':
			value = true
		case '!': // "a!" is still the value a
			value = s.value && s.peek(1) != '='
		case '+', '-': // "a++" is too
			if s.peek(1) == c {
				width, value = 2, s.value
			}
		case '.':
			if s.peek(1) == '.' && s.peek(2) == '.' {
				width = 3
			}
		}
		s.token(kindMark, s.text[s.at:s.at+width])
		s.value = value
		s.member = c == '.' && width == 1
		s.at += width
	}
	return false
}

// token hands one token to the clause being read.
func (s *scanner) token(k kind, text string) {
	if name, found := s.clause.see(k, text); found {
		s.found = append(s.found, name)
	}
	s.member, s.control = false, false
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$' || c == '#' || c == '\\' || c >= 0x80
}

// word reads a name, a keyword, or a number.
func (s *scanner) word() {
	from := s.at
	for s.at < len(s.text) && wordByte(s.text[s.at]) {
		s.at++
	}
	word := s.text[from:s.at]
	if s.member {
		s.token(kindOther, word)
		s.value = true
		return
	}
	if word[0] >= '0' && word[0] <= '9' && s.peek(0) == '.' {
		s.at++ // the point in a number is no member's dot
	}
	s.token(kindWord, word)
	s.value = !before[word]
	s.control = word == "if" || word == "while" || word == "for" || word == "with"
}

// line moves to the end of the line.
func (s *scanner) line() {
	if n := strings.IndexByte(s.text[s.at:], '\n'); n >= 0 {
		s.at += n
	} else {
		s.at = len(s.text)
	}
}

var referencePath = regexp.MustCompile(`^///\s*<reference\s+path\s*=\s*["']([^"']+)["']`)

func (s *scanner) comment() {
	from := s.at
	if s.peek(1) == '/' {
		s.line()
		if strings.HasPrefix(s.text[from:s.at], "///") {
			if m := referencePath.FindStringSubmatch(s.text[from:s.at]); m != nil {
				// It is a path from the file, with or without the dot.
				name := m[1]
				if name[0] != '.' && name[0] != '/' {
					name = "./" + name
				}
				s.found = append(s.found, name)
			}
		}
		return
	}
	if n := strings.Index(s.text[s.at+2:], "*/"); n >= 0 {
		s.at += n + 4
	} else {
		s.at = len(s.text)
	}
}

// quoted reads a string and answers what is in it. One that never closes
// ends with its line, and answers nothing.
func (s *scanner) quoted(quote byte) string {
	s.at++
	from := s.at
	for ; s.at < len(s.text); s.at++ {
		switch s.text[s.at] {
		case '\\':
			s.at++
		case '\n':
			return ""
		case quote:
			s.at++
			return s.text[from : s.at-1]
		}
	}
	s.at = len(s.text)
	return ""
}

// template reads a template. One with nothing to fill in is a string.
func (s *scanner) template() {
	s.at++
	from := s.at
	filled := false
	for s.at < len(s.text) {
		switch c := s.text[s.at]; {
		case c == '\\':
			s.at += 2
		case c == '$' && s.peek(1) == '{':
			filled = true
			s.at += 2
			s.nested()
		case c == '`':
			text := s.text[from:s.at]
			s.at++
			if filled {
				s.token(kindOther, "")
			} else {
				s.token(kindString, text)
			}
			return
		default:
			s.at++
		}
	}
	s.at = len(s.text)
}

// nested reads the code inside braces that sit in a template or an element,
// and leaves what surrounds them as it was.
func (s *scanner) nested() bool {
	around := s.state
	s.state = state{at: around.at}
	closed := s.code(true)
	around.at = s.at
	s.state = around
	return closed
}

// regex reads a regular expression, and nothing when the line ends first:
// then the "/" divides after all.
func (s *scanner) regex() bool {
	class := false
	for i := s.at + 1; i < len(s.text) && s.text[i] != '\n'; i++ {
		switch s.text[i] {
		case '\\':
			i++
		case '[':
			class = true
		case ']':
			class = false
		case '/':
			if !class {
				for i++; i < len(s.text) && wordByte(s.text[i]); i++ {
				}
				s.at = i
				return true
			}
		}
	}
	return false
}

// element reads a whole JSX element. Where the "<" starts something else,
// such as the types of an arrow function, no tag closes it: then nothing is
// read.
func (s *scanner) element() bool {
	if s.notElement[s.at] {
		return false
	}
	was, found := s.state, len(s.found)
	if s.tag() {
		at := s.at
		s.state = was
		s.at = at
		return true
	}
	s.state, s.found = was, s.found[:found]
	s.notElement[s.at] = true
	return false
}

func (s *scanner) tag() bool {
	s.at++
	name := s.tagName()
	s.space()
	if s.peek(0) == '<' && name != "" && !s.typeArguments() {
		return false
	}
	for open := true; open; {
		s.space()
		switch c := s.peek(0); {
		case c == '/':
			s.at++
			s.space()
			if s.peek(0) != '>' {
				return false
			}
			s.at++
			return name != ""
		case c == '>':
			s.at++
			open = false
		case name == "":
			return false
		case c == '{':
			s.at++
			if !s.nested() {
				return false
			}
		default:
			if s.tagName() == "" || !s.attribute() {
				return false
			}
		}
	}
	for s.at < len(s.text) {
		n := strings.IndexAny(s.text[s.at:], "{<")
		if n < 0 {
			return false
		}
		s.at += n
		if s.text[s.at] == '{' {
			s.at++
			if !s.nested() {
				return false
			}
			continue
		}
		start := s.at
		s.at++
		s.space()
		if s.peek(0) == '/' {
			s.at++
			closes := s.tagName()
			s.space()
			if closes != name || s.peek(0) != '>' {
				return false
			}
			s.at++
			return true
		}
		s.at = start
		if !s.tag() {
			return false
		}
	}
	return false
}

// attribute reads the value of an attribute, if it has one.
func (s *scanner) attribute() bool {
	s.space()
	if s.peek(0) != '=' {
		return true
	}
	s.at++
	s.space()
	switch c := s.peek(0); c {
	case '"', '\'': // it may span lines, and a backslash is only that
		n := strings.IndexByte(s.text[s.at+1:], c)
		s.at += n + 2
		return n >= 0
	case '{':
		s.at++
		return s.nested()
	case '<':
		return s.tag()
	}
	return false
}

// typeArguments reads the types a tag gives its component, as in
// <List<Item> items={items} />.
func (s *scanner) typeArguments() bool {
	depth := 0
	for s.at < len(s.text) {
		switch c := s.text[s.at]; {
		case c == '"' || c == '\'':
			s.quoted(c)
			continue
		case c == '<':
			depth++
		case c == '>' && s.text[s.at-1] != '=':
			depth--
		}
		s.at++
		if depth == 0 {
			return true
		}
	}
	return false
}

func (s *scanner) tagName() string {
	s.space()
	from := s.at
	for s.at < len(s.text) && (wordByte(s.text[s.at]) || strings.IndexByte("-.:", s.text[s.at]) >= 0) {
		s.at++
	}
	return s.text[from:s.at]
}

// space skips blanks and comments.
func (s *scanner) space() {
	for s.at < len(s.text) {
		switch c := s.text[s.at]; {
		case c <= ' ':
			s.at++
		case c == '/' && (s.peek(1) == '/' || s.peek(1) == '*'):
			s.comment()
		default:
			return
		}
	}
}

type kind int

const (
	kindOther  kind = iota // anything that ends a clause
	kindWord               // a name or a keyword
	kindString             // a string, by what is in it
	kindMark               // punctuation
)

// clause follows the tokens that lead to the name of what is imported. Its
// zero value waits for a word that starts one.
type clause struct {
	step step
	name string
}

type step int

const (
	idle     step = iota
	imported      // after import
	exported      // after export, and type
	listing       // among the names, before from
	listed        // after the brace that ends the names
	from          // after from
	call          // after import( or require(
	argument      // after the string in one
	required      // after require
)

// see takes the next token, and answers a name when the token completes one.
func (c *clause) see(k kind, text string) (string, bool) {
	was := *c
	*c = clause{}
	is := func(k2 kind, texts ...string) bool { return k == k2 && slices.Contains(texts, text) }
	switch was.step {
	case imported:
		switch {
		case k == kindString:
			return text, true
		case is(kindMark, "("):
			c.step = call
			return "", false
		case is(kindMark, "."): // import.meta
			return "", false
		case k == kindWord || is(kindMark, "{", "*"):
			c.step = listing
			return "", false
		}
	case exported:
		switch {
		case is(kindWord, "type"):
			c.step = exported
			return "", false
		case is(kindMark, "{", "*"):
			c.step = listing
			return "", false
		}
	case listing, from:
		switch {
		case k == kindString && was.step == from:
			return text, true
		case is(kindWord, "from"):
			c.step = from
			return "", false
		case is(kindMark, "}"):
			c.step = listed
			return "", false
		case k == kindWord || k == kindString || is(kindMark, "{", "*", ","):
			c.step = listing
			return "", false
		}
	case listed:
		if is(kindWord, "from") {
			c.step = from
			return "", false
		}
	case required:
		if is(kindMark, "(") {
			c.step = call
			return "", false
		}
	case call:
		if k == kindString {
			*c = clause{argument, text}
			return "", false
		}
	case argument:
		if is(kindMark, ")", ",") {
			return was.name, true
		}
	}
	if k == kindWord {
		switch text {
		case "import":
			c.step = imported
		case "export":
			c.step = exported
		case "require":
			c.step = required
		}
	}
	return "", false
}
