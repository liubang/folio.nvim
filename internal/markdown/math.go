// Copyright (c) 2026 The Authors. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Authors: liubang (it.liubang@gmail.com)

package markdown

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// KindMathBlock is the AST node kind for display math blocks ($$...$$ and \[...\]).
var KindMathBlock = ast.NewNodeKind("FolioMathBlock")

// KindMathInline is the AST node kind for inline math spans ($...$ and \(...\)).
var KindMathInline = ast.NewNodeKind("FolioMathInline")

// MathBlock represents a display math block delimited by $$ or \[...\].
type MathBlock struct {
	ast.BaseBlock
	StartOffset int
	InlineBody  []byte // populated for single-line `$$ expr $$` or `\[ expr \]` blocks
	CloseDelim  string // "$$" or `\]`
}

func (n *MathBlock) Kind() ast.NodeKind { return KindMathBlock }
func (n *MathBlock) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

// MathInline represents an inline math span ($...$, $$...$$, or \(...\)).
type MathInline struct {
	ast.BaseInline
	Raw     []byte
	Display bool
}

func (n *MathInline) Kind() ast.NodeKind { return KindMathInline }
func (n *MathInline) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

// mathBlockParser parses $$...$$ and \[...\] display math blocks so Goldmark
// does not mangle LaTeX underscores, asterisks, or backslash escapes before
// KaTeX renders them.
type mathBlockParser struct{}

func (p *mathBlockParser) Trigger() []byte { return []byte{'$', '\\'} }

func (p *mathBlockParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := reader.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || pos >= len(line) {
		return nil, parser.NoChildren
	}
	rest := line[pos:]

	var closeDelim []byte
	switch {
	case bytes.HasPrefix(rest, []byte("$$")):
		closeDelim = []byte("$$")
	case bytes.HasPrefix(rest, []byte(`\[`)):
		closeDelim = []byte(`\]`)
	default:
		return nil, parser.NoChildren
	}

	afterOpen := rest[2:]
	trimmed := bytes.TrimRight(afterOpen, " \t\r\n")

	// Single-line display math: `$$ E = mc^2 $$` or `\[ E = mc^2 \]`
	if len(trimmed) >= 2 && bytes.HasSuffix(trimmed, closeDelim) {
		body := bytes.TrimSpace(trimmed[:len(trimmed)-2])
		node := &MathBlock{
			StartOffset: seg.Start + pos,
			InlineBody:  append([]byte(nil), body...),
			CloseDelim:  string(closeDelim),
		}
		reader.AdvanceToEOL()
		return node, parser.NoChildren
	}

	// Opening delimiter of a multi-line block: allow only whitespace after opener.
	if len(trimmed) > 0 {
		return nil, parser.NoChildren
	}

	node := &MathBlock{
		StartOffset: seg.Start + pos,
		CloseDelim:  string(closeDelim),
	}
	reader.AdvanceToEOL()
	return node, parser.NoChildren
}

