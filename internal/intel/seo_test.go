package intel

import "testing"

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
