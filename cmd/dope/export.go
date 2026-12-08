package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// export renders the app to a directory of static files. It runs the built
// app, crawls it from "/" (plus extra routes and every file under public/),
// and writes each response to disk:
//
//	/            -> index.html
//	/about       -> about/index.html   (HTML without an extension)
//	/a/node.js   -> a/node.js/index.html (HTML with a non-HTML extension)
//	/style.css   -> style.css
//	/tags/C%23   -> tags/C#/index.html (paths are decoded only to name files)
//
// A page reached through a redirect that only adds or removes a trailing
// slash is written once, under the path it was redirected to.
// Pages whose HTML calls the server (Datastar backend actions or the RPC
// client) are exported but reported, since a static host can't answer them.
func export(a *app, outDir string, routes []string) error {
	tmp, err := os.MkdirTemp("", "dope-export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	binary := filepath.Join(tmp, "app")
	if err := build(a, binary, nil, os.Stderr); err != nil {
		return err
	}

	port, err := freePort()
	if err != nil {
		return err
	}
	s := &devServer{app: a}
	if err := s.startChildEnv(binary, port, "DOPE_EXPORT=1"); err != nil {
		return err
	}
	defer s.stopChild()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	c := newCrawler(base, outDir)
	c.enqueue("/", "")
	for _, route := range routes {
		p, err := routePath(route)
		if err != nil {
			return err
		}
		c.enqueue(p, "")
	}
	c.enqueuePublic(filepath.Join(a.Dir, "public"))
	if findFrontend(a.Dir) != nil {
		// Bundled chunks loaded by scripts, and files referenced from them,
		// aren't links the crawler can see.
		c.enqueuePublic(filepath.Join(a.Dir, "web", "dist"))
	}
	if err := c.crawl(); err != nil {
		return err
	}
	return c.report(os.Stdout)
}

// enqueuePublic queues the URL of every file under dir, except dot files.
func (c *crawler) enqueuePublic(dir string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			rel, _ := filepath.Rel(dir, p)
			c.enqueue(escapePath("/"+filepath.ToSlash(rel)), "")
		}
		return nil
	})
}

// crawl fetches every queued path, and the paths linked from them, then
// writes 404.html.
func (c *crawler) crawl() error {
	for len(c.queue) > 0 {
		item := c.queue[0]
		c.queue = c.queue[1:]
		if err := c.fetch(item); err != nil {
			return err
		}
	}
	c.notFoundPage()
	return nil
}

// report prints the summary and notes, and fails when links are broken,
// URLs collide, or a URL can't be written as a file.
func (c *crawler) report(w io.Writer) error {
	fmt.Fprintf(w, "dope export: %d pages, %d files -> %s\n", c.pages, c.files, c.out)
	if len(c.broken) > 0 {
		fmt.Fprintln(w, "\nbroken links:")
		for _, b := range c.broken {
			fmt.Fprintln(w, "  "+b)
		}
	}
	if len(c.collisions) > 0 {
		fmt.Fprintln(w, "\nURLs written to the same file with different content:")
		for _, d := range c.collisions {
			fmt.Fprintln(w, "  "+d)
		}
	}
	if len(c.unwritable) > 0 {
		fmt.Fprintln(w, "\nURLs a static host can't serve (%2F, an escaped slash, inside a segment):")
		for _, u := range c.unwritable {
			fmt.Fprintln(w, "  "+u)
		}
	}
	if len(c.folders) > 0 {
		fmt.Fprintln(w, "\nHTML at a path with a file extension, written as a folder:")
		for _, f := range c.folders {
			fmt.Fprintln(w, "  "+f)
		}
	}
	if len(c.offsite) > 0 {
		fmt.Fprintln(w, "\nredirects off-site (not exported):")
		for _, o := range c.offsite {
			fmt.Fprintln(w, "  "+o)
		}
	}
	if len(c.dynamic) > 0 {
		sort.Strings(c.dynamic)
		c.dynamic = slices.Compact(c.dynamic)
		fmt.Fprintln(w, "\nneeds the server (won't work on a static host):")
		for _, d := range c.dynamic {
			fmt.Fprintln(w, "  "+d)
		}
	}
	var failures []string
	if len(c.broken) > 0 {
		failures = append(failures, fmt.Sprintf("%d broken links", len(c.broken)))
	}
	if len(c.collisions) > 0 {
		failures = append(failures, fmt.Sprintf("%d colliding URLs", len(c.collisions)))
	}
	if len(c.unwritable) > 0 {
		failures = append(failures, fmt.Sprintf("%d URLs with %%2F", len(c.unwritable)))
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, ", "))
	}
	return nil
}

