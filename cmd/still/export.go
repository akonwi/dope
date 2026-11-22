package main

import (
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
//	/style.css   -> style.css
//
// Pages whose HTML calls the server (Datastar backend actions or the RPC
// client) are exported but reported, since a static host can't answer them.
func export(a *app, outDir string, routes []string) error {
	tmp, err := os.MkdirTemp("", "still-export-")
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
	if err := s.startChildEnv(binary, port, "STILL_EXPORT=1"); err != nil {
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

	c := &crawler{base: base, out: outDir, seen: map[string]bool{}, written: map[string]bool{}, client: &http.Client{Timeout: 30 * time.Second}}
	c.enqueue("/", "")
	for _, route := range routes {
		c.enqueue(route, "")
	}
	publicDir := filepath.Join(a.Dir, "public")
	filepath.WalkDir(publicDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			rel, _ := filepath.Rel(publicDir, p)
			c.enqueue("/"+filepath.ToSlash(rel), "")
		}
		return nil
	})
	for len(c.queue) > 0 {
		item := c.queue[0]
		c.queue = c.queue[1:]
		if err := c.fetch(item); err != nil {
			return err
		}
	}
	c.notFoundPage()

	fmt.Printf("still export: %d pages, %d files -> %s\n", c.pages, c.files, outDir)
	if len(c.broken) > 0 {
		fmt.Println("\nbroken links:")
		for _, b := range c.broken {
			fmt.Println("  " + b)
		}
	}
	if len(c.dynamic) > 0 {
		sort.Strings(c.dynamic)
		c.dynamic = slices.Compact(c.dynamic)
		fmt.Println("\nneeds the server (won't work on a static host):")
		for _, d := range c.dynamic {
			fmt.Println("  " + d)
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
	written map[string]bool
	queue   []crawlItem
	pages   int
	files   int
	broken  []string
	dynamic []string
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
	resp, err := c.client.Get(c.base + item.path)
	if err != nil {
		return fmt.Errorf("GET %s: %w", item.path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		where := ""
		if item.from != "" {
			where = " (linked from " + item.from + ")"
		}
		c.broken = append(c.broken, fmt.Sprintf("%s -> %d%s", item.path, resp.StatusCode, where))
		return nil
	}

	contentType := resp.Header.Get("Content-Type")
	isHTML := strings.HasPrefix(contentType, "text/html")
	isCSS := strings.HasPrefix(contentType, "text/css")
	fresh, err := c.write(item.path, isHTML, body)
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
			c.follow(m[1], item.path)
		}
		for _, m := range srcsetAttr.FindAllStringSubmatch(text, -1) {
			for _, candidate := range strings.Split(m[1], ",") {
				if fields := strings.Fields(candidate); len(fields) > 0 {
					c.follow(fields[0], item.path)
				}
			}
		}
		var reasons []string
		if serverCall.MatchString(text) {
			reasons = append(reasons, "Datastar backend actions")
		}
		if strings.Contains(text, "/_still/rpc.js") || strings.Contains(text, "/_rpc/") {
			reasons = append(reasons, "RPC client")
		}
		if len(reasons) > 0 {
			c.dynamic = append(c.dynamic, item.path+": "+strings.Join(reasons, ", "))
		}
	case isCSS:
		text := string(body)
		for _, m := range cssURL.FindAllStringSubmatch(text, -1) {
			c.follow(m[1], item.path)
		}
		for _, m := range cssImport.FindAllStringSubmatch(text, -1) {
			c.follow(m[1], item.path)
		}
	case strings.Contains(contentType, "javascript"):
		// Relative module imports are followed; bare specifiers and URLs
		// with hosts are left to the browser.
		for _, m := range jsImport.FindAllStringSubmatch(string(body), -1) {
			target := m[1] + m[2]
			if strings.HasSuffix(target, "/_still/rpc.js") && item.path != "/_still/rpc.js" {
				c.dynamic = append(c.dynamic, item.path+": RPC client")
			}
			c.follow(target, item.path)
		}
	}
	return nil
}

var jsImport = regexp.MustCompile(`(?m)(?:^|[;\s])(?:import|export)\s[^'"]*?from\s*['"](\.{0,2}/[^'"]+)['"]|import\(\s*['"](\.{0,2}/[^'"]+)['"]\s*\)`)

// follow enqueues a same-origin link found on page `from`.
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
	switch {
	case strings.HasSuffix(p, "/"):
		file = p + "index.html"
	case isHTML && path.Ext(p) == "":
		file = p + "/index.html"
	}
	target := filepath.Join(c.out, filepath.FromSlash(path.Clean("/"+file)))
	if c.written[target] {
		return false, nil
	}
	c.written[target] = true
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(target, body, 0o644)
}

// notFoundPage writes 404.html when the app renders an HTML 404 page.
func (c *crawler) notFoundPage() {
	resp, err := c.client.Get(c.base + "/__still_export_missing__")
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
