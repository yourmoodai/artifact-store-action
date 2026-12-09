package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/yourmoodai/artifact-store-action/internal/auth"
	"github.com/yourmoodai/artifact-store-action/internal/cache"
	"github.com/yourmoodai/artifact-store-action/internal/gha"
	"github.com/yourmoodai/artifact-store-action/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: artifact-store <restore|save|chef-key|export-oidc>")
		os.Exit(2)
	}

	ctx := context.Background()
	var err error
	switch os.Args[1] {
	case "restore":
		err = runRestore(ctx)
	case "save":
		err = runSave(ctx)
	case "chef-key":
		err = runChefKey()
	case "export-oidc":
		err = runExportOIDC(ctx)
	default:
		err = fmt.Errorf("unknown subcommand %q (expected restore, save, chef-key, or export-oidc)", os.Args[1])
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

type actionConfig struct {
	Bucket          string
	RoleARN         string
	Region          string
	Paths           []string
	Key             string
	RestoreKeys     []string
	Scope           string
	KeyPrefix       string
	KeyVersion      string
	Compression     string
	LookupOnly      bool
	FailOnCacheMiss bool
	ReadOnly        bool
	SkipOnNoAuth    bool
	Workspace       string
	Repository      string
	CurrentRef      string
	DefaultBranch   string
	RunID           string
}

func loadConfig() actionConfig {
	bucket := gha.Input("bucket")
	if bucket == "" {
		bucket = os.Getenv("ARTIFACT_STORE_BUCKET")
	}
	roleARN := gha.Input("role-to-assume")
	if roleARN == "" {
		roleARN = os.Getenv("ARTIFACT_STORE_ROLE_ARN")
	}
	region := gha.Input("aws-region")
	if region == "" {
		region = os.Getenv("AWS_REGION")
	}
	if region == "" {
		region = "us-east-1"
	}
	workspace := os.Getenv("GITHUB_WORKSPACE")
	if workspace == "" {
		workspace, _ = os.Getwd()
	}
	defaultBranch := gha.Input("default-branch")
	if defaultBranch == "" {
		defaultBranch = os.Getenv("GITHUB_BASE_REF")
	}
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	keyVersion := gha.Input("key-version")
	if keyVersion == "" {
		keyVersion = "v1"
	}
	compression := gha.Input("compression")
	if compression == "" {
		compression = "zstd"
	}
	scope := gha.Input("scope")
	if scope == "" {
		scope = cache.ScopeBranchFallback
	}

	return actionConfig{
		Bucket:          bucket,
		RoleARN:         roleARN,
		Region:          region,
		Paths:           gha.InputLines("path"),
		Key:             gha.Input("key"),
		RestoreKeys:     gha.InputLines("restore-keys"),
		Scope:           scope,
		KeyPrefix:       gha.Input("key-prefix"),
		KeyVersion:      keyVersion,
		Compression:     compression,
		LookupOnly:      gha.InputBool("lookup-only", false),
		FailOnCacheMiss: gha.InputBool("fail-on-cache-miss", false),
		ReadOnly:        gha.InputBool("read-only", false),
		SkipOnNoAuth:    gha.InputBool("skip-on-no-auth", true),
		Workspace:       workspace,
		Repository:      os.Getenv("GITHUB_REPOSITORY"),
		CurrentRef:      os.Getenv("GITHUB_REF"),
		DefaultBranch:   defaultBranch,
		RunID:           os.Getenv("GITHUB_RUN_ID"),
	}
}

func openBackend(ctx context.Context, cfg actionConfig) (store.Backend, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("bucket input (or ARTIFACT_STORE_BUCKET env var) is required")
	}
	sessionName := "artifact-store"
	if cfg.RunID != "" {
		sessionName = "artifact-store-" + cfg.RunID
	}
	awsCfg, err := auth.LoadAWSConfig(ctx, auth.Options{
		Region:      cfg.Region,
		RoleARN:     cfg.RoleARN,
		SessionName: sessionName,
	})
	if err != nil {
		return nil, err
	}
	return store.NewS3Backend(awsCfg, cfg.Bucket), nil
}

func runRestore(ctx context.Context) error {
	cfg := loadConfig()
	if cfg.Key == "" {
		return errors.New("key input is required")
	}

	_ = gha.SetOutput("cache-primary-key", cfg.Key)
	_ = gha.SaveState("CACHE_PRIMARY_KEY", cfg.Key)

	backend, err := openBackend(ctx, cfg)
	if err != nil {
		if errors.Is(err, auth.ErrNoAuth) && cfg.SkipOnNoAuth {
			gha.Notice("artifact-store: oidc credentials unavailable; skipping restore (cache miss)")
			_ = gha.SetOutput("cache-hit", "false")
			_ = gha.SaveState("CACHE_SKIP_SAVE", "true")
			return nil
		}
		return err
	}

	return restoreWithBackend(ctx, cfg, backend)
}