// crawlItem is a path to fetch, in the canonical escaped form of
// canonicalPath, and the page that links to it.
type crawlItem struct{ path, from string }

// writtenFile is the URL first written to a file, and its content's hash.
type writtenFile struct {
	url string
	sum [sha256.Size]byte
}

// Paths are kept escaped, as canonicalPath returns them, from the link to the
// request, so /tags/C%23 is fetched as itself and not as /tags/C with a
// fragment. They are decoded only to name the output file.
type crawler struct {
	base       string
	out        string
	client     *http.Client
	seen       map[string]bool
	done       map[string]bool // paths answered, including both forms of a slash redirect
	written    map[string]writtenFile
	queue      []crawlItem
	pages      int
	files      int
	broken     []string
	dynamic    []string
	folders    []string // HTML at a path with an extension: "/a.b -> a.b/index.html"
	offsite    []string // redirects to another host: "/x -> https://..."
	collisions []string // "/x and /x/ -> x/index.html"
	unwritable []string // paths with %2F inside a segment
}

func newCrawler(base, out string) *crawler {
	c := &crawler{base: base, out: out, seen: map[string]bool{}, done: map[string]bool{}, written: map[string]writtenFile{}}
	origin, _ := url.Parse(base)
	c.client = &http.Client{
		Timeout: 30 * time.Second,
		// Follow redirects within the app only. A redirect to another host
		// stops here and is reported by fetch.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != origin.Scheme || req.URL.Host != origin.Host {
				return http.ErrUseLastResponse
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		},
	}
	return c
}

func (c *crawler) enqueue(p, from string) {
	if !c.seen[p] {
		c.seen[p] = true
		c.queue = append(c.queue, crawlItem{p, from})
	}
}

var (
	linkAttr   = regexp.MustCompile(`(?i)\s(?:href|src)\s*=\s*"([^"]*)"`)
	srcsetAttr = regexp.MustCompile(`(?i)\ssrcset\s*=\s*"([^"]*)"`)
	cssURL     = regexp.MustCompile(`url\(\s*['"]?([^'")]+)['"]?\s*\)`)
	cssImport  = regexp.MustCompile(`@import\s+['"]([^'"]+)['"]`)
	serverCall = regexp.MustCompile(`@(?:get|post|put|patch|delete)\(`)
)

