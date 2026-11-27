package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// crawlTestApp stands in for a dope app. Like Dram, it answers the other
// trailing-slash form of a route with a 308 that keeps the query.
func crawlTestApp(t *testing.T) *httptest.Server {
	t.Helper()
	html := func(body string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<!doctype html><body>" + body + "</body>"))
		}
	}
	routes := map[string]func(http.ResponseWriter){
		"/": html(`<a href="/about">About</a> <a href="/posts/">Posts</a> <a href="/posts">Posts</a>` +
			` <a href="/y/">Y</a> <a href="/old">Old</a> <a href="/gh">GitHub</a>` +
			` <a href="/tags/node.js">node.js</a> <a href="/page.html">page</a>` +
			` <a href="/feed.xml">RSS</a> <script src="/app.js"></script>`),
		"/about": html(`About`),
		// Relative links resolve against /posts/, the URL that answered.
		"/posts/":       html(`<a href="hello">Hello</a> <a href="./">Posts</a>`),
		"/posts/hello":  html(`Hello`),
		"/y":            html(`<a href="z">Z</a>`),
		"/z":            html(`Z`),
		"/new":          html(`<a href="sibling">Sibling</a>`),
		"/sibling":      html(`Sibling`),
		"/tags/node.js": html(`Tagged node.js`),
		"/page.html":    html(`A page with an extension`),
		"/feed.xml": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Write([]byte("<rss></rss>"))
		},
		"/app.js": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte("console.log(1)"))
		},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if serve, ok := routes[p]; ok {
			serve(w)
			return
		}
		switch p {
		case "/old":
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		case "/gh":
			http.Redirect(w, r, "https://github.com/akonwi/dope", http.StatusFound)
			return
		}
		other := p + "/"
		if strings.HasSuffix(p, "/") {
			other = strings.TrimSuffix(p, "/")
		}
		if _, ok := routes[other]; ok && p != "/" {
			if r.URL.RawQuery != "" {
				other += "?" + r.URL.RawQuery
			}
			w.Header().Set("Location", other)
			w.WriteHeader(http.StatusPermanentRedirect)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("<!doctype html><h1>Not found</h1>"))
	}))
}

func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(files)
	return files
}

func TestCrawlWritesWhereHostsServe(t *testing.T) {
	srv := crawlTestApp(t)
	defer srv.Close()
	out := t.TempDir()
	c := newCrawler(srv.URL, out)
	c.enqueue("/", "")
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := c.report(&report); err != nil {
		t.Fatalf("report: %v\n%s", err, report.String())
	}

	want := []string{
		"404.html",
		"about/index.html",
		"app.js",
		"feed.xml",
		"index.html",
		"new/index.html",
		"old/index.html", // /old -> /new: a copy where the host needs it
		"page.html",
		"posts/hello/index.html",
		"posts/index.html", // /posts and /posts/: one file
		"sibling/index.html",
		"tags/node.js/index.html",
		"y/index.html", // /y/ redirected to /y
		"z/index.html", // relative "z" on /y resolves against /y
	}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
	if c.pages != 11 || c.files != 2 {
		t.Errorf("pages %d, files %d", c.pages, c.files)
	}
	for _, line := range []string{
		"dope export: 11 pages, 2 files -> " + out,
		"HTML at a path with a file extension, written as a folder:\n  /tags/node.js -> tags/node.js/index.html\n",
		"redirects off-site (not exported):\n  /gh -> https://github.com/akonwi/dope\n",
	} {
		if !strings.Contains(report.String(), line) {
			t.Errorf("report lacks %q:\n%s", line, report.String())
		}
	}
	if strings.Contains(report.String(), "broken") {
		t.Errorf("unexpected broken links:\n%s", report.String())
	}
	page, _ := os.ReadFile(filepath.Join(out, "404.html"))
	if !strings.Contains(string(page), "Not found") {
		t.Errorf("404.html: %q", page)
	}
}

// A path requested in its redirecting form first is written under the
// canonical path, and the canonical form isn't fetched again.
func TestCrawlRedirectedFirst(t *testing.T) {
	srv := crawlTestApp(t)
	defer srv.Close()
	out := t.TempDir()
	c := newCrawler(srv.URL, out)
	c.enqueue("/posts", "")
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	want := []string{"404.html", "posts/hello/index.html", "posts/index.html"}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
	if !c.seen["/posts/"] || c.pages != 2 {
		t.Errorf("seen %v, pages %d", c.seen, c.pages)
	}
	// "hello" on the page resolves against /posts/, not /posts.
	if len(c.broken) > 0 {
		t.Errorf("broken: %q", c.broken)
	}
}

// Both forms of a slash redirect queued before either is fetched: the second
// isn't requested again.
func TestCrawlSkipsQueuedSlashAlias(t *testing.T) {
	var hits []string
	app := crawlTestApp(t)
	defer app.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := noFollow.Get(app.URL + r.URL.RequestURI())
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	defer srv.Close()
	c := newCrawler(srv.URL, t.TempDir())
	c.enqueue("/posts", "")
	c.enqueue("/posts/", "")
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hits, []string{"/posts", "/posts/", "/posts/hello", "/__dope_export_missing__"}) || c.pages != 2 {
		t.Errorf("hits %q, pages %d", hits, c.pages)
	}
}

func TestCrawlReportsBrokenLinks(t *testing.T) {
	srv := crawlTestApp(t)
	defer srv.Close()
	c := newCrawler(srv.URL, t.TempDir())
	c.enqueue("/missing", "/somewhere")
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := c.report(&report); err == nil || err.Error() != "1 broken links" {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(report.String(), "/missing -> 404 (linked from /somewhere)") {
		t.Errorf("report:\n%s", report.String())
	}
}

func TestRoutePathDropsQuery(t *testing.T) {
	for in, want := range map[string]string{"/search?q=x": "/search", "/a/#top": "/a/", "/drafts/": "/drafts/"} {
		if got := routePath(in); got != want {
			t.Errorf("routePath(%q) = %q, want %q", in, got, want)
		}
	}
}
