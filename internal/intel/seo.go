package intel

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

var (
	titlePattern     = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	langPattern      = regexp.MustCompile(`(?i)<html[^>]*\blang=["']([^"']+)["']`)
	canonicalPattern = regexp.MustCompile(`(?is)<link[^>]+href=["']([^"']*)["'][^>]*\brel=["']canonical["']|<link[^>]+rel=["']canonical["'][^>]*href=["']([^"']*)["']`)
	tagStripPattern  = regexp.MustCompile(`(?s)<[^>]+>`)
)

func metaContent(page, key string, property bool) string {
	attr := "name"
	if property {
		attr = "property"
	}
	patterns := []string{
		`(?is)<meta[^>]+` + attr + `=["']` + regexp.QuoteMeta(key) + `["'][^>]+content=["']([^"']*)["']`,
		`(?is)<meta[^>]+content=["']([^"']*)["'][^>]+` + attr + `=["']` + regexp.QuoteMeta(key) + `["']`,
	}
	for _, pattern := range patterns {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(page); len(m) == 2 {
			return strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	return ""
}

// parseSEOPage extracts homepage metadata. It is deliberately regex-based:
// the snapshot only needs head metadata, not a DOM.
func parseSEOPage(page string) SEOData {
	var out SEOData
	if m := titlePattern.FindStringSubmatch(page); len(m) == 2 {
		out.Title = strings.TrimSpace(html.UnescapeString(tagStripPattern.ReplaceAllString(m[1], "")))
	}
	out.Description = metaContent(page, "description", false)
	out.RobotsMeta = metaContent(page, "robots", false)
	out.OGTitle = metaContent(page, "og:title", true)
	out.OGDescription = metaContent(page, "og:description", true)
	out.OGImage = metaContent(page, "og:image", true)
	out.TwitterCard = metaContent(page, "twitter:card", false)
	if m := langPattern.FindStringSubmatch(page); len(m) == 2 {
		out.Lang = m[1]
	}
	if m := canonicalPattern.FindStringSubmatch(page); len(m) == 3 {
		out.Canonical = strings.TrimSpace(m[1] + m[2])
	}
	out.H1Count = strings.Count(strings.ToLower(page), "<h1")
	return out
}

// LookupSEO fetches the homepage, robots.txt and sitemap.xml for a host.
func LookupSEO(ctx context.Context, client *http.Client, host string) (SEOData, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	base := "https://" + host
	out := SEOData{URL: base, FinalURL: base}
	page, status, err := fetchText(ctx, client, base, 512<<10)
	if err != nil {
		return out, fmt.Errorf("fetch homepage: %w", err)
	}
	out.StatusCode = status
	out = mergeSEO(out, parseSEOPage(page))
	if data, status, err := fetchText(ctx, client, base+"/robots.txt", 64<<10); err == nil {
		out.RobotsStatus = status
		out.RobotsSnippet = strings.TrimSpace(data)
		if len(out.RobotsSnippet) > 1200 {
			out.RobotsSnippet = out.RobotsSnippet[:1200]
		}
	}
	if data, status, err := fetchText(ctx, client, base+"/sitemap.xml", 1<<20); err == nil {
		out.SitemapStatus = status
		lower := strings.ToLower(data)
		out.SitemapIsIndex = strings.Contains(lower, "<sitemapindex")
		if out.SitemapIsIndex {
			out.SitemapURLs = strings.Count(lower, "<sitemap>")
		} else {
			out.SitemapURLs = strings.Count(lower, "<url>") + strings.Count(lower, "<url ")
		}
	}
	return out, nil
}

func mergeSEO(base, parsed SEOData) SEOData {
	base.Title = parsed.Title
	base.Description = parsed.Description
	base.Canonical = parsed.Canonical
	base.RobotsMeta = parsed.RobotsMeta
	base.OGTitle = parsed.OGTitle
	base.OGDescription = parsed.OGDescription
	base.OGImage = parsed.OGImage
	base.TwitterCard = parsed.TwitterCard
	base.Lang = parsed.Lang
	base.H1Count = parsed.H1Count
	return base
}
