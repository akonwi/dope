package main

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// crawlTestApp stands in for a dope app. Like Dram, it routes on the decoded
// path, and answers the other trailing-slash form of a route with a 308 to its
// escaped form that keeps the query.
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
			location := (&url.URL{Path: other}).EscapedPath()
			if r.URL.RawQuery != "" {
				location += "?" + r.URL.RawQuery
			}
			w.Header().Set("Location", location)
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
	for in, want := range map[string]string{
		"/search?q=x":     "/search",
		"/a/#top":         "/a/",
		"/drafts/":        "/drafts/",
		"/tags/C%23/":     "/tags/C%23/",
		"/tags/C#/":       "/tags/C", // a route is a URL: # starts the fragment
		"/caf%c3%a9/?x=1": "/caf%C3%A9/",
		"/café/":          "/caf%C3%A9/",
		"/files/a%2Fb":    "/files/a%2Fb",
		"":                "/",
		"?x=1":            "/",
		"//a/./b":         "//a/b",
	} {
		if got, err := routePath(in); err != nil || got != want {
			t.Errorf("routePath(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := routePath("/100%"); err == nil || !strings.Contains(err.Error(), "--route /100%") {
		t.Errorf("routePath(/100%%): %v", err)
	}
	for _, route := range []string{"foo", "a/../b", "%2Ffoo"} {
		if _, err := routePath(route); err == nil || err.Error() != "--route "+route+": not a path starting with /" {
			t.Errorf("routePath(%q): %v", route, err)
		}
	}
}

func TestCanonicalPath(t *testing.T) {
	for in, want := range map[string]string{
		"/":                    "/",
		"/tags/C%23/":          "/tags/C%23/",
		"/search/a%3Fb":        "/search/a%3Fb",
		"/files/a%2Fb":         "/files/a%2Fb",
		"/files/a%2fb":         "/files/a%2Fb",
		"/a b/":                "/a%20b/",
		"/a%20b/":              "/a%20b/",
		"/café/":               "/caf%C3%A9/",
		"/caf%c3%a9/":          "/caf%C3%A9/",
		"/%41%2D%7E/":          "/A-~/",
		"/a+b,c;d=e:f@g!$&'()": "/a+b,c;d=e:f@g!$&'()",
		"/100%25":              "/100%25",
		"/a/%2E%2E/b":          "/b",
		"/a/%2e/b":             "/a/b",
		"/a/b/%2E%2E":          "/a/",
		"/%2E%2E/%2E%2E/etc":   "/etc",
		"/a/.":                 "/a/",
		"/node.js":             "/node.js",
		"//a//":                "//a//",
		"a/../b":               "b",
		"a/b/../../../c":       "c",
	} {
		if got, err := canonicalPath(in); err != nil || got != want {
			t.Errorf("canonicalPath(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := canonicalPath("/100%"); err == nil {
		t.Error("canonicalPath(/100%) succeeded")
	}
}

// escapedApp routes on the decoded path, as Dram does, and counts the
// requests for each decoded path.
func escapedApp(t *testing.T, routes map[string]string) (*httptest.Server, map[string]int) {
	t.Helper()
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		body, ok := routes[r.URL.Path]
		if !ok {
			other := r.URL.Path + "/"
			if strings.HasSuffix(r.URL.Path, "/") {
				other = strings.TrimSuffix(r.URL.Path, "/")
			}
			if _, ok := routes[other]; ok {
				w.Header().Set("Location", (&url.URL{Path: other}).EscapedPath())
				w.WriteHeader(http.StatusPermanentRedirect)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch path.Ext(r.URL.Path) {
		case ".css", ".png", ".xml":
			w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(r.URL.Path)))
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		w.Write([]byte(body))
	}))
	return srv, hits
}

func crawlFrom(t *testing.T, base, out string, paths ...string) (*crawler, string, error) {
	t.Helper()
	c := newCrawler(base, out)
	for _, p := range paths {
		c.enqueue(p, "")
	}
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	err := c.report(&report)
	return c, report.String(), err
}

// Escaped characters reach the app as written and are decoded only to name
// the file, where a static host that decodes the URL finds it. Every
// spelling of a path is fetched once.
func TestCrawlKeepsEscapes(t *testing.T) {
	srv, hits := escapedApp(t, map[string]string{
		"/": `<a href="/tags/C%23">C#</a> <a href="/tags/C%23/">C#</a>` +
			` <a href="/search/a%3Fb">a?b</a> <a href="/a%20b/">space</a> <a href="/a b/">space</a>` +
			` <a href="/caf%C3%A9/">café</a> <a href="/café/">café</a> <a href="/caf%c3%a9/">café</a>` +
			` <a href="/100%25/">100%</a> <link href="/s%20t.css">`,
		// Relative links resolve against the escaped URL that answered.
		"/tags/C#/":      `<a href="x">x</a> <a href="../node.js/">node.js</a> <a href="./">self</a>`,
		"/tags/C#/x":     `x`,
		"/tags/node.js/": `node.js`,
		"/search/a?b":    `a?b`,
		"/a b/":          `space`,
		"/café/":         `café`,
		"/100%/":         `percent`,
		"/s t.css":       `body { background: url("i%20mg.png") }`,
		"/i mg.png":      `png`,
	})
	defer srv.Close()
	out := t.TempDir()
	c, report, err := crawlFrom(t, srv.URL, out, "/")
	if err != nil {
		t.Fatalf("%v\n%s", err, report)
	}
	want := []string{
		"100%/index.html",
		"a b/index.html",
		"café/index.html",
		"i mg.png",
		"index.html",
		"s t.css",
		"search/a?b/index.html",
		"tags/C#/index.html",
		"tags/C#/x/index.html",
		"tags/node.js/index.html",
	}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
	for p, n := range hits {
		if n != 1 && p != "/tags/C#" {
			t.Errorf("%s requested %d times", p, n)
		}
	}
	if hits["/tags/C"] > 0 || hits["/search/a"] > 0 || hits["/tags/C#"] != 1 {
		t.Errorf("hits %v", hits)
	}
	if !c.seen["/tags/C%23/"] || !c.done["/tags/C%23"] {
		t.Errorf("seen %v", c.seen)
	}

	host := httptest.NewServer(http.FileServer(http.Dir(out)))
	defer host.Close()
	for p, body := range map[string]string{
		"/tags/C%23/":    "x",
		"/search/a%3Fb/": "a?b",
		"/a%20b/":        "space",
		"/caf%C3%A9/":    "café",
		"/100%25/":       "percent",
		"/i%20mg.png":    "png",
	} {
		resp, err := http.Get(host.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(got), body) {
			t.Errorf("host %s: %d %q", p, resp.StatusCode, got)
		}
	}
}

// Notes name URLs in their escaped form, files in their decoded form.
func TestCrawlNotesUseEscapedURLs(t *testing.T) {
	srv, _ := escapedApp(t, map[string]string{
		"/":           `<a href="/tags/C%23.js">C#.js</a> <a href="/missing%23">missing</a>`,
		"/tags/C#.js": `tagged`,
	})
	defer srv.Close()
	out := t.TempDir()
	_, report, err := crawlFrom(t, srv.URL, out, "/")
	if err == nil || err.Error() != "1 broken links" {
		t.Fatalf("got %v", err)
	}
	for _, line := range []string{
		"  /missing%23 -> 404 (linked from /)\n",
		"  /tags/C%23.js -> tags/C#.js/index.html\n",
	} {
		if !strings.Contains(report, line) {
			t.Errorf("report lacks %q:\n%s", line, report)
		}
	}
}

// A redirect other than a trailing slash keeps escapes in both paths.
func TestCrawlRedirectKeepsEscapes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/old/C%23":
			http.Redirect(w, r, "/new/C%23", http.StatusFound)
		case "/new/C%23":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`new`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	out := t.TempDir()
	_, report, err := crawlFrom(t, srv.URL, out, "/old/C%23")
	if err != nil {
		t.Fatalf("%v\n%s", err, report)
	}
	want := []string{"new/C#/index.html", "old/C#/index.html"}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
}

