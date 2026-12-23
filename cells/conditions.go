package cells

import (
	"bytes"
	"path"
	"regexp"
	"slices"
	"strings"
)

// condition is what one branch of the code decides by.
type condition struct {
	file, text string
	from, to   int // of the bytes it is written in
	at         Span
	then, past int // the first line of each way it goes, 0 where that is not known
}

var languages = map[string]string{
	".go": "go", ".py": "py", ".php": "php", ".cs": "cs", ".vue": "vue", ".svelte": "svelte",
	".js": "js", ".jsx": "js", ".mjs": "js", ".cjs": "js", ".ts": "js", ".tsx": "js", ".mts": "js", ".cts": "js",
}

var ownTest = regexp.MustCompile(`(_test\.go|\.(test|spec)\.\w+|\.d\.[cm]?ts)$`)

func Language(file string) string {
	if ownTest.MatchString(file) {
		return ""
	}
	return languages[path.Ext(file)]
}

func (c condition) always(body, way string) string {
	and, or := ") && false", ") || true"
	if Language(c.file) == "py" {
		and, or = ") and False", ") or True"
	}
	turned := "((" + body[c.from:c.to] + or + ")"
	if way == "false" {
		turned = "((" + body[c.from:c.to] + and + ")"
	}
	return body[:c.from] + " " + turned + " " + body[c.to:]
}

type scan struct {
	file, lang, body string
	bare             []byte // the body with its strings and comments blanked
	found            []condition
}

func conditions(file, body string) []condition {
	lang := Language(file)
	if lang == "" || generated.MatchString(body[:min(len(body), 1024)]) {
		return nil
	}
	s := &scan{file: file, lang: lang, body: body}
	switch lang {
	case "vue", "svelte":
		s.lang = "js"
		s.bare = scripts(body)
		s.template(lang)
	default:
		s.bare = blanked(lang, body)
	}
	s.read()

	lines := strings.Split(body, "\n")
	slices.SortFunc(s.found, func(a, b condition) int { return a.from - b.from })
	return slices.DeleteFunc(s.found, func(c condition) bool {
		if c.at.From > len(lines) {
			return true
		}
		return s.lang == "go" && onlyHandsOn(lines, c.at.From-1)
	})
}

func onlyHandsOn(code []string, i int) bool {
	var next []string
	for _, line := range code[i:min(i+4, len(code))] {
		if bare := strings.TrimSpace(line); bare != "" {
			next = append(next, bare)
		}
	}
	return len(next) > 2 && strings.HasPrefix(next[0], "if ") && handsOn.MatchString(next[0]) &&
		handsOn.MatchString(next[1]) && next[2] == "}"
}

func (s *scan) line(offset int) int { return 1 + strings.Count(s.body[:offset], "\n") }

func (s *scan) add(from, to, then, past int) {
	says := strings.Join(strings.Fields(s.body[from:to]), " ")
	switch says {
	case "", "true", "false", "True", "False", "TYPE_CHECKING", `__name__ == "__main__"`, `__name__ == '__main__'`:
		return
	}
	first := from + len(s.body[from:to]) - len(strings.TrimLeft(s.body[from:to], " \t\r\n"))
	last := from + len(strings.TrimRight(s.body[from:to], " \t\r\n"))
	c := condition{file: s.file, from: from, to: to, at: Span{s.line(first), s.line(last)}, text: says}
	if then > 0 {
		c.then = s.line(then)
	}
	if past > 0 {
		c.past = s.line(past)
	}
	s.found = append(s.found, c)
}

