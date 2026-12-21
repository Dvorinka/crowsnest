package notify

import (
	"io"
	"mime"
	"mime/multipart"
	"strings"
	"testing"
)

func emailParts(t *testing.T, message string) (string, string, string) {
	t.Helper()
	sections := strings.SplitN(message, "\r\n\r\n", 2)
	if len(sections) != 2 {
		t.Fatalf("email has no header/body separator: %q", message)
	}
	headers := sections[0]
	var contentType string
	for _, line := range strings.Split(headers, "\r\n") {
		if strings.HasPrefix(line, "Content-Type:") {
			contentType = strings.TrimSpace(strings.TrimPrefix(line, "Content-Type:"))
		}
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("parse Content-Type %q: %v", contentType, err)
	}
	if mediaType != "multipart/alternative" {
		t.Fatalf("media type = %q, want multipart/alternative", mediaType)
	}
	reader := multipart.NewReader(strings.NewReader(sections[1]), params["boundary"])
	var parts []string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read MIME part: %v", err)
		}
		body, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read MIME body: %v", err)
		}
		parts = append(parts, string(body))
	}
	if len(parts) != 2 {
		t.Fatalf("MIME part count = %d, want 2", len(parts))
	}
	return headers, parts[0], parts[1]
}

func TestBuildEmailMessagePreservesTextAndEscapesHTML(t *testing.T) {
	body := "Example <script>alert('x')</script>\nSecond line & more"
	message, err := buildEmailMessage("from@example.com", "to@example.com", "Monitor down", body)
	if err != nil {
		t.Fatal(err)
	}
	headers, plain, html := emailParts(t, message)
	if plain != body {
		t.Fatalf("plain-text part changed:\n got %q\nwant %q", plain, body)
	}
	if !strings.Contains(headers, "Subject: Monitor down\r\n") {
		t.Fatalf("subject header missing: %q", headers)
	}
	for _, want := range []string{
		"crowsnest",
		"Monitor down",
		"&lt;script&gt;",
		"Second line &amp; more",
		"white-space:pre-line",
		"#22c55e",
		"#101411",
		`role="presentation"`,
		`lang="en"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML part missing %q: %s", want, html)
		}
	}
	if strings.Contains(html, "<script>") {
		t.Fatalf("HTML part contains an unescaped script: %s", html)
	}
}

func TestBuildEmailMessageHandlesUnicodeAndEmptyBody(t *testing.T) {
	for _, body := range []string{"", "Přehled\n\nHotovo"} {
		message, err := buildEmailMessage("from@example.com", "to@example.com", "Stav", body)
		if err != nil {
			t.Fatal(err)
		}
		_, plain, html := emailParts(t, message)
		if plain != body {
			t.Fatalf("plain-text part = %q, want %q", plain, body)
		}
		if body != "" && !strings.Contains(html, "Přehled") {
			t.Fatalf("HTML part lost Unicode text: %s", html)
		}
	}
}

func TestBuildEmailMessageSanitizesSubjectHeader(t *testing.T) {
	message, err := buildEmailMessage("from@example.com", "to@example.com", "Down\r\nBcc: attacker@example.com", "body")
	if err != nil {
		t.Fatal(err)
	}
	headers, _, _ := emailParts(t, message)
	if strings.Contains(headers, "\r\nBcc:") || !strings.Contains(headers, "Subject: Down  Bcc: attacker@example.com\r\n") {
		t.Fatalf("subject was not sanitized into one header: %q", headers)
	}
}