// No file name can hold a slash, and a host either 404s on %2F or reads it as
// a folder, so the export fails and names the URL.
func TestCrawlFailsOnEscapedSlash(t *testing.T) {
	srv, hits := escapedApp(t, map[string]string{
		"/":          `<a href="/files/a%2Fb">a/b</a>`,
		"/files/a/b": `a/b`, // where Dram routes /files/a%2Fb
	})
	defer srv.Close()
	out := t.TempDir()
	_, report, err := crawlFrom(t, srv.URL, out, "/")
	if err == nil || err.Error() != "1 URLs with %2F" {
		t.Fatalf("got %v\n%s", err, report)
	}
	if !strings.Contains(report, "can't serve (%2F, an escaped slash, inside a segment):\n  /files/a%2Fb\n") {
		t.Errorf("report:\n%s", report)
	}
	if got := listFiles(t, out); !slices.Equal(got, []string{"index.html"}) {
		t.Errorf("files %q", got)
	}
	if hits["/files/a/b"] != 1 {
		t.Errorf("hits %v", hits)
	}
}

// Dot segments, escaped or not, can't lead out of the output directory.
func TestCrawlStaysInOutputDir(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			w.Write([]byte(`<a href="/a/%2E%2E/%2E%2E/%2E%2E/up1">1</a> <a href="../../up2">2</a>` +
				` <a href="/%2e%2e/%2e%2e/up3">3</a> <a href="/x/%2E%2E%2Fup4">4</a> <a href="/..%5Cup5">5</a>`))
			return
		}
		w.Write([]byte(r.URL.EscapedPath()))
	}))
	defer srv.Close()
	parent := t.TempDir()
	out := filepath.Join(parent, "out")
	c, report, err := crawlFrom(t, srv.URL, out, "/")
	unwritable := "1 URLs with %2F"
	want := []string{"..\\up5/index.html", "index.html", "up1/index.html", "up2/index.html", "up3/index.html"}
	if filepath.Separator == '\\' {
		// A backslash is a separator on Windows: /..%5Cup5 is unwritable too.
		unwritable = "2 URLs with %2F"
		want = slices.Delete(want, 0, 1)
	}
	if err == nil || err.Error() != unwritable || !strings.Contains(report, "/x/..%2Fup4") {
		t.Fatalf("got %v\n%s", err, report)
	}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 1 {
		t.Errorf("parent has %d entries", len(entries))
	}
	// write cleans a path that isn't canonical too.
	if fresh, err := c.write("/../../../up6", true, []byte("6")); !fresh || err != nil {
		t.Fatal(fresh, err)
	}
	if _, err := os.Stat(filepath.Join(out, "up6", "index.html")); err != nil {
		t.Error(err)
	}
}