func (c *crawler) fetch(item crawlItem) error {
	if c.done[item.path] {
		return nil // the other form of a slash redirect already answered
	}
	c.done[item.path] = true
	resp, err := c.client.Get(c.base + item.path)
	if err != nil {
		return fmt.Errorf("GET %s: %w", item.path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc := resp.Header.Get("Location"); loc != "" {
			// CheckRedirect stopped at a redirect to another host.
			c.offsite = append(c.offsite, item.path+" -> "+loc)
			return nil
		}
	}
	if resp.StatusCode != http.StatusOK {
		where := ""
		if item.from != "" {
			where = " (linked from " + item.from + ")"
		}
		c.broken = append(c.broken, fmt.Sprintf("%s -> %d%s", item.path, resp.StatusCode, where))
		return nil
	}

	// After a redirect, links resolve against the URL that answered. A
	// redirect that only adds or removes a trailing slash, such as Dram's
	// from /x to the registered /x/, leads to the canonical path, so the page
	// is written there once. Other redirects (/old -> /new) are written at
	// the requested path, as a host without the app would need, and the
	// final path is crawled too.
	final, err := canonicalPath(resp.Request.URL.EscapedPath())
	if err != nil {
		final = item.path // not reached: the client parsed the URL
	}
	page := item.path
	if final != item.path {
		if slashToggle(item.path, final) {
			page = final
			c.seen[final] = true
			c.done[final] = true
		} else {
			c.enqueue(final, item.path)
		}
	}

	contentType := resp.Header.Get("Content-Type")
	isHTML := strings.HasPrefix(contentType, "text/html")
	isCSS := strings.HasPrefix(contentType, "text/css")
	fresh, err := c.write(page, isHTML, body)
	if err != nil {
		return err
	}
	if !fresh {
		// Another URL for a file already written with the same content, such
		// as /x/ and /x/index.html, or a URL that wasn't written.
		return nil
	}
	if isHTML {
		c.pages++
	} else {
		c.files++
	}

	switch {
	case isHTML:
		text := string(body)
		for _, m := range linkAttr.FindAllStringSubmatch(text, -1) {
			c.follow(m[1], final)
		}
		for _, m := range srcsetAttr.FindAllStringSubmatch(text, -1) {
			for _, candidate := range strings.Split(m[1], ",") {
				if fields := strings.Fields(candidate); len(fields) > 0 {
					c.follow(fields[0], final)
				}
			}
		}
		reasons := htmlServerCalls(body, final)
		if len(reasons) > 0 {
			c.dynamic = append(c.dynamic, page+": "+strings.Join(reasons, ", "))
		}
	case isCSS:
		text := string(body)
		for _, m := range cssURL.FindAllStringSubmatch(text, -1) {
			c.follow(m[1], final)
		}
		for _, m := range cssImport.FindAllStringSubmatch(text, -1) {
			c.follow(m[1], final)
		}
	case strings.Contains(contentType, "javascript"):
		// Relative module imports are followed; bare specifiers and URLs
		// with hosts are left to the browser.
		rpc := false
		for _, m := range jsImport.FindAllStringSubmatch(string(body), -1) {
			target := m[1] + m[2]
			if strings.HasSuffix(target, "/_dope/rpc.js") && page != "/_dope/rpc.js" {
				rpc = true
			}
			c.follow(target, final)
		}
		// A bundle with the client inside: its default base URL.
		if page != "/_dope/rpc.js" && bundledClient.Match(body) {
			rpc = true
		}
		if rpc {
			c.dynamic = append(c.dynamic, page+": RPC client")
		}
	}
	return nil
}

// Tokenize just enough JavaScript to identify literal import specifiers
// without mistaking comments, strings, or a property named import for one.
var scriptToken = regexp.MustCompile("(?s)//[^\\r\\n]*|/\\*.*?\\*/|`(?:\\\\.|[^`\\\\])*`|" +
	`"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[\pL\pN_$]+|[^\s]`)

func inlineImports(script string) []string {
	tokens := slices.DeleteFunc(scriptToken.FindAllString(script, -1), func(token string) bool {
		return strings.HasPrefix(token, "//") || strings.HasPrefix(token, "/*")
	})
	literal := func(token string) bool { return token[0] == '"' || token[0] == '\'' }
	var imports []string
	for i, token := range tokens {
		if token != "import" || i+1 >= len(tokens) || i > 0 && tokens[i-1] == "." {
			continue
		}
		j := i + 1
		switch {
		case literal(tokens[j]): // import "path"
		case tokens[j] == "(": // import("path", ...)
			j++
			if j+1 >= len(tokens) || tokens[j+1] != ")" && tokens[j+1] != "," {
				continue
			}
		default: // import bindings from "path"
			for j+1 < len(tokens) && !literal(tokens[j]) && !strings.Contains(";().=:", tokens[j]) {
				if tokens[j] == "from" && literal(tokens[j+1]) {
					j++
					break
				}
				j++
			}
			if tokens[j-1] != "from" {
				continue
			}
		}
		if literal(tokens[j]) && len(tokens[j]) >= 2 {
			spec := tokens[j][1 : len(tokens[j])-1]
			// Bare specifiers need an import map, not URL resolution.
			if strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
				imports = append(imports, spec)
			}
		}
	}
	return imports
}