func inWord(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func space(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func (s *scan) at(i int) byte {
	if i < 0 || i >= len(s.bare) {
		return 0
	}
	return s.bare[i]
}

func (s *scan) word(i int) string {
	if i > 0 && (inWord(s.at(i-1)) || strings.IndexByte(`.#@\`, s.at(i-1)) >= 0) {
		return ""
	}
	end := i
	for inWord(s.at(end)) {
		end++
	}
	return string(s.bare[i:end])
}

func (s *scan) skip(i int) int {
	for space(s.at(i)) {
		i++
	}
	return i
}

func opens(c byte) bool  { return c == '(' || c == '[' || c == '{' }
func closes(c byte) bool { return c == ')' || c == ']' || c == '}' }

// until is the first place from i, outside any bracket opened after it, that stop takes,
// or -1 where the brackets around i close before.
func (s *scan) until(i int, stop func(i int) bool) int {
	depth := 0
	for ; i < len(s.bare); i++ {
		if depth == 0 && stop(i) {
			return i
		}
		switch {
		case opens(s.bare[i]):
			depth++
		case closes(s.bare[i]):
			if depth--; depth < 0 {
				return -1
			}
		}
	}
	return -1
}

func (s *scan) is(chars string) func(int) bool {
	return func(i int) bool { return strings.IndexByte(chars, s.bare[i]) >= 0 }
}

func (s *scan) closing(open int) int { return s.until(open+1, s.is(")]}")) }

func (s *scan) read() {
	for i := 0; i < len(s.bare); i++ {
		if s.bare[i] == '?' && s.lang != "go" && s.lang != "py" {
			s.choice(i)
			continue
		}
		word := s.word(i)
		if word == "" {
			continue
		}
		next := i + len(word)
		switch {
		case s.lang == "py" && (word == "if" || word == "elif"):
			s.python(i, next)
		case s.lang == "go" && word == "if":
			s.goIf(next)
		case s.lang == "go" && word == "switch":
			if open := s.until(next, s.is("{")); open > 0 && s.tagless(next, open) {
				s.cases(open)
			}
		case s.lang == "go" || s.lang == "py":
		case word == "if" || word == "elseif" && s.lang == "php":
			s.cIf(next)
		case word == "switch" && s.lang != "cs", word == "match" && s.lang == "php":
			s.ofTrue(word, next)
		}
		i = next - 1
	}
}

func (s *scan) ways(open int) (then, past int) {
	if open < 0 {
		return 0, 0
	}
	if s.at(open) != '{' {
		return open, 0
	}
	end := s.closing(open)
	if end < 0 {
		return 0, 0
	}
	past = s.skip(end + 1)
	if s.word(past) == "else" {
		if past = s.skip(past + len("else")); s.at(past) == '{' {
			past = s.skip(past + 1)
		}
	}
	return s.skip(open + 1), min(past, len(s.body)-1)
}

func (s *scan) cIf(i int) {
	open := s.skip(i)
	if s.at(open) != '(' {
		return
	}
	if end := s.closing(open); end > 0 {
		then, past := s.ways(s.skip(end + 1))
		s.add(open+1, end, then, past)
	}
}

func (s *scan) goIf(i int) {
	open := s.until(i, s.is("{"))
	if open < 0 || strings.Contains(string(s.bare[i:open]), "func(") {
		return
	}
	then, past := s.ways(open)
	s.add(s.afterInit(i, open), open, then, past)
}

func (s *scan) afterInit(i, end int) int {
	for {
		semi := s.until(i, s.is(";{"))
		if semi < 0 || semi >= end {
			return i
		}
		i = semi + 1
	}
}

func (s *scan) tagless(i, open int) bool {
	return strings.TrimSpace(string(s.bare[s.afterInit(i, open):open])) == ""
}

func (s *scan) ofTrue(word string, i int) {
	open := s.skip(i)
	if s.at(open) != '(' {
		return
	}
	end := s.closing(open)
	if end < 0 || strings.TrimSpace(string(s.bare[open+1:end])) != "true" {
		return
	}
	body := s.skip(end + 1)
	switch {
	case s.at(body) != '{':
	case word == "switch":
		s.cases(body)
	default:
		s.arms(body)
	}
}

func (s *scan) cases(open int) {
	for i := open + 1; i > 0; {
		i = s.until(i, func(i int) bool { return s.word(i) == "case" })
		if i < 0 {
			return
		}
		from := i + len("case")
		end := s.until(from, func(i int) bool {
			return s.bare[i] == ':' && s.at(i-1) != ':' && s.at(i+1) != ':'
		})
		if end < 0 {
			return
		}
		if comma := s.until(from, s.is(",")); comma < 0 || comma > end {
			s.add(from, end, s.skip(end+1), 0)
		}
		i = end + 1
	}
}

func (s *scan) arms(open int) {
	alone := true
	for i := open + 1; ; {
		end := s.until(i, s.is(","))
		if end < 0 {
			end = s.closing(open)
		}
		if end < 0 {
			return
		}
		arrow := s.until(i, func(i int) bool { return s.bare[i] == '=' && s.at(i+1) == '>' || i >= end })
		has := arrow > 0 && arrow < end
		if has && alone && s.word(s.skip(i)) != "default" {
			s.add(i, arrow, s.skip(arrow+2), 0)
		}
		alone = has
		if s.at(end) != ',' {
			return
		}
		i = end + 1
	}
}

var before = []string{"return", "throw", "yield", "echo", "print", "case", "else", "do", "default"}

func (s *scan) choice(i int) {
	if !space(s.at(i-1)) || !space(s.at(i+1)) {
		return
	}
	inner := 0
	colon := s.until(i+1, func(i int) bool {
		switch {
		case s.bare[i] == ';':
			return true
		case s.bare[i] == '?' && space(s.at(i-1)) && space(s.at(i+1)):
			inner++
		case s.bare[i] == ':' && s.at(i-1) != ':' && s.at(i+1) != ':':
			inner--
		}
		return inner < 0
	})
	if colon < 0 || s.bare[colon] == ';' {
		return
	}
	from := s.beginning(i)
	if !strings.Contains(string(s.bare[from:i]), " extends ") {
		s.add(from, i, s.skip(i+1), s.skip(colon+1))
	}
}

// beginning is where the expression that ends before i starts.
func (s *scan) beginning(i int) int {
	depth := 0
	for i--; i >= 0; i-- {
		c, prev, next := s.bare[i], s.at(i-1), s.at(i+1)
		switch {
		case depth == 0 && (opens(c) || c == '}'):
			return i + 1
		case closes(c):
			depth++
		case opens(c):
			depth--
		case depth > 0:
		case c == ',' || c == ';':
			return i + 1
		case c == '=' && next != '=' && strings.IndexByte("=!<>", prev) < 0:
			return i + 1
		case c == '>' && prev == '=' && s.at(i-2) != '<':
			return i + 1
		case c == ':' && prev != ':' && next != ':':
			return i + 1
		case c == '?' && prev != '?' && strings.IndexByte("?.-", next) < 0:
			return i + 1
		case inWord(c) && !inWord(prev):
			if word := s.word(i); slices.Contains(before, word) {
				return i + len(word)
			}
		}
	}
	return 0
}

func (s *scan) python(i, next int) {
	line := i - bytes.LastIndexByte(s.bare[:i], '\n') - 1
	colon := func(i int) bool { return s.bare[i] == ':' && s.at(i+1) != '=' }
	statement := strings.TrimSpace(string(s.bare[i-line:i])) == ""
	if statement {
		// A line that begins with an if inside brackets goes on with an expression.
		if end := s.until(next, func(i int) bool { return colon(i) || s.word(i) == "else" }); end > 0 && s.bare[end] == ':' {
			if !strings.Contains(string(s.bare[next:end]), "lambda") {
				then, past := s.blocks(end, line)
				s.add(next, end, then, past)
			}
			return
		}
	}
	depth := 0
	for end := next; end < len(s.bare); end++ {
		c := s.bare[end]
		switch word := s.word(end); {
		case opens(c):
			depth++
		case closes(c) && depth > 0:
			depth--
		case depth > 0:
		case closes(c), word == "else", word == "for", word == "async", word == "if", colon(end):
			if !strings.Contains(string(s.bare[next:end]), "lambda") {
				s.add(next, end, 0, 0)
			}
			return
		}
	}
}

func (s *scan) blocks(colon, column int) (then, past int) {
	then = s.skip(colon + 1)
	for i := colon; ; {
		end := bytes.IndexByte(s.bare[i:], '\n')
		if end < 0 {
			return then, 0
		}
		i += end + 1
		first := i
		for s.at(first) == ' ' || s.at(first) == '\t' {
			first++
		}
		if first >= len(s.bare) || s.at(first) == '\n' || s.at(first) == '\r' || first-i > column {
			continue
		}
		if s.word(first) == "else" {
			return then, s.skip(first + len("else:"))
		}
		return then, first
	}
}

var (
	script  = regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`)
	vueIf   = regexp.MustCompile(`\sv-(?:else-)?if="([^"]+)"`)
	svelteI = regexp.MustCompile(`\{(?:#if|:else if)\s`)
)

func scripts(body string) []byte {
	out := []byte(body)
	last := 0
	for _, m := range script.FindAllStringSubmatchIndex(body, -1) {
		blank(out[last:m[2]], ' ')
		copy(out[m[2]:m[3]], blanked("js", body[m[2]:m[3]]))
		last = m[3]
	}
	blank(out[last:], ' ')
	return out
}

func (s *scan) template(lang string) {
	inScript := func(i int) bool {
		return slices.ContainsFunc(script.FindAllStringIndex(s.body, -1), func(m []int) bool { return m[0] <= i && i < m[1] })
	}
	if lang == "vue" {
		for _, m := range vueIf.FindAllStringSubmatchIndex(s.body, -1) {
			if !inScript(m[0]) {
				s.add(m[2], m[3], 0, 0)
			}
		}
		return
	}
	of := &scan{lang: "js", body: s.body, bare: blanked("js", s.body)}
	for _, m := range svelteI.FindAllStringIndex(s.body, -1) {
		if end := of.closing(m[0]); end > 0 && !inScript(m[0]) {
			s.add(m[1], end, 0, 0)
		}
	}
}

func blank(out []byte, with byte) {
	for i, c := range out {
		if c != '\n' {
			out[i] = with
		}
	}
}

// inText stands for a character of a string: what is around it reads as a name.
const inText = 'S'

type blanking struct {
	lang, body string
	out        []byte
	depth      int
	templates  []int // the depth each ${ of a template string stands at
	code       bool  // past a <?php
}

// blanked is the code with its comments gone and its strings read as names, each byte in
// its place.
func blanked(lang, body string) []byte {
	b := &blanking{lang: lang, body: body, out: []byte(body), code: lang != "php"}
	for i := 0; i < len(body); {
		i += max(1, b.token(i))
	}
	return b.out
}

func upTo(s, end string) int {
	if i := strings.Index(s, end); i >= 0 {
		return i + len(end)
	}
	return len(s)
}

func lineEnd(s string) int {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return i
	}
	return len(s)
}

func (b *blanking) hide(i, n int, with byte) int {
	n = min(n, len(b.body)-i)
	blank(b.out[i:i+n], with)
	return n
}

func (b *blanking) token(i int) int {
	rest := b.body[i:]
	has := func(prefix string) bool { return strings.HasPrefix(rest, prefix) }
	if b.lang == "php" {
		switch {
		case !b.code:
			to := strings.Index(rest, "<?")
			if to < 0 {
				return b.hide(i, len(rest), ' ')
			}
			b.code = true
			n := b.hide(i, to+len(phpTag.FindString(rest[to:])), ' ')
			b.out[i+n-1] = ';'
			return n
		case has("?>"):
			b.code = false
			b.hide(i, 2, ' ')
			b.out[i] = ';'
			return 2
		case has("<<<"):
			if n := heredoc(rest); n > 0 {
				return b.hide(i, n, inText)
			}
		case has("#") && !has("#["), has("//"):
			line := rest[:lineEnd(rest)]
			if end := strings.Index(line, "?>"); end >= 0 {
				line = line[:end]
			}
			return b.hide(i, len(line), ' ')
		}
	}
	switch {
	case b.lang == "py" && has("#"):
		return b.hide(i, lineEnd(rest), ' ')
	case b.lang == "py" && (has(`"""`) || has("'''")):
		return b.hide(i, 3+upTo(rest[3:], rest[:3]), inText)
	case b.lang != "py" && has("//"):
		return b.hide(i, lineEnd(rest), ' ')
	case b.lang != "py" && has("/*"):
		return b.hide(i, 2+upTo(rest[2:], "*/"), ' ')
	case b.lang == "cs" && has(`"""`):
		quotes := len(rest) - len(strings.TrimLeft(rest, `"`))
		return b.hide(i, quotes+upTo(rest[quotes:], rest[:quotes]), inText)
	case b.lang == "cs" && (has(`$"`) || has(`$@"`) || has(`@$"`)):
		return b.hide(i, interpolated(rest), inText)
	case b.lang == "cs" && has(`@"`):
		return b.hide(i, verbatim(rest), inText)
	case b.lang == "go" && has("`"):
		return b.hide(i, 1+upTo(rest[1:], "`"), inText)
	case b.lang == "js" && has("`"):
		return b.template(i)
	case b.lang == "js" && has("{"):
		b.depth++
	case b.lang == "js" && has("}"):
		b.depth--
		if last := len(b.templates) - 1; last >= 0 && b.templates[last] == b.depth {
			b.templates = b.templates[:last]
			n := b.template(i)
			b.out[i] = ')'
			return n
		}
	case b.lang == "js" && has("/") && b.regexpAt(i):
		return b.hide(i, regexpEnd(rest), inText)
	case has(`"`) || has("'"):
		return b.hide(i, quoted(rest, b.lang == "php"), inText)
	}
	return 1
}

var phpTag = regexp.MustCompile(`^<\?(php\b|=)?`)

// template hides a template string from i, its opening quote or the end of a ${}, to its
// end or the next ${, whose code reads as an argument.
func (b *blanking) template(i int) int {
	for n := 1; i+n < len(b.body); n++ {
		switch {
		case b.body[i+n] == '\\':
			n++
		case b.body[i+n] == '`':
			return b.hide(i, n+1, inText)
		case strings.HasPrefix(b.body[i+n:], "${"):
			b.templates = append(b.templates, b.depth)
			b.depth++
			b.hide(i, n+2, inText)
			b.out[i+n+1] = '('
			return n + 2
		}
	}
	return b.hide(i, len(b.body)-i, inText)
}

func (b *blanking) regexpAt(i int) bool {
	before := strings.TrimRight(string(b.out[max(0, i-200):i]), " \t\r\n")
	if before == "" {
		return true
	}
	if strings.IndexByte("(,=:[!&|?{};+-*%~^<>", before[len(before)-1]) >= 0 {
		return true
	}
	for _, word := range []string{"return", "typeof", "case", "in", "of"} {
		if strings.HasSuffix(before, word) && (len(before) == len(word) || !inWord(before[len(before)-len(word)-1])) {
			return true
		}
	}
	return false
}

func regexpEnd(rest string) int {
	class := false
	for i := 1; i < lineEnd(rest); i++ {
		switch c := rest[i]; {
		case c == '\\':
			i++
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			return i + 1
		}
	}
	return 0
}

// A quote its line does not close is a character of the text around it, as in JSX.
func quoted(rest string, lines bool) int {
	for i := 1; i < len(rest); i++ {
		switch rest[i] {
		case '\\':
			i++
		case rest[0]:
			return i + 1
		case '\n':
			if !lines {
				return 1
			}
		}
	}
	return 1
}

func verbatim(rest string) int {
	for i := strings.IndexByte(rest, '"') + 1; i < len(rest); i++ {
		if rest[i] != '"' {
			continue
		}
		if i+1 < len(rest) && rest[i+1] == '"' {
			i++
			continue
		}
		return i + 1
	}
	return len(rest)
}

func interpolated(rest string) int {
	start := strings.IndexByte(rest, '"') + 1
	asIs := strings.Contains(rest[:start], "@")
	depth := 0
	for i := start; i < len(rest); i++ {
		doubled := i+1 < len(rest) && rest[i+1] == rest[i]
		switch c := rest[i]; {
		case depth > 0 && c == '"':
			i += quoted(rest[i:], false) - 1
		case c == '\\' && !asIs && depth == 0:
			i++
		case c == '{' && doubled && depth == 0, c == '}' && doubled && depth == 0, c == '"' && doubled && asIs:
			i++
		case c == '{':
			depth++
		case c == '}':
			depth--
		case c == '"', c == '\n' && !asIs && depth == 0:
			return i + 1
		}
	}
	return len(rest)
}

var heredocName = regexp.MustCompile(`^<<<[ \t]*(["']?)(\w+)["']?\r?\n`)

func heredoc(rest string) int {
	m := heredocName.FindStringSubmatchIndex(rest)
	if m == nil {
		return 0
	}
	end := regexp.MustCompile(`(?m)^[ \t]*` + rest[m[4]:m[5]] + `\b`).FindStringIndex(rest[m[1]:])
	if end == nil {
		return len(rest)
	}
	return m[1] + end[1]
}