// Two URLs for one file are an alias when the content is the same, and fail
// the export, naming both, when it differs.
func TestCrawlCollisions(t *testing.T) {
	srv, _ := escapedApp(t, map[string]string{
		"/": `<a href="/x">x</a> <a href="/x/">x/</a> <a href="/a.b">a.b</a> <a href="/a.b/">a.b/</a>` +
			` <a href="/same/">same</a> <a href="/same/index.html">same</a> <a href="/same">same</a>`,
		"/x":               `x without slash`,
		"/x/":              `x with slash`,
		"/a.b":             `a.b without slash`,
		"/a.b/":            `a.b with slash`,
		"/same/":           `same`,
		"/same/index.html": `same`,
	})
	defer srv.Close()
	out := t.TempDir()
	c, report, err := crawlFrom(t, srv.URL, out, "/")
	if err == nil || err.Error() != "2 colliding URLs" {
		t.Fatalf("got %v\n%s", err, report)
	}
	for _, line := range []string{
		"URLs written to the same file with different content:\n",
		"  /x and /x/ -> x/index.html\n",
		"  /a.b and /a.b/ -> a.b/index.html\n",
	} {
		if !strings.Contains(report, line) {
			t.Errorf("report lacks %q:\n%s", line, report)
		}
	}
	if strings.Contains(report, "/same") {
		t.Errorf("alias reported:\n%s", report)
	}
	// /same redirects to /same/, written once; /same/index.html is an alias.
	if c.pages != 4 {
		t.Errorf("pages %d", c.pages)
	}
}