func restoreWithBackend(ctx context.Context, cfg actionConfig, backend store.Backend) error {
	keyOpts := cache.KeyOptions{
		Repository:    cfg.Repository,
		KeyVersion:    cfg.KeyVersion,
		Scope:         cfg.Scope,
		KeyPrefix:     cfg.KeyPrefix,
		CurrentRef:    cfg.CurrentRef,
		DefaultBranch: cfg.DefaultBranch,
		PrimaryKey:    cfg.Key,
		RestoreKeys:   cfg.RestoreKeys,
		Compression:   cfg.Compression,
	}

	plan, err := cache.BuildRestorePlan(keyOpts)
	if err != nil {
		return err
	}

	start := time.Now()
	var matchedObject string
	var matchedLogical string
	exactHit := false
	exactHitInPrimaryScope := false

	for _, cand := range plan {
		if cand.Exact {
			exists, err := backend.Head(ctx, cand.ObjectKey)
			if err != nil {
				return err
			}
			if exists {
				matchedObject = cand.ObjectKey
				matchedLogical = cand.LogicalKey
				exactHit = true
				exactHitInPrimaryScope = !cand.FromDefault
				break
			}
			continue
		}

		objKey, found, err := backend.FindLatestByPrefix(ctx, cand.ObjectKey)
		if err != nil {
			return err
		}
		if found {
			matchedObject = objKey
			matchedLogical = cand.LogicalKey
			break
		}
	}

	if matchedObject == "" {
		fmt.Printf("artifact-store: cache miss for key %q\n", cfg.Key)
		_ = gha.SetOutput("cache-hit", "false")
		if cfg.FailOnCacheMiss {
			return fmt.Errorf("cache miss for key %q and fail-on-cache-miss is true", cfg.Key)
		}
		return nil
	}

	_ = gha.SetOutput("cache-hit", fmt.Sprintf("%t", exactHit))
	_ = gha.SetOutput("cache-matched-key", matchedLogical)
	if exactHitInPrimaryScope {
		_ = gha.SaveState("CACHE_EXACT_PRIMARY_HIT", "true")
	}

	if cfg.LookupOnly {
		fmt.Printf("artifact-store: lookup-only hit (%s, exact=%t)\n", matchedObject, exactHit)
		return nil
	}

	body, err := backend.Get(ctx, matchedObject)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()

	entries, err := cache.Unpack(ctx, cfg.Workspace, cfg.Compression, body)
	if err != nil {
		return fmt.Errorf("extract cache archive %s: %w", matchedObject, err)
	}

	fmt.Printf("artifact-store: restored %d entries from %s (exact=%t) in %s\n",
		entries, matchedObject, exactHit, time.Since(start).Round(time.Millisecond))
	return nil
}

func runSave(ctx context.Context) error {
	cfg := loadConfig()

	if cfg.ReadOnly {
		fmt.Println("artifact-store: read-only mode enabled; skipping save")
		return nil
	}
	if gha.State("CACHE_SKIP_SAVE") == "true" {
		fmt.Println("artifact-store: skipping save (no auth during restore)")
		return nil
	}
	if gha.State("CACHE_EXACT_PRIMARY_HIT") == "true" {
		fmt.Println("artifact-store: exact cache hit in primary scope; skipping save")
		return nil
	}
	if cfg.Key == "" {
		cfg.Key = gha.State("CACHE_PRIMARY_KEY")
	}
	if cfg.Key == "" {
		return errors.New("key input is required for save")
	}

	backend, err := openBackend(ctx, cfg)
	if err != nil {
		if errors.Is(err, auth.ErrNoAuth) && cfg.SkipOnNoAuth {
			gha.Notice("artifact-store: oidc credentials unavailable; skipping save")
			return nil
		}
		return err
	}

	return saveWithBackend(ctx, cfg, backend)
}