func htmlServerCalls(body []byte, page string) []string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	pagePath, _ := url.PathUnescape(page) // page has already been canonicalized
	base := &url.URL{Path: pagePath, RawPath: page}
	foundBase, action := false, false
	var resources []string
	var scan func(*html.Node)
	scan = func(node *html.Node) {
		if node.Data == "template" {
			return
		}
		var src, kind, href, rel string
		var hasHref bool
		for _, attr := range node.Attr {
			if strings.HasPrefix(attr.Key, "data-") && serverCall.MatchString(attr.Val) {
				action = true
			}
			switch attr.Key {
			case "src":
				src = attr.Val
			case "type":
				kind = strings.ToLower(strings.TrimSpace(attr.Val))
			case "href":
				href, hasHref = attr.Val, true
			case "rel":
				rel = strings.ToLower(attr.Val)
			}
		}
		switch node.Data {
		case "base":
			if !foundBase && hasHref {
				foundBase = true // subsequent base href attributes are ignored
				if ref, err := url.Parse(strings.TrimSpace(href)); err == nil && ref.Scheme != "data" && ref.Scheme != "javascript" {
					base = base.ResolveReference(ref)
				}
			}
		case "script":
			switch kind {
			case "", "module", "text/javascript", "application/javascript":
				if src != "" {
					resources = append(resources, src)
				}
			}
			if kind == "module" && src == "" && node.FirstChild != nil {
				resources = append(resources, inlineImports(node.FirstChild.Data)...)
			}
		case "link":
			if slices.Contains(strings.Fields(rel), "modulepreload") {
				resources = append(resources, href)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode || child.Type == html.DocumentNode {
				scan(child)
			}
		}
	}
	scan(doc)
	var reasons []string
	if action {
		reasons = append(reasons, "Datastar backend actions")
	}
	for _, resource := range resources {
		ref, err := url.Parse(strings.TrimSpace(resource))
		if err != nil || ref.Path == "" {
			continue
		}
		resolved := base.ResolveReference(ref)
		if resolved.Host == "" && resolved.Scheme == "" && resolved.Path == "/_dope/rpc.js" {
			reasons = append(reasons, "RPC client")
			break
		}
	}
	return reasons
}

var bundledClient = regexp.MustCompile(`["'` + "`" + `]/_rpc["'` + "`" + `]`)

var jsImport = regexp.MustCompile(`(?m)(?:^|[;\s])(?:import|export)\s[^'"]*?from\s*['"](\.{0,2}/[^'"]+)['"]|import\(\s*['"](\.{0,2}/[^'"]+)['"]\s*\)`)

// routePath is a --route without its query or fragment, which the crawler
// ignores as it does for links, in canonical form. Like a link, a route is a
// URL: /tags/C%23/ is the tag "C#".
func routePath(route string) (string, error) {
	p, _, _ := strings.Cut(route, "#")
	p, _, _ = strings.Cut(p, "?")
	if p == "" {
		p = "/" // the host alone, as before
	} else if !strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("--route %s: not a path starting with /", route)
	}
	p, err := canonicalPath(p)
	if err != nil {
		return "", fmt.Errorf("--route %s: %w", route, err)
	}
	return p, nil
}

// slashToggle reports whether a and b differ only by a trailing slash.
func slashToggle(a, b string) bool {
	return a+"/" == b || a == b+"/"
}

// follow enqueues a same-origin link found on the page at URL path `from`.
func (c *crawler) follow(link, from string) {
	link = strings.TrimSpace(link)
	if link == "" || strings.HasPrefix(link, "#") {
		return
	}
	ref, err := url.Parse(link)
	if err != nil || ref.Scheme != "" || ref.Host != "" {
		return // mailto:, data:, javascript:, and other origins
	}
	// from is canonical, so it is its own escaped form. It isn't parsed: a
	// path starting with // would parse as a host.
	decoded, err := url.PathUnescape(from)
	if err != nil {
		return
	}
	base := &url.URL{Path: decoded, RawPath: from}
	// ResolveReference works on the escaped paths, so %2F and %23 stay
	// escaped.
	resolved := base.ResolveReference(ref).EscapedPath()
	if resolved == "" {
		return
	}
	p, err := canonicalPath(resolved)
	if err != nil {
		return
	}
	c.enqueue(p, from)
}