// The blog's pattern: slash-canonical routes, tags with dots, links to both
// slash forms, a feed, and an HTML 404. Nothing collides.
func TestCrawlBlogPattern(t *testing.T) {
	srv, _ := escapedApp(t, map[string]string{
		"/": `<a href="/blog/hello/">Hello</a> <a href="/blog/hello">Hello</a> <a href="/tags/">Tags</a>` +
			` <a href="/feed.xml">RSS</a>`,
		"/blog/hello/":   `<a href="/tags/node.js/">node.js</a> <a href="/tags/c%2B%2B/">c++</a> <a href="../../">Home</a>`,
		"/tags/":         `<a href="node.js/">node.js</a> <a href="/tags/node.js">node.js</a> <a href="c++/">c++</a>`,
		"/tags/node.js/": `<a href="/blog/hello/">Hello</a>`,
		"/tags/c++/":     `<a href="/blog/hello/">Hello</a>`,
		"/feed.xml":      `<rss/>`,
	})
	defer srv.Close()
	out := t.TempDir()
	c, report, err := crawlFrom(t, srv.URL, out, "/")
	if err != nil {
		t.Fatalf("%v\n%s", err, report)
	}
	want := []string{
		"blog/hello/index.html",
		"feed.xml",
		"index.html",
		"tags/c++/index.html",
		"tags/index.html",
		"tags/node.js/index.html",
	}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
	if c.pages != 5 || c.files != 1 || len(c.folders) != 0 {
		t.Errorf("pages %d, folders %q\n%s", c.pages, c.folders, report)
	}
}

// Files in public/ are requested by their escaped URLs.
func TestEnqueuePublicEscapes(t *testing.T) {
	public := t.TempDir()
	names := []string{"C#.txt", "a b.txt", "café.txt", "100%.txt", "q?.txt", "sub/x y.css", ".hidden"}
	for _, name := range names {
		os.MkdirAll(filepath.Join(public, filepath.Dir(name)), 0o755)
		os.WriteFile(filepath.Join(public, name), []byte(name), 0o644)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(public)))
	defer srv.Close()
	out := t.TempDir()
	c := newCrawler(srv.URL, out)
	c.enqueuePublic(public)
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := c.report(&report); err != nil {
		t.Fatalf("%v\n%s", err, report.String())
	}
	want := []string{"100%.txt", "C#.txt", "a b.txt", "café.txt", "q?.txt", "sub/x y.css"}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
	for _, name := range want {
		if got, _ := os.ReadFile(filepath.Join(out, name)); string(got) != name {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A path starting with // is a path, not a host, when links on it resolve.
func TestCrawlDoubleSlashPath(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "//a/" {
			w.Write([]byte(`<a href="x%23">x</a>`))
		}
	}))
	defer srv.Close()
	_, report, err := crawlFrom(t, srv.URL, t.TempDir(), "//a/")
	if err != nil {
		t.Fatalf("%v\n%s", err, report)
	}
	if !slices.Equal(hits, []string{"//a/", "//a/x%23", "/__dope_export_missing__"}) {
		t.Errorf("hits %q", hits)
	}
}