func saveWithBackend(ctx context.Context, cfg actionConfig, backend store.Backend) error {
	keyOpts := cache.KeyOptions{
		Repository:    cfg.Repository,
		KeyVersion:    cfg.KeyVersion,
		Scope:         cfg.Scope,
		KeyPrefix:     cfg.KeyPrefix,
		CurrentRef:    cfg.CurrentRef,
		DefaultBranch: cfg.DefaultBranch,
		PrimaryKey:    cfg.Key,
		Compression:   cfg.Compression,
	}

	objKey, _, err := cache.SaveObjectKey(keyOpts)
	if err != nil {
		return err
	}

	exists, err := backend.Head(ctx, objKey)
	if err != nil {
		return err
	}
	if exists {
		fmt.Printf("artifact-store: object already exists at %s; skipping upload\n", objKey)
		return nil
	}

	paths, err := cache.ResolvePaths(cfg.Workspace, cfg.Paths)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		gha.Warning(fmt.Sprintf("artifact-store: no files matched path patterns (%s); skipping save", strings.Join(cfg.Paths, ", ")))
		return nil
	}

	start := time.Now()
	pr, pw := io.Pipe()
	packErrCh := make(chan error, 1)
	var archived int

	go func() {
		var packErr error
		archived, packErr = cache.Pack(ctx, cfg.Workspace, cfg.Paths, cfg.Compression, pw)
		_ = pw.CloseWithError(packErr)
		packErrCh <- packErr
	}()

	uploaded, uploadErr := backend.PutIfAbsent(ctx, objKey, pr)
	_ = pr.Close()
	packErr := <-packErrCh

	if packErr != nil {
		return fmt.Errorf("pack cache archive: %w", packErr)
	}
	if uploadErr != nil {
		return uploadErr
	}
	if !uploaded {
		fmt.Printf("artifact-store: concurrent upload already wrote %s; skipping\n", objKey)
		return nil
	}

	fmt.Printf("artifact-store: saved %d entries to %s in %s\n",
		archived, objKey, time.Since(start).Round(time.Millisecond))
	return nil
}

func runChefKey() error {
	recipePath := gha.Input("recipe-path")
	if recipePath == "" {
		recipePath = os.Getenv("CHEF_RECIPE_PATH")
	}
	if recipePath == "" {
		return errors.New("recipe-path input (or CHEF_RECIPE_PATH env var) is required")
	}
	// #nosec G304,G703 -- recipePath is explicitly provided by the workflow/sub-action
	recipeBytes, err := os.ReadFile(recipePath)
	if err != nil {
		return fmt.Errorf("read recipe %s: %w", recipePath, err)
	}

	key := cache.ComputeChefKey(cache.ChefKeyInput{
		OS:           os.Getenv("RUNNER_OS"),
		Arch:         os.Getenv("RUNNER_ARCH"),
		Target:       gha.Input("target"),
		Profile:      gha.Input("profile"),
		Features:     gha.Input("features"),
		AllFeatures:  gha.InputBool("all-features", false),
		RustcVersion: os.Getenv("RUSTC_VERSION_VERBOSE"),
		Rustflags:    os.Getenv("RUSTFLAGS"),
		CookArgs:     gha.Input("cook-args"),
		RecipeJSON:   recipeBytes,
	})
	if err := gha.SetOutput("key", key); err != nil {
		return err
	}
	fmt.Printf("artifact-store: computed cargo-chef key %s\n", key)
	return nil
}

func runExportOIDC(ctx context.Context) error {
	cfg := loadConfig()
	awsCfg, err := auth.LoadAWSConfig(ctx, auth.Options{
		Region:      cfg.Region,
		RoleARN:     cfg.RoleARN,
		SessionName: "artifact-store-sccache-" + cfg.RunID,
	})
	if err != nil {
		if errors.Is(err, auth.ErrNoAuth) && cfg.SkipOnNoAuth {
			gha.Notice("artifact-store: oidc credentials unavailable; skipping sccache credential export")
			_ = gha.SetOutput("authenticated", "false")
			return nil
		}
		return err
	}

	creds, err := awsCfg.Credentials.Retrieve(ctx)
	if err != nil {
		return fmt.Errorf("retrieve aws credentials: %w", err)
	}

	gha.Mask(creds.AccessKeyID)
	gha.Mask(creds.SecretAccessKey)
	gha.Mask(creds.SessionToken)

	if err := gha.SetEnv("AWS_ACCESS_KEY_ID", creds.AccessKeyID); err != nil {
		return err
	}
	if err := gha.SetEnv("AWS_SECRET_ACCESS_KEY", creds.SecretAccessKey); err != nil {
		return err
	}
	if creds.SessionToken != "" {
		if err := gha.SetEnv("AWS_SESSION_TOKEN", creds.SessionToken); err != nil {
			return err
		}
	}
	if err := gha.SetEnv("AWS_REGION", cfg.Region); err != nil {
		return err
	}
	_ = gha.SetOutput("authenticated", "true")
	return nil
}