// canonicalPath returns one escaped form for every spelling of a URL path:
// each segment decoded and escaped again by escapeSegment, after removing
// dot segments, including escaped ones such as %2E%2E, as browsers do. So
// /caf%C3%A9, /caf%c3%a9, and /café are one page, while /a%2Fb, /a%3Fb, and
// /a%23b keep their escapes. It fails on a malformed escape.
func canonicalPath(p string) (string, error) {
	segments := strings.Split(p, "/")
	out := make([]string, 0, len(segments))
	root := 0 // segments ".." can't remove
	if strings.HasPrefix(p, "/") {
		root = 1
	}
	for i, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			return "", err
		}
		last := i == len(segments)-1
		switch decoded {
		case ".":
		case "..":
			if len(out) > root {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, escapeSegment(decoded))
			continue
		}
		if last {
			out = append(out, "") // /a/. and /a/b/.. are /a/
		}
	}
	return strings.Join(out, "/"), nil
}

// escapePath escapes a decoded path whose slashes all separate segments, such
// as a file under public/.
func escapePath(p string) string {
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		segments[i] = escapeSegment(segment)
	}
	return strings.Join(segments, "/")
}

// escapeSegment percent-encodes, in upper case, every byte of a decoded path
// segment that RFC 3986 doesn't allow as is in one: '/', '?', '#', '%',
// spaces, and non-ASCII among them.
func escapeSegment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if 'a' <= ch && ch <= 'z' || 'A' <= ch && ch <= 'Z' || '0' <= ch && ch <= '9' ||
			strings.IndexByte("-._~!$&'()*+,;=:@", ch) >= 0 {
			b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

// write stores a response for the escaped path p at the file a static host
// would serve for it, which a host finds by decoding the URL. It reports false
// when it wrote nothing: when another URL already wrote that file, which is
// an alias if the content is the same and a collision if not, or when p has an
// escaped slash, which no file name can hold (nor, on Windows, a backslash).
func (c *crawler) write(p string, isHTML bool, body []byte) (bool, error) {
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			return false, fmt.Errorf("%s: %w", p, err) // not reached: p is canonical
		}
		if strings.ContainsRune(decoded, '/') || strings.ContainsRune(decoded, filepath.Separator) {
			c.unwritable = append(c.unwritable, p)
			return false, nil
		}
		segments[i] = decoded
	}
	decoded := strings.Join(segments, "/")
	file := decoded
	folder := false
	switch {
	case strings.HasSuffix(decoded, "/"):
		file = decoded + "index.html"
	case isHTML && path.Ext(decoded) == "":
		file = decoded + "/index.html"
	case isHTML && !isHTMLExt(path.Ext(decoded)):
		// /tags/node.js: a host would serve the file "node.js" with a
		// JavaScript type, but serves a folder's index.html as HTML and
		// redirects /tags/node.js to /tags/node.js/.
		file = decoded + "/index.html"
		folder = true
	}
	file = strings.TrimPrefix(path.Clean("/"+file), "/")
	target := filepath.Join(c.out, filepath.FromSlash(file))
	if rel, err := filepath.Rel(c.out, target); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, fmt.Errorf("%s: would be written outside %s", p, c.out)
	}
	sum := sha256.Sum256(body)
	if first, ok := c.written[target]; ok {
		if first.sum != sum {
			c.collisions = append(c.collisions, fmt.Sprintf("%s and %s -> %s", first.url, p, file))
		}
		return false, nil
	}
	c.written[target] = writtenFile{p, sum}
	if folder {
		c.folders = append(c.folders, p+" -> "+file)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(target, body, 0o644)
}

func isHTMLExt(ext string) bool {
	ext = strings.ToLower(ext)
	return ext == ".html" || ext == ".htm"
}

// notFoundPage writes 404.html when the app renders an HTML 404 page.
func (c *crawler) notFoundPage() {
	resp, err := c.client.Get(c.base + "/__dope_export_missing__")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode == http.StatusNotFound && mediaType == "text/html" {
		if body, err := io.ReadAll(resp.Body); err == nil {
			os.WriteFile(filepath.Join(c.out, "404.html"), body, 0o644)
		}
	}
}
