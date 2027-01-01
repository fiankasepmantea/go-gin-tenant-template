// Package whatsapp sends a text message to a WhatsApp number through a provider that the operator chooses.
//
// The template does not speak to one provider. It posts a small JSON body to a webhook URL, so any gateway (Fonnte,
// Wablas, Twilio, the Meta Cloud API behind a tiny adapter, a service of your own) can be used by pointing the URL at
// it. WhatsApp has no free official API: pick the provider and its cost yourself.
package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Sender delivers a text message to a number in E.164 form (+628123456789). Send must be safe for concurrent use.
type Sender interface {
	Send(ctx context.Context, to, text string) error
}

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// ValidNumber reports whether n is an E.164 number: a plus sign, then 8 to 15 digits, no leading zero.
func ValidNumber(n string) bool { return e164.MatchString(n) }

// NormalizeNumber turns what a person types ("0812-3456-789", "62 812 3456 789", "+62 812...") into E.164 form.
// A leading 0 becomes +62 (Indonesia, the default country of the template). ok is false when the result is not a
// valid number.
func NormalizeNumber(s string) (string, bool) {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", false
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(s, "+"):
	case strings.HasPrefix(d, "0"):
		d = "62" + d[1:]
	}
	n := "+" + d
	return n, ValidNumber(n)
}

// Config is the webhook. URL must be https (http only for localhost).
type Config struct {
	URL        string
	Token      string // sent in AuthHeader; empty = no authentication header
	AuthHeader string // default "Authorization"
	AuthScheme string // default "Bearer"; "-" sends the token alone (what some providers expect)
	// Shape of the request, for providers that want other names. Defaults: JSON {"to": "+62...", "message": "..."}.
	ToField      string // name of the number field, default "to"
	MessageField string // name of the text field, default "message"
	Form         bool   // send application/x-www-form-urlencoded instead of JSON
	Digits       bool   // send the number as digits (62812...) without the plus sign
	Timeout      time.Duration
}

// Webhook posts the number and the text (JSON by default, or a form) and counts any 2xx answer as sent.
type Webhook struct {
	cfg    Config
	client *http.Client
}

// NewWebhook checks the configuration.
func NewWebhook(cfg Config) (*Webhook, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Host == "" {
		return nil, errors.New("whatsapp: the webhook URL is not valid")
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, errors.New("whatsapp: the webhook URL must be https")
	}
	if cfg.AuthHeader == "" {
		cfg.AuthHeader = "Authorization"
	}
	if cfg.AuthScheme == "" {
		cfg.AuthScheme = "Bearer"
	}
	if cfg.ToField == "" {
		cfg.ToField = "to"
	}
	if cfg.MessageField == "" {
		cfg.MessageField = "message"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &Webhook{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // never follow a redirect with the token
	}}}, nil
}

// Send posts the message.
func (w *Webhook) Send(ctx context.Context, to, text string) error {
	if !ValidNumber(to) {
		return errors.New("whatsapp: invalid number")
	}
	if w.cfg.Digits {
		to = strings.TrimPrefix(to, "+")
	}
	var body []byte
	contentType := "application/json"
	if w.cfg.Form {
		body = []byte(url.Values{w.cfg.ToField: {to}, w.cfg.MessageField: {text}}.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else {
		var err error
		body, err = json.Marshal(map[string]string{w.cfg.ToField: to, w.cfg.MessageField: text})
		if err != nil {
			return fmt.Errorf("whatsapp: encode: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("whatsapp: request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	if w.cfg.Token != "" {
		v := w.cfg.Token
		if w.cfg.AuthScheme != "-" {
			v = w.cfg.AuthScheme + " " + v
		}
		req.Header.Set(w.cfg.AuthHeader, v)
	}
	res, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf("whatsapp: send: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("whatsapp: the provider answered %d", res.StatusCode)
	}
	return refusal(answer)
}

// refusal reports a refusal that a provider sends with a 2xx status: a JSON body with "status": false (Fonnte
// does this for a wrong token, a device that is not connected or a bad number) and the "reason" of it. Any
// other body is taken as success.
func refusal(body []byte) error {
	var r struct {
		Status *bool  `json:"status"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &r) != nil || r.Status == nil || *r.Status {
		return nil
	}
	reason := strings.Map(func(c rune) rune {
		if c < ' ' {
			return -1
		}
		return c
	}, r.Reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	if reason == "" {
		reason = "no reason given"
	}
	return fmt.Errorf("whatsapp: the provider refused the message: %s", reason)
}

// LogSender writes the message to the log instead of sending it (development: read the code there). Never enable
// ShowBody in production: the message holds a one-time code.
type LogSender struct {
	Log      *slog.Logger
	ShowBody bool
}

func (l LogSender) Send(ctx context.Context, to, text string) error {
	if l.ShowBody {
		l.Log.InfoContext(ctx, "whatsapp message (not sent)", "to", to, "text", text)
	} else {
		l.Log.InfoContext(ctx, "whatsapp message (not sent)", "to", to)
	}
	return nil
}
