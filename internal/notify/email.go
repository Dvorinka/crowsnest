package notify

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
)

//go:embed email_template.html
var emailTemplateSource string

var emailTemplate = template.Must(template.New("pennant-email").Parse(emailTemplateSource))

type emailTemplateData struct {
	Subject string
	Body    string
}

func renderEmailHTML(subject, body string) (string, error) {
	var html bytes.Buffer
	if err := emailTemplate.Execute(&html, emailTemplateData{Subject: subject, Body: body}); err != nil {
		return "", fmt.Errorf("render email template: %w", err)
	}
	return html.String(), nil
}

// buildEmailMessage keeps the original plain-text body as a fallback and adds
// an escaped, email-client-safe Pennant HTML alternative.
func buildEmailMessage(from, to, subject, body string) (string, error) {
	renderedHTML, err := renderEmailHTML(subject, body)
	if err != nil {
		return "", err
	}

	var message bytes.Buffer
	fmt.Fprintf(&message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n", from, to, sanitizeHeader(subject))
	writer := multipart.NewWriter(&message)
	contentType := mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": writer.Boundary()})
	fmt.Fprintf(&message, "Content-Type: %s\r\n\r\n", contentType)

	plainHeader := textproto.MIMEHeader{}
	plainHeader.Set("Content-Type", "text/plain; charset=utf-8")
	plainHeader.Set("Content-Transfer-Encoding", "8bit")
	plain, err := writer.CreatePart(plainHeader)
	if err != nil {
		return "", fmt.Errorf("create plain-text email part: %w", err)
	}
	if _, err := io.WriteString(plain, body); err != nil {
		return "", fmt.Errorf("write plain-text email part: %w", err)
	}

	htmlHeader := textproto.MIMEHeader{}
	htmlHeader.Set("Content-Type", "text/html; charset=utf-8")
	htmlHeader.Set("Content-Transfer-Encoding", "8bit")
	htmlPart, err := writer.CreatePart(htmlHeader)
	if err != nil {
		return "", fmt.Errorf("create HTML email part: %w", err)
	}
	if _, err := io.WriteString(htmlPart, renderedHTML); err != nil {
		return "", fmt.Errorf("write HTML email part: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("close email MIME message: %w", err)
	}
	message.WriteString("\r\n")
	return message.String(), nil
}
