package intel

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func parseSEOPage(page string) SEOData {
	var out SEOData
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return out
	}
	fields := map[string]*string{
		"description": &out.Description, "robots": &out.RobotsMeta,
		"og:title": &out.OGTitle, "og:description": &out.OGDescription, "og:image": &out.OGImage,
		"twitter:card": &out.TwitterCard,
	}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, head bool) {
		if n.Type == html.ElementNode {
			head = head || n.Data == "head"
			if n.Data == "h1" {
				out.H1Count++
			}
			if n.Data == "html" {
				out.Lang = seoAttr(n, "lang")
			}
			if head {
				switch n.Data {
				case "title":
					if out.Title == "" && n.FirstChild != nil {
						out.Title = strings.TrimSpace(n.FirstChild.Data)
					}
				case "link":
					for _, rel := range strings.Fields(strings.ToLower(seoAttr(n, "rel"))) {
						if rel == "canonical" && out.Canonical == "" {
							out.Canonical = seoAttr(n, "href")
						}
					}
				case "meta":
					key := seoAttr(n, "property")
					if key == "" {
						key = seoAttr(n, "name")
					}
					field := fields[strings.ToLower(key)]
					if field != nil && *field == "" {
						*field = seoAttr(n, "content")
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, head)
		}
	}
	walk(doc, false)
	return out
}

func seoAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name && a.Namespace == "" {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func fetchSEO(ctx context.Context, client *http.Client, target string, limit int64) (string, *url.URL, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", nil, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(body)) > limit {
		return "", resp.Request.URL, resp.StatusCode, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return string(body), resp.Request.URL, resp.StatusCode, err
}

// LookupSEO fetches metadata and crawl files from the homepage's final origin.
func LookupSEO(ctx context.Context, client *http.Client, host string) (SEOData, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	base := "https://" + host
	page, final, status, err := fetchSEO(ctx, client, base, 512<<10)
	if err != nil {
		return SEOData{}, fmt.Errorf("fetch homepage: %w", err)
	}
	if status < 200 || status >= 300 {
		return SEOData{}, fmt.Errorf("homepage returned HTTP %d", status)
	}
	out := parseSEOPage(page)
	out.URL, out.FinalURL, out.StatusCode = base, final.String(), status
	out.Canonical = resolveSEOURL(final, out.Canonical)
	out.OGImage = resolveSEOURL(final, out.OGImage)
	origin := (&url.URL{Scheme: final.Scheme, Host: final.Host}).String()
	sitemap := origin + "/sitemap.xml"
	robots, _, status, err := fetchSEO(ctx, client, origin+"/robots.txt", 64<<10)
	out.RobotsStatus = status
	if err == nil && status == http.StatusOK {
		out.RobotsSnippet = strings.TrimSpace(robots)
		if len(out.RobotsSnippet) > 1200 {
			end := 1200
			for !utf8.RuneStart(out.RobotsSnippet[end]) {
				end--
			}
			out.RobotsSnippet = out.RobotsSnippet[:end]
		}
		for _, line := range strings.Split(robots, "\n") {
			key, value, ok := strings.Cut(line, ":")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "sitemap") {
				continue
			}
			value, _, _ = strings.Cut(value, "#")
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			u, err := final.Parse(value)
			if err == nil && u.User == nil && u.Scheme == final.Scheme && strings.EqualFold(u.Host, final.Host) && u.Path != "" {
				sitemap = u.String()
				break
			}
		}
	}
	out.SitemapURL = sitemap
	data, _, status, err := fetchSEO(ctx, client, sitemap, 1<<20)
	out.SitemapStatus = status
	valid := false
	if err == nil && status == http.StatusOK {
		out.SitemapURLs, out.SitemapIsIndex, valid = parseSitemap(data)
	}
	out.SitemapValid = &valid
	return out, nil
}

func resolveSEOURL(base *url.URL, value string) string {
	if value == "" {
		return ""
	}
	u, err := base.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return u.String()
}

func parseSitemap(data string) (count int, isIndex, valid bool) {
	decoder := xml.NewDecoder(strings.NewReader(data))
	depth := 0
	entry := ""
	for {
		token, err := decoder.Token()
		if err == io.EOF && depth == 0 && entry != "" {
			return count, isIndex, true
		}
		if err != nil {
			return 0, false, false
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch depth {
			case 0:
				if entry != "" {
					return 0, false, false
				}
				switch t.Name.Local {
				case "urlset":
					entry = "url"
				case "sitemapindex":
					entry, isIndex = "sitemap", true
				default:
					return 0, false, false
				}
			case 1:
				if t.Name.Local == entry {
					count++
				}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(t)) != "" {
				return 0, false, false
			}
		}
	}
}
