package zoho

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pablodz/zmail/internal/config"
)

func TestCreateDraftForcesDraftMode(t *testing.T) {
	var gotPayload map[string]string
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/api/accounts/acc123/messages" && r.Method == http.MethodPost {
			if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]string{
					"messageId": "msg999",
					"subject":   gotPayload["subject"],
					"toAddress": gotPayload["toAddress"],
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := &Client{
		Account: config.Account{
			Name:        "work",
			AccountID:   "acc123",
			Email:       "me@example.com",
			AccessToken: "tok123",
			ExpiresAt:   time.Now().UTC().Add(time.Hour),
		},
		HTTP:    srv.Client(),
		MailURL: srv.URL,
	}

	res, err := c.CreateDraft(context.Background(), DraftInput{
		To:      "you@example.com",
		Subject: "Hello",
		Body:    "Draft body",
	})
	if err != nil {
		t.Fatalf("CreateDraft: %v", err)
	}
	if gotAuth != "Zoho-oauthtoken tok123" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if gotPayload["mode"] != "draft" {
		t.Fatalf("expected mode=draft, got %q", gotPayload["mode"])
	}
	if gotPayload["fromAddress"] != "me@example.com" {
		t.Fatalf("expected default fromAddress, got %q", gotPayload["fromAddress"])
	}
	if res.MessageID != "msg999" {
		t.Fatalf("expected messageId msg999, got %q", res.MessageID)
	}
}

func TestRefreshTokenAndListMessages(t *testing.T) {
	var refreshed bool
	var saved config.Account
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/v2/token":
			refreshed = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "newtok",
				"expires_in":   3600,
			})
		case "/api/accounts/acc123/messages/view":
			if r.Header.Get("Authorization") != "Zoho-oauthtoken newtok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{
					{"messageId": "m1", "folderId": "f1", "subject": "Hi", "fromAddress": "a@example.com"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{
		Account: config.Account{
			Name:         "work",
			AccountID:    "acc123",
			ClientID:     "cid",
			ClientSecret: "csec",
			RefreshToken: "rtok",
		},
		HTTP:        srv.Client(),
		AccountsURL: srv.URL,
		MailURL:     srv.URL,
		SaveAccount: func(a config.Account) error {
			saved = a
			return nil
		},
	}

	msgs, err := c.ListMessages(context.Background(), "", 10)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if !refreshed {
		t.Fatalf("expected token refresh")
	}
	if saved.AccessToken != "newtok" {
		t.Fatalf("expected saved access token, got %q", saved.AccessToken)
	}
	if len(msgs) != 1 || msgs[0].MessageID != "m1" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
}
