package intel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseSEOPage(t *testing.T) {
	page := `<html lang="en"><head><title>Example &amp; Co</title>
<meta name="description" content="A test site">
<meta content="summary_large_image" name="twitter:card">
<meta property="og:title" content="OG Title">
<meta property="og:image" content="https://example.com/og.png">
<link rel="canonical" href="https://example.com/">
<meta name="robots" content="index,follow"></head>
<body><h1>One</h1><h1>Two</h1></body></html>`
	out := parseSEOPage(page)
	if out.Title != "Example & Co" {
		t.Fatalf("title: %q", out.Title)
	}
	if out.Description != "A test site" || out.OGTitle != "OG Title" || out.OGImage != "https://example.com/og.png" {
		t.Fatalf("meta: %+v", out)
	}
	if out.TwitterCard != "summary_large_image" {
		t.Fatalf("twitter (reversed attr order): %q", out.TwitterCard)
	}
	if out.Canonical != "https://example.com/" || out.Lang != "en" || out.H1Count != 2 || out.RobotsMeta != "index,follow" {
		t.Fatalf("canonical/lang/h1/robots: %+v", out)
	}
	if empty := parseSEOPage("<html></html>"); empty.Title != "" || empty.H1Count != 0 {
		t.Fatalf("empty page: %+v", empty)
	}
}

func TestLookupSEOFollowsFinalOriginAndDeclaredSitemap(t *testing.T) {
	final := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/landing":
			_, _ = io.WriteString(w, `<html lang=en><head><title>Welcome</title>
<meta name=description content='A &amp; B'>
<meta content=/cover.png property=og:image>
<link href=/canonical rel="alternate canonical"></head><body>
<!-- <h1>comment</h1> --><script>const text = "<h1>"</script><h1>Real title</h1></body></html>`)
		case "/robots.txt":
			_, _ = io.WriteString(w, "User-agent: *\nSitemap: /maps/index.xml\n")
		case "/maps/index.xml":
			_, _ = io.WriteString(w, `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<sitemap><loc>https://example.com/first.xml</loc></sitemap>
<sitemap><loc>https://example.com/second.xml</loc></sitemap>
</sitemapindex>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer final.Close()
	start := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL+"/landing", http.StatusFound)
	}))
	defer start.Close()

	// httptest TLS servers share the same test CA.
	out, err := LookupSEO(t.Context(), start.Client(), strings.TrimPrefix(start.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	if out.FinalURL != final.URL+"/landing" || out.SitemapURL != final.URL+"/maps/index.xml" ||
		out.SitemapValid == nil || !*out.SitemapValid || !out.SitemapIsIndex || out.SitemapURLs != 2 {
		t.Fatalf("unexpected crawl metadata: %+v", out)
	}
	if out.Description != "A & B" || out.OGImage != final.URL+"/cover.png" || out.Canonical != final.URL+"/canonical" || out.H1Count != 1 {
		t.Fatalf("unexpected page metadata: %+v", out)
	}
}

func TestParseSitemapRejectsInvalidDocuments(t *testing.T) {
	for _, raw := range []string{"<html/>", "<urlset><url>", "<urlset/><urlset/>"} {
		if _, _, valid := parseSitemap(raw); valid {
			t.Fatalf("accepted invalid sitemap %q", raw)
		}
	}
}