// A bundle with the generated client inside is reported as needing the
// server; other scripts aren't.
func TestCrawlReportsBundledClient(t *testing.T) {
	dist := t.TempDir()
	os.MkdirAll(filepath.Join(dist, "assets"), 0o755)
	os.WriteFile(filepath.Join(dist, "index.html"), []byte(`<script type="module" src="/assets/index-a1.js"></script>`), 0o644)
	os.WriteFile(filepath.Join(dist, "assets", "index-a1.js"), []byte(`import"./rpc-b2.js";`), 0o644)
	os.WriteFile(filepath.Join(dist, "assets", "rpc-b2.js"), []byte(`let s={baseUrl:"/_rpc",fetch:f};`), 0o644)
	os.WriteFile(filepath.Join(dist, "assets", "lazy-c3.js"), []byte(`export const x="/_rpc/notes";`), 0o644)
	srv := httptest.NewServer(http.FileServer(http.Dir(dist)))
	defer srv.Close()
	c := newCrawler(srv.URL, t.TempDir())
	c.enqueue("/", "")
	c.enqueuePublic(dist)
	if err := c.crawl(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/assets/rpc-b2.js: RPC client"}; !slices.Equal(c.dynamic, want) {
		t.Errorf("needs the server: %q, want %q", c.dynamic, want)
	}
}

func TestCrawlReportsLiveHTMLNotCodeSamples(t *testing.T) {
	pages := map[string]string{
		"/": `<pre><code>@post('/todos')
import {todos} from "/_dope/rpc.js";
fetch('/_rpc/todos')
&lt;script src=&quot;/_dope/rpc.js&quot;&gt;&lt;/script&gt;</code></pre>
<!-- <button data-on:click="@post('/todos')"> -->
<textarea><script type="module">import '/_dope/rpc.js';</script></textarea>
<div title="@get('/todos')"></div>
<script type="application/json">{"import":"/_dope/rpc.js"}</script>
<script type="module">
// import '/_dope/rpc.js';
const example = "import '/_dope/rpc.js'";
loader . import('/_dope/rpc.js');
</script>
<a href="/live/">Live page</a>`,
		"/live/": `<button DATA-ON:click='&#64;post("/todos")'>Save</button>
<script type="module">import {todos} from "../_dope/rpc.js?v=1";</script>`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := pages[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c, report, err := crawlFrom(t, srv.URL, t.TempDir(), "/")
	if err != nil {
		t.Fatalf("%v\n%s", err, report)
	}
	if want := []string{"/live/: Datastar backend actions, RPC client"}; !slices.Equal(c.dynamic, want) {
		t.Errorf("needs the server: %q, want %q", c.dynamic, want)
	}
}

func TestHTMLServerCallsRPCLoading(t *testing.T) {
	for _, markup := range []string{
		`<script type=module src=/_dope/rpc.js></script>`,
		`<script type=module>import '/_dope/rpc.js';</script>`,
		`<script type=module>const rpc = await import(/* comment */ '/_dope/rpc.js');</script>`,
		`<script type=module>import /* comment */ '/_dope/rpc.js';</script>`,
		`<link rel="preload MODULEPRELOAD" href="/_dope/rpc.js?v=1">`,
	} {
		if got := htmlServerCalls([]byte(markup), "/"); !slices.Equal(got, []string{"RPC client"}) {
			t.Errorf("%s: got %q, want RPC client", markup, got)
		}
	}
}

func TestHTMLServerCallsUsesDocumentBase(t *testing.T) {
	for _, tc := range []struct {
		page, markup string
		warn         bool
	}{
		{"/docs/", `<base href="/"><script type=module>import './_dope/rpc.js';</script>`, true},
		{"/", `<base href="/assets/"><base href="/"><script src="./_dope/rpc.js"></script>`, false},
		{"/", `<base href="https://elsewhere.example/"><link rel=modulepreload href="/_dope/rpc.js">`, false},
	} {
		if got := htmlServerCalls([]byte(tc.markup), tc.page); (len(got) > 0) != tc.warn {
			t.Errorf("%s: %q: got %q, want RPC warning: %t", tc.page, tc.markup, got, tc.warn)
		}
	}
}
