package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubOIDCTokenFetcher(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-req-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("audience") != "sts.amazonaws.com" {
			http.Error(w, "bad audience", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"fake.jwt.token"}`))
	}))
	defer srv.Close()

	fetcher := &githubOIDCTokenFetcher{
		requestURL: srv.URL,
		bearerTok:  "test-req-token",
		audience:   "sts.amazonaws.com",
		client:     srv.Client(),
	}

	tok, err := fetcher.GetIdentityToken()
	if err != nil {
		t.Fatalf("GetIdentityToken failed: %v", err)
	}
	if string(tok) != "fake.jwt.token" {
		t.Fatalf("got token %q, want %q", string(tok), "fake.jwt.token")
	}
}

func TestLoadAWSConfigNoAuthOnForkPR(t *testing.T) {
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "")
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	t.Setenv("AWS_WEB_IDENTITY_TOKEN_FILE", "")
	t.Setenv("AWS_ROLE_ARN", "")
	t.Setenv("AWS_PROFILE", "")

	_, err := LoadAWSConfig(context.Background(), Options{
		Region:  "us-east-1",
		RoleARN: "arn:aws:iam::000000000000:role/example",
	})
	if !errors.Is(err, ErrNoAuth) {
		t.Fatalf("expected ErrNoAuth, got %v", err)
	}
}
