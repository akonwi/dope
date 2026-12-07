package ffi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type codeBlock struct {
	Language string `json:"language"`
	Code     string `json:"code"`
}

// Cache only successful renders, keyed by exact source so Markdown edits are
// visible on the next request. Bound the number of entries during dev edits.
var cache = struct {
	sync.Mutex
	html map[string]string
}{html: make(map[string]string)}

func RenderMarkdown(source string) (string, error) {
	cache.Lock()
	defer cache.Unlock()
	if html, ok := cache.html[source]; ok {
		return html, nil
	}
	html, err := renderMarkdown(source)
	if err == nil {
		if len(cache.html) >= 32 {
			clear(cache.html)
		}
		cache.html[source] = html
	}
	return html, err
}

// renderMarkdown parses the document once and substitutes Shiki output only
// for fenced-code AST nodes. All other output uses Goldmark's safe renderer.
func renderMarkdown(source string) (string, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	)
	input := []byte(source)
	doc := md.Parser().Parse(text.NewReader(input))
	markPageContents(doc, input)
	var nodes []*ast.FencedCodeBlock
	var blocks []codeBlock
	if err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if fence, ok := n.(*ast.FencedCodeBlock); ok && entering {
			var code strings.Builder
			for i := 0; i < fence.Lines().Len(); i++ {
				line := fence.Lines().At(i)
				code.Write(line.Value(input))
			}
			nodes = append(nodes, fence)
			// Don't create an extra visual line from the newline before the closing fence.
			body := strings.TrimSuffix(code.String(), "\n")
			blocks = append(blocks, codeBlock{string(fence.Language(input)), strings.TrimSuffix(body, "\r")})
		}
		return ast.WalkContinue, nil
	}); err != nil {
		return "", err
	}
	if len(blocks) > 0 {
		html, err := highlight(blocks)
		if err != nil {
			return "", err
		}
		fences := make(fenceRenderer, len(nodes))
		for i, node := range nodes {
			fences[node] = html[i]
		}
		// A smaller priority overrides Goldmark's default fenced-code renderer.
		md.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(fences, 100)))
	}
	var out bytes.Buffer
	if err := md.Renderer().Render(&out, input, doc); err != nil {
		return "", fmt.Errorf("render Markdown: %w", err)
	}
	return out.String(), nil
}

// Tag the authored contents list before the first section. Leave ordinary
// lists alone so they remain visible even when the site shows its own rail.
func markPageContents(doc ast.Node, source []byte) {
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if heading, ok := n.(*ast.Heading); ok && heading.Level >= 2 {
			return
		}
		if list, ok := n.(*ast.List); ok && list.ChildCount() > 1 && fragmentList(list, source) {
			list.SetAttributeString("class", []byte("page-contents"))
			return
		}
	}
}

func fragmentList(list *ast.List, source []byte) bool {
	if list.IsOrdered() || !list.HasChildren() {
		return false
	}
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		label := item.FirstChild()
		if label == nil {
			return false
		}
		link, ok := label.FirstChild().(*ast.Link)
		if !ok || len(link.Destination) < 2 || link.Destination[0] != '#' {
			return false
		}
		// An entry can also have a short description, as in the API index.
		if suffix := link.NextSibling(); suffix != nil {
			description, ok := suffix.(*ast.Text)
			if !ok || !bytes.HasPrefix(description.Value(source), []byte(": ")) {
				return false
			}
			for n := suffix.NextSibling(); n != nil; n = n.NextSibling() {
				if _, ok := n.(*ast.Text); !ok {
					return false
				}
			}
		}
		if sub := label.NextSibling(); sub != nil {
			nested, ok := sub.(*ast.List)
			if !ok || sub.NextSibling() != nil || !fragmentList(nested, source) {
				return false
			}
		}
	}
	return true
}

type fenceRenderer map[*ast.FencedCodeBlock]string

func (f fenceRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, f.render)
}

func (f fenceRenderer) render(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, err := w.WriteString(f[node.(*ast.FencedCodeBlock)] + "\n")
		return ast.WalkSkipChildren, err
	}
	return ast.WalkContinue, nil
}

func highlight(blocks []codeBlock) ([]string, error) {
	script, err := highlightScript()
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(blocks)
	if err != nil {
		return nil, fmt.Errorf("encode fenced blocks: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bun", "run", "--no-install", script)
	cmd.Dir = filepath.Dir(filepath.Dir(script))
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("highlight Markdown: %w", ctx.Err())
		}
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return nil, fmt.Errorf("run Shiki with Bun: %w: %s", err, detail)
		}
		return nil, fmt.Errorf("run Shiki with Bun: %w", err)
	}
	var html []string
	if err := json.Unmarshal(output, &html); err != nil {
		return nil, fmt.Errorf("decode Shiki output: %w", err)
	}
	if len(html) != len(blocks) {
		return nil, fmt.Errorf("Shiki returned %d blocks, expected %d", len(html), len(blocks))
	}
	return html, nil
}

// dope dev and export run in the app directory; also allow starting a built
// site from the repository root. The static export itself needs neither Bun
// nor this script once generated.
func highlightScript() (string, error) {
	for _, name := range []string{"highlight/render.mjs", "site/highlight/render.mjs"} {
		path, err := filepath.Abs(name)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			return path, nil
		}
		if err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("find Shiki script: %w", err)
		}
	}
	return "", fmt.Errorf("find Shiki script: run from the site or repository directory")
}
