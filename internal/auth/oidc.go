package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// ErrNoAuth indicates that OIDC credentials are unavailable (for example, on a
// fork pull request where GitHub withholds id-token: write).
var ErrNoAuth = errors.New("github oidc token unavailable and no static aws credentials configured")

type Options struct {
	Region          string
	RoleARN         string
	SessionName     string
	Audience        string
	OIDCRequestURL  string
	OIDCRequestTok  string
	HTTPClient      *http.Client
	SessionDuration time.Duration
}

type githubOIDCTokenFetcher struct {
	requestURL string
	bearerTok  string
	audience   string
	client     *http.Client
}

func (f *githubOIDCTokenFetcher) GetIdentityToken() ([]byte, error) {
	u, err := url.Parse(f.requestURL)
	if err != nil {
		return nil, fmt.Errorf("parse oidc request url: %w", err)
	}
	q := u.Query()
	if f.audience != "" {
		q.Set("audience", f.audience)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build oidc request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+f.bearerTok)
	req.Header.Set("Accept", "application/json; api-version=2.0")

	client := f.client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request github oidc token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read oidc token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github oidc endpoint returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode oidc token response: %w", err)
	}
	if payload.Value == "" {
		return nil, errors.New("github oidc response contained empty token")
	}
	return []byte(payload.Value), nil
}

// LoadAWSConfig builds an AWS SDK v2 config using GitHub OIDC -> STS
// AssumeRoleWithWebIdentity when RoleARN is provided, or falls back to the
// ambient AWS credential chain.
func LoadAWSConfig(ctx context.Context, opts Options) (aws.Config, error) {
	region := opts.Region
	if region == "" {
		region = os.Getenv("AWS_REGION")
	}
	if region == "" {
		region = "us-east-1"
	}

	if opts.RoleARN == "" {
		if !hasAmbientAWSCreds() {
			return aws.Config{}, ErrNoAuth
		}
		return config.LoadDefaultConfig(ctx, config.WithRegion(region))
	}

	reqURL := opts.OIDCRequestURL
	if reqURL == "" {
		reqURL = os.Getenv("ACTIONS_ID_TOKEN_REQUEST_URL")
	}
	reqTok := opts.OIDCRequestTok
	if reqTok == "" {
		reqTok = os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	}
	if reqURL == "" || reqTok == "" {
		return aws.Config{}, ErrNoAuth
	}

	audience := opts.Audience
	if audience == "" {
		audience = "sts.amazonaws.com"
	}
	sessionName := sanitizeSessionName(opts.SessionName)
	if sessionName == "" {
		sessionName = "artifact-store-action"
	}
	duration := opts.SessionDuration
	if duration == 0 {
		duration = time.Hour
	}

	baseCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return aws.Config{}, fmt.Errorf("load base aws config: %w", err)
	}

	stsClient := sts.NewFromConfig(baseCfg)
	fetcher := &githubOIDCTokenFetcher{
		requestURL: reqURL,
		bearerTok:  reqTok,
		audience:   audience,
		client:     opts.HTTPClient,
	}

	provider := stscreds.NewWebIdentityRoleProvider(stsClient, opts.RoleARN, fetcher, func(o *stscreds.WebIdentityRoleOptions) {
		o.RoleSessionName = sessionName
		o.Duration = duration
	})

	baseCfg.Credentials = aws.NewCredentialsCache(provider)
	return baseCfg, nil
}

func hasAmbientAWSCreds() bool {
	if os.Getenv("AWS_ACCESS_KEY_ID") != "" && os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
		return true
	}
	if os.Getenv("AWS_WEB_IDENTITY_TOKEN_FILE") != "" && os.Getenv("AWS_ROLE_ARN") != "" {
		return true
	}
	if os.Getenv("AWS_PROFILE") != "" {
		return true
	}
	return false
}

func sanitizeSessionName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '_' || r == '+' || r == '=' || r == ',' || r == '.' || r == '@' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}
