package whatsapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeNumber(t *testing.T) {
	for in, want := range map[string]string{
		"0812-3456-7890":    "+6281234567890",
		"+62 812 3456 7890": "+6281234567890",
		"6281234567890":     "+6281234567890",
		"(0812) 3456.7890":  "+6281234567890",
		"+1 415 555 2671":   "+14155552671",
	} {
		got, ok := NormalizeNumber(in)
		if !ok || got != want {
			t.Errorf("NormalizeNumber(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "0812", "+0812345678", "08123x456789", "+62812345678901234567"} {
		if got, ok := NormalizeNumber(in); ok {
			t.Errorf("NormalizeNumber(%q) = %q, want refusal", in, got)
		}
	}
}

func TestWebhook_Send(t *testing.T) {
	var gotAuth string
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	w, err := NewWebhook(Config{URL: srv.URL, Token: "tkn"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Send(context.Background(), "+6281234567890", "code 123456"); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tkn" || got["to"] != "+6281234567890" || got["message"] != "code 123456" {
		t.Fatalf("auth=%q body=%v", gotAuth, got)
	}

	raw, _ := NewWebhook(Config{URL: srv.URL, Token: "tkn", AuthScheme: "-"})
	_ = raw.Send(context.Background(), "+6281234567890", "x")
	if gotAuth != "tkn" {
		t.Errorf("raw token: %q", gotAuth)
	}
}

func TestWebhook_Errors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()
	w, _ := NewWebhook(Config{URL: srv.URL})
	if err := w.Send(context.Background(), "+6281234567890", "x"); err == nil {
		t.Error("a 502 must be an error")
	}
	if err := w.Send(context.Background(), "0812", "x"); err == nil {
		t.Error("an invalid number must be refused")
	}
	if _, err := NewWebhook(Config{URL: "http://example.com/hook"}); err == nil {
		t.Error("plain http to a remote host must be refused")
	}
	if _, err := NewWebhook(Config{URL: "not a url"}); err == nil {
		t.Error("a bad URL must be refused")
	}
}

func TestWebhook_FormShapeForOtherProviders(t *testing.T) {
	var gotType, gotAuth string
	var target, message string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotType, gotAuth = r.Header.Get("Content-Type"), r.Header.Get("Authorization")
		_ = r.ParseForm()
		target, message = r.PostForm.Get("target"), r.PostForm.Get("message")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	w, err := NewWebhook(Config{URL: srv.URL, Token: "tkn", AuthScheme: "-", ToField: "target", Form: true, Digits: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Send(context.Background(), "+6281234567890", "code 123456"); err != nil {
		t.Fatal(err)
	}
	if gotType != "application/x-www-form-urlencoded" || gotAuth != "tkn" || target != "6281234567890" || message != "code 123456" {
		t.Fatalf("type=%q auth=%q target=%q message=%q", gotType, gotAuth, target, message)
	}
}

func TestWebhook_ProviderRefusalWithStatus200(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantErr    bool
	}{
		{"refused", `{"status":false,"reason":"device disconnected"}`, true},
		{"refused without reason", `{"status":false}`, true},
		{"accepted", `{"status":true,"id":["1"]}`, false},
		{"not json", `OK`, false},
		{"no status field", `{"id":1}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.body)) }))
			defer srv.Close()
			w, err := NewWebhook(Config{URL: srv.URL, Token: "t"})
			if err != nil {
				t.Fatal(err)
			}
			err = w.Send(context.Background(), "+628123456789", "code")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error: %v", err, tc.wantErr)
			}
		})
	}
}
