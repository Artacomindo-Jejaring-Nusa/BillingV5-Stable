package mailer

import (
	"bytes"
	"crypto/tls"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net"
	"net/smtp"
	"strings"
	"time"

	"billing-backend/config"
	"billing-backend/pkg/logger"
)

//go:embed artacom-logo.png
var artacomLogoBytes []byte

// BuildBrandedHTML renders a responsive HTML email with the embedded Artacom header logo.
func BuildBrandedHTML(title, bodyHTML, ctaLabel, ctaURL string) string {
	escapedTitle := html.EscapeString(strings.TrimSpace(title))
	ctaBlock := ""
	if strings.TrimSpace(ctaLabel) != "" && strings.TrimSpace(ctaURL) != "" {
		ctaBlock = fmt.Sprintf(`
			<div style="margin-top:24px;text-align:center;">
				<a href="%s" target="_blank" rel="noopener noreferrer"
				   style="display:inline-block;padding:12px 24px;background:linear-gradient(90deg,#0F2A8F,#1E4FD8);color:#ffffff;text-decoration:none;font-weight:600;font-size:14px;border-radius:8px;">
					%s
				</a>
			</div>`, html.EscapeString(strings.TrimSpace(ctaURL)), html.EscapeString(strings.TrimSpace(ctaLabel)))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8" /><meta name="viewport" content="width=device-width,initial-scale=1.0" /></head>
<body style="margin:0;padding:0;background-color:#f4f6fb;font-family:Arial,Helvetica,sans-serif;color:#0f172a;">
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="background-color:#f4f6fb;padding:28px 12px;">
    <tr>
      <td align="center">
        <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="max-width:600px;background-color:#ffffff;border-radius:14px;overflow:hidden;border:1px solid #e2e8f0;">
          <tr>
            <td style="padding:24px 28px 16px;text-align:center;border-bottom:1px solid #f1f5f9;background-color:#ffffff;">
              <img src="cid:artacom-logo" alt="Artacom" style="height:56px;width:auto;display:inline-block;" />
            </td>
          </tr>
          <tr>
            <td style="padding:28px;">
              <h2 style="margin:0 0 14px;font-size:20px;line-height:1.35;color:#0F2A8F;">%s</h2>
              <div style="font-size:14px;line-height:1.7;color:#334155;">%s</div>
              %s
            </td>
          </tr>
          <tr>
            <td style="padding:18px 28px;background-color:#f8fafc;border-top:1px solid #e2e8f0;text-align:center;font-size:12px;color:#64748b;">
              <p style="margin:0 0 4px;">Email ini dikirim otomatis oleh sistem, mohon tidak membalas ke alamat ini.</p>
              <p style="margin:0;">&copy; PT. Artacomindo Jejaring Nusa &bull; <a href="https://www.ajnusa.com" style="color:#1E4FD8;text-decoration:none;">www.ajnusa.com</a> &bull; <a href="https://www.jelantik.com" style="color:#1E4FD8;text-decoration:none;">www.jelantik.com</a></p>
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`, escapedTitle, bodyHTML, ctaBlock)
}

func buildMIMEMessage(fromName, fromEmail, to, subject, htmlBody string) []byte {
	boundary := fmt.Sprintf("=_Part_%d", time.Now().UnixNano())
	var buf bytes.Buffer

	buf.WriteString(fmt.Sprintf("From: %s <%s>\r\n", fromName, fromEmail))
	buf.WriteString(fmt.Sprintf("To: %s\r\n", to))
	buf.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString(fmt.Sprintf("Content-Type: multipart/related; boundary=\"%s\"\r\n\r\n", boundary))

	// HTML Part
	buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	buf.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n")
	buf.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	buf.WriteString(wrapBase64(base64.StdEncoding.EncodeToString([]byte(htmlBody))))
	buf.WriteString("\r\n")

	// Embedded Logo Part (CID)
	if len(artacomLogoBytes) > 0 {
		buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
		buf.WriteString("Content-Type: image/png; name=\"artacom-logo.png\"\r\n")
		buf.WriteString("Content-Transfer-Encoding: base64\r\n")
		buf.WriteString("Content-ID: <artacom-logo>\r\n")
		buf.WriteString("Content-Disposition: inline; filename=\"artacom-logo.png\"\r\n\r\n")
		buf.WriteString(wrapBase64(base64.StdEncoding.EncodeToString(artacomLogoBytes)))
		buf.WriteString("\r\n")
	}

	buf.WriteString(fmt.Sprintf("--%s--\r\n", boundary))
	return buf.Bytes()
}

func wrapBase64(encoded string) string {
	var out strings.Builder
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		out.WriteString(encoded[i:end])
		out.WriteString("\r\n")
	}
	return out.String()
}

// SendEmail sends a branded HTML email via SMTP SSL/TLS (port 465) or STARTTLS (587).
func SendEmail(cfg *config.Config, to, subject, title, bodyHTML, ctaLabel, ctaURL string) error {
	if cfg == nil || strings.TrimSpace(cfg.SMTPHost) == "" || strings.TrimSpace(cfg.SMTPUser) == "" || strings.TrimSpace(cfg.SMTPPassword) == "" {
		return errors.New("konfigurasi SMTP belum lengkap (SMTP_HOST, SMTP_USER, SMTP_PASSWORD)")
	}

	port := cfg.SMTPPort
	if port <= 0 {
		port = 465
	}
	fromName := strings.TrimSpace(cfg.SMTPFromName)
	if fromName == "" {
		fromName = "Portal Ajnusa"
	}

	htmlContent := BuildBrandedHTML(title, bodyHTML, ctaLabel, ctaURL)
	msg := buildMIMEMessage(fromName, cfg.SMTPUser, to, subject, htmlContent)

	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, port)
	auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPassword, cfg.SMTPHost)
	tlsConfig := &tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}

	if port == 465 {
		dialer := &net.Dialer{Timeout: 15 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
		if err != nil {
			return fmt.Errorf("gagal koneksi TLS ke SMTP %s: %w", addr, err)
		}
		defer conn.Close()

		client, err := smtp.NewClient(conn, cfg.SMTPHost)
		if err != nil {
			return fmt.Errorf("gagal membuat SMTP client: %w", err)
		}
		defer client.Close()

		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("autentikasi SMTP gagal: %w", err)
		}
		if err := client.Mail(cfg.SMTPUser); err != nil {
			return err
		}
		if err := client.Rcpt(to); err != nil {
			return err
		}
		w, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write(msg); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		return client.Quit()
	}

	return smtp.SendMail(addr, auth, cfg.SMTPUser, []string{to}, msg)
}

// SendBulkEmails dispatches branded emails sequentially with a small delay to respect SMTP rate limits.
func SendBulkEmails(cfg *config.Config, recipients []string, subject, title, bodyHTML, ctaLabel, ctaURL string) {
	sent := 0
	failed := 0
	for _, recipient := range recipients {
		if err := SendEmail(cfg, recipient, subject, title, bodyHTML, ctaLabel, ctaURL); err != nil {
			failed++
			logger.Warn("[Mailer] Gagal mengirim email ke %s: %v", recipient, err)
		} else {
			sent++
		}
		time.Sleep(200 * time.Millisecond)
	}
	logger.Info("[Mailer] Pengiriman email selesai: %d berhasil, %d gagal (total %d)", sent, failed, len(recipients))
}
