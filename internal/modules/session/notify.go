package session

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/mailer"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/whatsapp"
)

// ResetNotice is what a user needs to finish a password reset.
type ResetNotice struct {
	Email      string
	Name       string
	TenantCode string // empty for a platform admin
	Token      string
	ExpiresAt  time.Time
}

// Notifier delivers the reset token to the user. MailNotifier is the SMTP implementation; a project may replace
// it (SMS, push). It must never log the token in production.
type Notifier interface {
	PasswordReset(ctx context.Context, n ResetNotice) error
}

// MailNotifier sends the reset e-mail.
type MailNotifier struct {
	mail    mailer.Mailer
	appName string
	linkTpl string
	now     func() time.Time
}

// NewMailNotifier creates the notifier. linkTemplate is the page of your front end that takes the token, with the
// placeholders {token} and {tenant}, for example "https://{tenant}.example.com/reset-password?token={token}".
// Empty means the e-mail contains the token itself, to paste in the app.
func NewMailNotifier(m mailer.Mailer, appName, linkTemplate string) (*MailNotifier, error) {
	if m == nil {
		return nil, errors.New("session: a mailer is required")
	}
	if strings.TrimSpace(appName) == "" {
		appName = "the application"
	}
	if linkTemplate != "" {
		u, err := url.Parse(strings.NewReplacer("{token}", "x", "{tenant}", "x").Replace(linkTemplate))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, errors.New("session: the reset link template must be an http(s) URL")
		}
	}
	return &MailNotifier{mail: m, appName: appName, linkTpl: linkTemplate, now: time.Now}, nil
}

func (n *MailNotifier) PasswordReset(ctx context.Context, in ResetNotice) error {
	minutes := int(in.ExpiresAt.Sub(n.now()).Round(time.Minute) / time.Minute)
	if minutes < 1 {
		minutes = 1
	}
	var how, what string
	if n.linkTpl != "" {
		what = "link"
		link := strings.NewReplacer(
			"{token}", url.QueryEscape(in.Token),
			"{tenant}", url.PathEscape(in.TenantCode),
		).Replace(n.linkTpl)
		how = "Open this link to choose a new password:\n\n" + link
	} else {
		what = "code"
		how = "Use this code in " + n.appName + " to choose a new password:\n\n" + in.Token
	}
	text := fmt.Sprintf(`Hello %s,

Someone asked to reset the password of your account at %s.

%s

The %s works once and expires in %d minutes. If you did not ask for this, ignore this message:
your password stays as it is.
`, displayName(in), n.appName, how, what, minutes)

	return n.mail.Send(ctx, mailer.Message{
		To:      []string{in.Email},
		Subject: "Reset your password — " + n.appName,
		Text:    text,
	})
}

func displayName(in ResetNotice) string {
	if s := strings.TrimSpace(in.Name); s != "" && !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return "there"
}

// OTPNotifier delivers one-time codes by e-mail or WhatsApp. wa may be nil: then only e-mail works.
type OTPNotifier struct {
	mail    mailer.Mailer
	wa      whatsapp.Sender
	appName string
	now     func() time.Time
}

// NewOTPNotifier creates the notifier. m is required, wa optional.
func NewOTPNotifier(m mailer.Mailer, wa whatsapp.Sender, appName string) (*OTPNotifier, error) {
	if m == nil {
		return nil, errors.New("session: a mailer is required")
	}
	if strings.TrimSpace(appName) == "" {
		appName = "the application"
	}
	return &OTPNotifier{mail: m, wa: wa, appName: appName, now: time.Now}, nil
}

func otpReason(purpose string) string {
	switch purpose {
	case PurposeForgot:
		return "reset your password"
	case PurposeChange:
		return "confirm the change of your password"
	default:
		return "confirm your new e-mail address or number"
	}
}

// SendOTP sends the code.
func (n *OTPNotifier) SendOTP(ctx context.Context, in OTPNotice) error {
	minutes := int(in.ExpiresAt.Sub(n.now()).Round(time.Minute) / time.Minute)
	if minutes < 1 {
		minutes = 1
	}
	body := fmt.Sprintf("%s: your code to %s is %s. It works once and expires in %d minutes. Never share it with anyone.",
		n.appName, otpReason(in.Purpose), in.Code, minutes)
	switch in.Channel {
	case ChannelWhatsApp:
		if n.wa == nil {
			return errors.New("session: WhatsApp is not set up")
		}
		return n.wa.Send(ctx, in.Destination, body)
	case ChannelEmail:
		name := "there"
		if s := strings.TrimSpace(in.Name); s != "" && !strings.ContainsAny(s, "\r\n") {
			name = s
		}
		return n.mail.Send(ctx, mailer.Message{
			To:      []string{in.Destination},
			Subject: "Your code — " + n.appName,
			Text: "Hello " + name + ",\n\n" + n.appName + ": your code to " + otpReason(in.Purpose) + " is:\n\n" +
				in.Code + "\n\nIt works once and expires in " + strconv.Itoa(minutes) +
				" minutes. Never share it with anyone.\n\nIf you did not ask for this, ignore this message.\n",
			HTML: otpHTML(n.appName, name, otpReason(in.Purpose), in.Code, minutes),
		})
	}
	return ErrBadChannel
}

// otpHTML renders the code large, bold and selectable with one tap or double click. Every value is escaped.
func otpHTML(app, name, reason, code string, minutes int) string {
	e := html.EscapeString
	return `<!doctype html><html><body style="margin:0;padding:24px;background:#f4f5f7;font-family:Arial,Helvetica,sans-serif;color:#1f2430">` +
		`<div style="max-width:480px;margin:0 auto;background:#ffffff;border-radius:8px;padding:24px">` +
		`<p style="margin:0 0 12px">Hello ` + e(name) + `,</p>` +
		`<p style="margin:0 0 16px">` + e(app) + `: your code to ` + e(reason) + ` is</p>` +
		`<p style="margin:0 0 16px;text-align:center"><strong style="display:inline-block;padding:12px 20px;background:#eef1f8;border-radius:6px;font-family:Consolas,Menlo,monospace;font-size:32px;letter-spacing:6px;color:#111827;user-select:all">` + e(code) + `</strong></p>` +
		`<p style="margin:0 0 8px">It works once and expires in ` + strconv.Itoa(minutes) + ` minutes. Never share it with anyone.</p>` +
		`<p style="margin:0;color:#6b7280;font-size:13px">If you did not ask for this, ignore this message.</p>` +
		`</div></body></html>`
}
