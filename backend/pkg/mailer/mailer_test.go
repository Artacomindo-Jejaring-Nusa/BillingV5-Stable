package mailer

import (
	"strings"
	"testing"
)

func TestBuildBrandedHTMLAndMIME(t *testing.T) {
	htmlBody := BuildBrandedHTML(
		"Update Aplikasi Portal Ajnusa",
		"<p>Versi terbaru kini tersedia.</p>",
		"Update Sekarang",
		"https://www.jelantik.com",
	)

	if !strings.Contains(htmlBody, `src="cid:artacom-logo"`) {
		t.Fatal("expected embedded cid:artacom-logo in HTML")
	}
	if !strings.Contains(htmlBody, "Update Aplikasi Portal Ajnusa") {
		t.Fatal("expected title in HTML")
	}
	if !strings.Contains(htmlBody, "https://www.jelantik.com") {
		t.Fatal("expected CTA URL in HTML")
	}

	raw := string(buildMIMEMessage("Artacom", "no-reply@ajnusa.com", "user@example.com", "Test Subject", htmlBody))
	if !strings.Contains(raw, "Content-Type: multipart/related") {
		t.Fatal("expected multipart/related MIME header")
	}
	if !strings.Contains(raw, "Content-ID: <artacom-logo>") {
		t.Fatal("expected Content-ID: <artacom-logo> inline image part")
	}
}
