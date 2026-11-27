package main

import (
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
)

// export renders the app to a directory of static files. It runs the built
// app, crawls it from "/" (plus extra routes and every file under public/),
// and writes each response to disk:
//
//	/            -> index.html
//	/about       -> about/index.html   (HTML without an extension)
//	/a/node.js   -> a/node.js/index.html (HTML with a non-HTML extension)
//	/style.css   -> style.css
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
		c.enqueue(routePath(route), "")
	}
	publicDir := filepath.Join(a.Dir, "public")
	filepath.WalkDir(publicDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			rel, _ := filepath.Rel(publicDir, p)
			c.enqueue("/"+filepath.ToSlash(rel), "")
		}
		return nil
	})
	if err := c.crawl(); err != nil {
		return err
	}
	return c.report(os.Stdout)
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

// report prints the summary and notes, and fails when links are broken.
func (c *crawler) report(w io.Writer) error {
	fmt.Fprintf(w, "dope export: %d pages, %d files -> %s\n", c.pages, c.files, c.out)
	if len(c.broken) > 0 {
		fmt.Fprintln(w, "\nbroken links:")
		for _, b := range c.broken {
			fmt.Fprintln(w, "  "+b)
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
	if len(c.broken) > 0 {
		return fmt.Errorf("%d broken links", len(c.broken))
	}
	return nil
}

type crawlItem struct{ path, from string }

type crawler struct {
	base    string
	out     string
	client  *http.Client
	seen    map[string]bool
	done    map[string]bool // paths answered, including both forms of a slash redirect
	written map[string]bool
	queue   []crawlItem
	pages   int
	files   int
	broken  []string
	dynamic []string
	folders []string // HTML at a path with an extension: "/a.b -> a.b/index.html"
	offsite []string // redirects to another host: "/x -> https://..."
}

func newCrawler(base, out string) *crawler {
	c := &crawler{base: base, out: out, seen: map[string]bool{}, done: map[string]bool{}, written: map[string]bool{}}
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
	final := resp.Request.URL.Path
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
		return nil // another URL for a file already written, e.g. /x/ and /x/index.html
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
		var reasons []string
		if serverCall.MatchString(text) {
			reasons = append(reasons, "Datastar backend actions")
		}
		if strings.Contains(text, "/_dope/rpc.js") || strings.Contains(text, "/_rpc/") {
			reasons = append(reasons, "RPC client")
		}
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
		for _, m := range jsImport.FindAllStringSubmatch(string(body), -1) {
			target := m[1] + m[2]
			if strings.HasSuffix(target, "/_dope/rpc.js") && page != "/_dope/rpc.js" {
				c.dynamic = append(c.dynamic, page+": RPC client")
			}
			c.follow(target, final)
		}
	}
	return nil
}

var jsImport = regexp.MustCompile(`(?m)(?:^|[;\s])(?:import|export)\s[^'"]*?from\s*['"](\.{0,2}/[^'"]+)['"]|import\(\s*['"](\.{0,2}/[^'"]+)['"]\s*\)`)

// routePath is a --route without its query or fragment, which the crawler
// ignores as it does for links.
func routePath(route string) string {
	route, _, _ = strings.Cut(route, "#")
	route, _, _ = strings.Cut(route, "?")
	return route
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
	resolved := (&url.URL{Path: from}).ResolveReference(ref)
	if resolved.Path == "" {
		return
	}
	c.enqueue(resolved.Path, from)
}

// write stores a response at the file a static host would serve for p. It
// reports false when that file was already written.
func (c *crawler) write(p string, isHTML bool, body []byte) (bool, error) {
	file := p
	folder := false
	switch {
	case strings.HasSuffix(p, "/"):
		file = p + "index.html"
	case isHTML && path.Ext(p) == "":
		file = p + "/index.html"
	case isHTML && !isHTMLExt(path.Ext(p)):
		// /tags/node.js: a host would serve the file "node.js" with a
		// JavaScript type, but serves a folder's index.html as HTML and
		// redirects /tags/node.js to /tags/node.js/.
		file = p + "/index.html"
		folder = true
	}
	target := filepath.Join(c.out, filepath.FromSlash(path.Clean("/"+file)))
	if c.written[target] {
		return false, nil
	}
	c.written[target] = true
	if folder {
		c.folders = append(c.folders, p+" -> "+strings.TrimPrefix(file, "/"))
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
