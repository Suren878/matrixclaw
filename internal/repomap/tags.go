package repomap

import (
	"bytes"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// definition is one definition of a file: its name, the line it starts on and
// the text the map shows for it.
type definition struct {
	name   string
	line   int
	indent int
	text   string
}

func newDefinition(name string, line int, text string) definition {
	return definition{name: name, line: line, indent: len(text) - len(strings.TrimLeft(text, " \t")), text: text}
}

// fileTags is what a file defines, in line order, and how often it names each
// identifier other than its own definitions.
type fileTags struct {
	defs []definition
	refs map[string]int
}

// maxFileBytes is the largest file read; lexing, slower than parsing Go, stops
// at maxLexedBytes.
const (
	maxFileBytes  = 1 << 20
	maxLexedBytes = 256 << 10
	// maxAverageLine marks minified or generated text.
	maxAverageLine = 300
)

// keyword flags: kwTop defines only at module scope, kwBody only when a body
// (`{` or `:`) follows the name, kwAlias only when `=` or `<` does.
const (
	kwAny = iota
	kwTop
	kwBody
	kwAlias
)

// scope is what a `{` opens: a namespace or a type holds definitions, any
// other block (a function body, an object literal) holds none.
type scope uint8

const (
	scopeBlock scope = iota
	scopeNamespace
	scopeType
)

// language says how definitions show in a lexer's tokens: a name right after
// one of keywords; with declarators a name followed by `(` after a type on the
// same line (C, C++, Java, C#); with methods a name opening its line inside a
// class and followed by `(` (JavaScript, TypeScript). Definitions count only
// in scopes that hold them: the braces containers open, or Python's
// indentation. Files reference only definitions of their own family.
type language struct {
	family      string
	lexer       string
	extensions  string
	keywords    map[string]int
	containers  map[string]scope
	declarators bool
	methods     bool

	chroma chroma.Lexer
}

var (
	jsKeywords = map[string]int{
		"function": kwAny, "class": kwAny, "interface": kwAny, "type": kwAlias, "enum": kwAny, "namespace": kwAny,
		"const": kwTop, "let": kwTop, "var": kwTop,
	}
	jsContainers = map[string]scope{"class": scopeType, "interface": scopeType, "enum": scopeType, "namespace": scopeNamespace, "module": scopeNamespace, "global": scopeNamespace}
	cKeywords    = map[string]int{"struct": kwBody, "union": kwBody, "enum": kwBody, "class": kwBody}
	cContainers  = map[string]scope{"namespace": scopeNamespace, "extern": scopeNamespace, "class": scopeType, "struct": scopeType, "union": scopeType}
	jvmTypes     = map[string]scope{"class": scopeType, "interface": scopeType, "enum": scopeType, "record": scopeType, "object": scopeType, "trait": scopeType}
)

// languages maps file extensions to the lexed languages; Go files are parsed
// instead.
var languages = byExtension(
	language{family: "python", lexer: "python", extensions: ".py .pyi", keywords: map[string]int{"def": kwAny, "class": kwAny}},
	language{family: "js", lexer: "javascript", extensions: ".js .jsx .mjs .cjs", keywords: jsKeywords, containers: jsContainers, methods: true},
	language{family: "js", lexer: "typescript", extensions: ".ts .mts .cts", keywords: jsKeywords, containers: jsContainers, methods: true},
	language{family: "js", lexer: "tsx", extensions: ".tsx", keywords: jsKeywords, containers: jsContainers, methods: true},
	language{family: "rust", lexer: "rust", extensions: ".rs", keywords: map[string]int{
		"fn": kwAny, "struct": kwAny, "enum": kwAny, "trait": kwAny, "type": kwAny,
		"union": kwAny, "mod": kwAny, "const": kwAny, "static": kwAny,
	}, containers: map[string]scope{"mod": scopeNamespace, "impl": scopeType, "trait": scopeType}},
	language{family: "jvm", lexer: "java", extensions: ".java", declarators: true, containers: jvmTypes,
		keywords: map[string]int{"class": kwAny, "interface": kwAny, "enum": kwAny, "record": kwAny}},
	language{family: "jvm", lexer: "kotlin", extensions: ".kt .kts", containers: jvmTypes,
		keywords: map[string]int{"fun": kwAny, "class": kwAny, "interface": kwAny, "object": kwAny, "typealias": kwAny}},
	language{family: "jvm", lexer: "scala", extensions: ".scala", containers: map[string]scope{"class": scopeType, "object": scopeType, "trait": scopeType, "package": scopeNamespace},
		keywords: map[string]int{"def": kwAny, "class": kwAny, "object": kwAny, "trait": kwAny, "type": kwAny}},
	language{family: "c#", lexer: "c#", extensions: ".cs", declarators: true,
		containers: map[string]scope{"namespace": scopeNamespace, "class": scopeType, "interface": scopeType, "struct": scopeType, "record": scopeType, "enum": scopeType},
		keywords:   map[string]int{"class": kwAny, "interface": kwAny, "struct": kwAny, "enum": kwAny, "record": kwAny}},
	language{family: "c", lexer: "c", extensions: ".c .h", declarators: true, keywords: cKeywords, containers: cContainers},
	language{family: "c", lexer: "c++", extensions: ".cc .cpp .cxx .hh .hpp .hxx", declarators: true, keywords: cKeywords, containers: cContainers},
	language{family: "swift", lexer: "swift", extensions: ".swift",
		containers: map[string]scope{"class": scopeType, "struct": scopeType, "enum": scopeType, "protocol": scopeType, "extension": scopeType, "actor": scopeType},
		keywords:   map[string]int{"func": kwAny, "class": kwAny, "struct": kwAny, "enum": kwAny, "protocol": kwAny, "typealias": kwAny}},
	language{family: "ruby", lexer: "ruby", extensions: ".rb", keywords: map[string]int{"def": kwAny, "class": kwAny, "module": kwAny}},
	language{family: "php", lexer: "php", extensions: ".php",
		containers: map[string]scope{"namespace": scopeNamespace, "class": scopeType, "interface": scopeType, "trait": scopeType, "enum": scopeType},
		keywords:   map[string]int{"function": kwAny, "class": kwAny, "interface": kwAny, "trait": kwAny, "enum": kwAny}},
)

func byExtension(specs ...language) map[string]*language {
	byExt := map[string]*language{}
	for _, spec := range specs {
		l := spec
		l.chroma = lexers.Get(l.lexer)
		for ext := range strings.FieldsSeq(l.extensions) {
			byExt[ext] = &l
		}
	}
	return byExt
}

// family is the language family of a file, or empty for files the map does
// not read.
func family(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if ext == ".go" {
		return "go"
	}
	if l := languages[ext]; l != nil {
		return l.family
	}
	return ""
}

// Supported reports whether the map reads a file, by its slash path: one in a
// known language, not vendored, a test fixture or minified.
func Supported(rel string) bool {
	return family(rel) != "" && !skippedPath(rel)
}

// skippedDirs are path elements whose files are vendored or fixtures, not the
// project's own code, even when git tracks them.
var skippedDirs = map[string]bool{"vendor": true, "node_modules": true, "third_party": true, "testdata": true}

func skippedPath(rel string) bool {
	for element := range strings.SplitSeq(rel, "/") {
		if skippedDirs[element] {
			return true
		}
	}
	return strings.HasSuffix(rel, ".min.js")
}

// extract reads the tags of one file's content; binary, minified and
// generated files give none.
func extract(rel string, src []byte) fileTags {
	if bytes.IndexByte(src[:min(len(src), 8<<10)], 0) >= 0 {
		return fileTags{}
	}
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	if lines := bytes.Count(src, []byte("\n")) + 1; len(src)/lines > maxAverageLine {
		return fileTags{}
	}
	ext := strings.ToLower(path.Ext(rel))
	if ext == ".go" {
		return goTags(src)
	}
	if l := languages[ext]; l != nil && len(src) <= maxLexedBytes {
		return l.tags(string(src))
	}
	return fileTags{}
}

// lexeme is a token that is neither space nor comment, with its position.
type lexeme struct {
	kind  chroma.TokenType
	value string
	line  int
	// first is true for the first lexeme of its line; open when the scopes
	// around it hold definitions, top when it is at module scope.
	first, open, top bool
}

func (l *language) tags(src string) fileTags {
	iterator, err := l.chroma.Tokenise(nil, src)
	if err != nil {
		return fileTags{}
	}
	var lexemes []lexeme
	line, first := 1, true
	joins := false
	for token := iterator(); token != chroma.EOF; token = iterator() {
		// The JavaScript lexer splits DEFAULT_ROOT into DEFAULT and _ROOT.
		whole := nameToken(token.Type) && identifier(token.Value)
		if whole && joins && strings.HasPrefix(token.Value, "_") {
			lexemes[len(lexemes)-1].value += token.Value
			continue
		}
		joins = whole
		if !token.Type.InCategory(chroma.Comment) && !token.Type.InCategory(chroma.Text) {
			for _, piece := range pieces(token) {
				lexemes = append(lexemes, lexeme{kind: piece.Type, value: piece.Value, line: line, first: first})
				first = false
			}
		}
		if n := strings.Count(token.Value, "\n"); n > 0 {
			line += n
			first = true
		}
	}
	lines := strings.Split(src, "\n")
	if l.family == "python" {
		indentScopes(lexemes, lines)
	} else {
		l.braceScopes(lexemes)
	}
	tags := fileTags{refs: map[string]int{}}
	for i, lex := range lexemes {
		switch {
		case !nameToken(lex.kind):
		case l.defines(lexemes, i, lines[lex.line-1]):
			tags.defs = append(tags.defs, newDefinition(lex.value, lex.line, strings.TrimRight(lines[lex.line-1], " \t")))
		default:
			tags.refs[lex.value]++
		}
	}
	return tags
}

// pieces is a token without surrounding space; a name token holding more than
// an identifier (`os.path`, `@decorator`, `App() {` from the TypeScript lexer)
// is split into its identifiers and single punctuation characters.
func pieces(token chroma.Token) []chroma.Token {
	value := strings.TrimSpace(token.Value)
	if value == "" {
		return nil
	}
	if !nameToken(token.Type) || identifier(value) {
		return []chroma.Token{{Type: token.Type, Value: value}}
	}
	var split []chroma.Token
	for value != "" {
		end := strings.IndexFunc(value, notIdentRune)
		if end < 0 {
			end = len(value)
		}
		if end > 0 {
			if identifier(value[:end]) {
				split = append(split, chroma.Token{Type: token.Type, Value: value[:end]})
			}
		} else {
			_, end = utf8.DecodeRuneInString(value)
			if r := value[:end]; strings.TrimSpace(r) != "" {
				split = append(split, chroma.Token{Type: chroma.Punctuation, Value: r})
			}
		}
		value = value[end:]
	}
	return split
}

// braceScopes marks the lexemes inside the braces a container keyword opens
// (a class, a namespace) and outside any other block.
func (l *language) braceScopes(lexemes []lexeme) {
	var stack []scope
	open, top := true, true
	head, pending := scopeBlock, false
	for i := range lexemes {
		lex := &lexemes[i]
		lex.open, lex.top = open, top
		switch {
		case lex.kind == chroma.Punctuation && lex.value == "{":
			kind := scopeBlock
			if pending {
				kind = head
			}
			stack, pending = append(stack, kind), false
		case lex.kind == chroma.Punctuation && lex.value == "}":
			stack, pending = stack[:max(0, len(stack)-1)], false
		case lex.kind == chroma.Punctuation && lex.value == ";":
			pending = false
		case lex.kind.InCategory(chroma.Keyword) && l.containers[lex.value] != scopeBlock:
			head, pending = l.containers[lex.value], true
			continue
		default:
			continue
		}
		open, top = true, true
		for _, kind := range stack {
			open, top = open && kind != scopeBlock, top && kind == scopeNamespace
		}
	}
}

// indentScopes marks Python lexemes by the def and class lines above them:
// open while only classes enclose them, top at module scope outside brackets.
func indentScopes(lexemes []lexeme, lines []string) {
	type block struct {
		indent int
		class  bool
	}
	var blocks []block
	open, module, depth := true, true, 0
	for i := range lexemes {
		lex := &lexemes[i]
		if lex.first && depth == 0 {
			text := lines[lex.line-1]
			indent := len(text) - len(strings.TrimLeft(text, " \t"))
			for len(blocks) > 0 && blocks[len(blocks)-1].indent >= indent {
				blocks = blocks[:len(blocks)-1]
			}
			open, module = true, len(blocks) == 0
			for _, b := range blocks {
				open = open && b.class
			}
			opener := lex.value
			if opener == "async" && i+1 < len(lexemes) {
				opener = lexemes[i+1].value
			}
			if lex.kind.InCategory(chroma.Keyword) && (opener == "def" || opener == "class") {
				blocks = append(blocks, block{indent: indent, class: opener == "class"})
			}
		}
		lex.open, lex.top = open, module && depth == 0
		if lex.kind == chroma.Punctuation || lex.kind == chroma.Operator {
			switch lex.value {
			case "(", "[", "{":
				depth++
			case ")", "]", "}":
				depth = max(0, depth-1)
			}
		}
	}
}

// defines reports whether the name lexeme at i is a definition on its line.
func (l *language) defines(lexemes []lexeme, i int, text string) bool {
	lex := lexemes[i]
	if !lex.open {
		return false
	}
	var prev, next *lexeme
	if i > 0 && !lex.first {
		prev = &lexemes[i-1]
	}
	if i+1 < len(lexemes) && lexemes[i+1].line == lex.line {
		next = &lexemes[i+1]
	}
	if prev != nil && prev.kind.InCategory(chroma.Keyword) {
		if flag, ok := l.keywords[prev.value]; ok {
			switch flag {
			case kwTop:
				return lex.top
			case kwBody:
				return next == nil || next.value == "{" || next.value == ":"
			case kwAlias:
				return next != nil && (next.value == "=" || next.value == "<")
			}
			return true
		}
	}
	switch {
	case next == nil:
		return false
	case prev != nil && prev.value == "!" && i > 1 && lexemes[i-2].value == "macro_rules":
		return true
	case l.family == "python":
		return lex.first && lex.top && (next.value == "=" || next.value == ":")
	case l.methods && !lex.top && (next.value == "(" || next.value == "<"):
		for j := i - 1; j >= 0 && lexemes[j].line == lex.line && !statementEnd(lexemes[j]); j-- {
			if !modifiers[lexemes[j].value] && lexemes[j].value != "#" && lexemes[j].value != "*" {
				return false
			}
		}
		return lex.value != "constructor"
	case next.value != "(":
		return false
	case l.declarators && prev != nil:
		indented := text != "" && (text[0] == ' ' || text[0] == '\t')
		scoped := prev.value == "::" || prev.value == ":" && i > 1 && lexemes[i-2].value == ":"
		return typeLike(*prev) || scoped && !indented
	}
	return false
}

// statementEnd reports whether a lexeme ends what comes before the next
// member on its line: a brace or a semicolon.
func statementEnd(lex lexeme) bool {
	return lex.kind == chroma.Punctuation && (lex.value == "{" || lex.value == "}" || lex.value == ";")
}

// modifiers may come before a declared name.
var modifiers = map[string]bool{
	"public": true, "private": true, "protected": true, "internal": true, "static": true, "final": true,
	"abstract": true, "virtual": true, "override": true, "inline": true, "extern": true, "async": true,
	"get": true, "set": true, "readonly": true, "export": true, "default": true, "synchronized": true,
}

// typeLike reports whether a lexeme can end the type before a declared name.
func typeLike(lex lexeme) bool {
	switch {
	case lex.kind == chroma.KeywordType, nameToken(lex.kind):
		return true
	case lex.kind.InCategory(chroma.Keyword):
		return modifiers[lex.value]
	}
	return lex.value == "*" || lex.value == "&" || lex.value == ">" || lex.value == "]"
}

func nameToken(kind chroma.TokenType) bool {
	return kind.InCategory(chroma.Name) && !kind.InSubCategory(chroma.NameBuiltin)
}

func identifier(value string) bool {
	return value != "" && !unicode.IsDigit([]rune(value)[0]) && strings.IndexFunc(value, notIdentRune) < 0
}

func notIdentRune(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$'
}
