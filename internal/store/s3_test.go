package store

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestHeadWithPrefixScopedListing(t *testing.T) {
	const key = "repo@123/cache/input.tar.zst"
	for _, test := range []struct {
		name       string
		listStatus int
		listedKey  string
		wantError  bool
	}{
		{"absent", 200, "", false},
		{"longer key", 200, key + ".old", false},
		{"unreadable object", 200, key, true},
		{"forbidden prefix", 403, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodHead {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				q := r.URL.Query()
				if r.Method != http.MethodGet || q.Get("prefix") != key || q.Get("max-keys") != "1" {
					t.Errorf("unexpected lookup: %s %s", r.Method, r.URL)
				}
				w.WriteHeader(test.listStatus)
				if test.listStatus == 200 {
					entry := ""
					if test.listedKey != "" {
						entry = fmt.Sprintf("<Contents><Key>%s</Key></Contents>", test.listedKey)
					}
					if _, err := fmt.Fprintf(w, "<ListBucketResult>%s</ListBucketResult>", entry); err != nil {
						t.Error(err)
					}
				}
			}))
			defer server.Close()
			backend := NewS3Backend(aws.Config{
				Region: "us-east-1", Credentials: aws.AnonymousCredentials{},
			}, "cache", func(options *s3.Options) {
				options.BaseEndpoint = aws.String(server.URL)
				options.UsePathStyle = true
			})
			exists, err := backend.Head(context.Background(), key)
			if exists || (err != nil) != test.wantError {
				t.Fatalf("head returned (%t, %v)", exists, err)
			}
		})
	}
}