func (p *mathBlockParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	mb := node.(*MathBlock)
	if mb.InlineBody != nil {
		return parser.Close
	}

	closeDelim := []byte(mb.CloseDelim)
	if len(closeDelim) == 0 {
		closeDelim = []byte("$$")
	}

	line, seg := reader.PeekLine()
	trimmed := bytes.TrimSpace(line)
	if bytes.Equal(trimmed, closeDelim) {
		reader.AdvanceToEOL()
		return parser.Close
	}
	// Also handle closing delimiter at the end of the last formula line.
	if bytes.HasSuffix(trimmed, closeDelim) && (string(closeDelim) != "$$" || !bytes.HasSuffix(trimmed, []byte(`\$$`))) {
		bodyLen := bytes.LastIndex(line, closeDelim)
		if bodyLen > 0 {
			mb.Lines().Append(text.NewSegment(seg.Start, seg.Start+bodyLen))
		}
		reader.AdvanceToEOL()
		return parser.Close
	}

	mb.Lines().Append(seg)
	reader.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (p *mathBlockParser) Close(node ast.Node, reader text.Reader, pc parser.Context) {}
func (p *mathBlockParser) CanInterruptParagraph() bool                                { return true }
func (p *mathBlockParser) CanAcceptIndentedLine() bool                                { return true }

// mathInlineParser parses $...$, inline $$...$$, \(...\), and inline \[...\]
// without allowing Goldmark to interpret `_`, `*`, or backslash escapes inside
// the TeX expression.
type mathInlineParser struct{}

func (p *mathInlineParser) Trigger() []byte { return []byte{'$', '\\'} }

func (p *mathInlineParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if len(line) < 3 {
		return nil
	}

	// Backslash-delimited inline math `\(...\)`.
	// Note: inline `\[...\]` is intentionally NOT parsed here because CommonMark
	// uses `\[` / `\]` as escaped literal brackets in prose (e.g. `\[not a link\]`);
	// display `\[...\]` is handled at the block level by mathBlockParser instead.
	if line[0] == '\\' {
		if line[1] != '(' {
			return nil
		}
		for i := 2; i+1 < len(line); i++ {
			if line[i] == '\n' || line[i] == '\r' {
				return nil
			}
			if line[i] == '\\' && line[i+1] == ')' && !isEscaped(line, i) {
				body := line[2:i]
				if len(bytes.TrimSpace(body)) == 0 {
					return nil
				}
				block.Advance(i + 2)
				return &MathInline{
					Raw: append([]byte(nil), body...),
				}
			}
		}
		return nil
	}

	if line[0] != '$' {
		return nil
	}

	// Inline display math: $$...$$ on a single line.
	if line[1] == '$' {
		for i := 2; i+1 < len(line); i++ {
			if line[i] == '$' && line[i+1] == '$' && !isEscaped(line, i) {
				body := line[2:i]
				if len(bytes.TrimSpace(body)) == 0 {
					return nil
				}
				block.Advance(i + 2)
				return &MathInline{
					Raw:     append([]byte(nil), body...),
					Display: true,
				}
			}
		}
		return nil
	}

	// Standard inline math $...$ (Pandoc/GitHub currency-safe rules):
	// opening `$` must not be followed by whitespace or newline.
	if line[1] == ' ' || line[1] == '\t' || line[1] == '\n' || line[1] == '\r' {
		return nil
	}

	for i := 1; i < len(line); i++ {
		if line[i] == '\n' || line[i] == '\r' {
			return nil
		}
		if line[i] == '$' && !isEscaped(line, i) {
			// Closing `$` must not be preceded by whitespace.
			if line[i-1] == ' ' || line[i-1] == '\t' {
				return nil
			}
			// Closing `$` must not be immediately followed by an ASCII digit
			// (prevents `$5 and $10` from being parsed as math).
			if i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9' {
				return nil
			}
			body := line[1:i]
			if len(body) == 0 {
				return nil
			}
			block.Advance(i + 1)
			return &MathInline{
				Raw: append([]byte(nil), body...),
			}
		}
	}
	return nil
}

// isEscaped reports whether line[idx] is preceded by an odd number of '\'.
func isEscaped(line []byte, idx int) bool {
	backslashes := 0
	for i := idx - 1; i >= 0 && line[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

// mathHTMLRenderer emits HTML-escaped TeX wrapped in delimiters for KaTeX
// auto-render, with data-source-line on block math.
type mathHTMLRenderer struct{}

func (r *mathHTMLRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(KindMathBlock, r.renderMathBlock)
	reg.Register(KindMathInline, r.renderMathInline)
}

func (r *mathHTMLRenderer) renderMathBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	mb := node.(*MathBlock)
	lineAttr := ""
	if idx := docAttr(node, lineIndexKey, func() *lineIndex { return &lineIndex{} }); len(source) > 0 {
		if line := idx.lineAt(mb.StartOffset); line > 0 {
			lineAttr = fmt.Sprintf(` data-source-line="%d"`, line)
		}
	}

	var body strings.Builder
	if mb.InlineBody != nil {
		body.Write(mb.InlineBody)
	} else {
		for i := 0; i < mb.Lines().Len(); i++ {
			seg := mb.Lines().At(i)
			body.Write(source[seg.Start:seg.Stop])
		}
	}

	fmt.Fprintf(w, "<div class=\"folio-math-block\"%s>$$\n%s\n$$</div>\n",
		lineAttr,
		html.EscapeString(strings.TrimSpace(body.String())),
	)
	return ast.WalkSkipChildren, nil
}

func (r *mathHTMLRenderer) renderMathInline(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	mi := node.(*MathInline)
	if mi.Display {
		fmt.Fprintf(w, "<span class=\"folio-math-inline\">$$%s$$</span>", html.EscapeString(string(mi.Raw)))
	} else {
		fmt.Fprintf(w, "<span class=\"folio-math-inline\">$%s$</span>", html.EscapeString(string(mi.Raw)))
	}
	return ast.WalkSkipChildren, nil
}

// mathExtension wires the block/inline math parsers and HTML renderer into goldmark.
type mathExtension struct{}

func (e *mathExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithBlockParsers(util.Prioritized(&mathBlockParser{}, 700)),
		parser.WithInlineParsers(util.Prioritized(&mathInlineParser{}, 400)),
	)
	m.Renderer().AddOptions(
		renderer.WithNodeRenderers(util.Prioritized(&mathHTMLRenderer{}, 100)),
	)
}
