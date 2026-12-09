package gha

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// Input returns a trimmed GitHub Actions input value (INPUT_<NAME>).
func Input(name string) string {
	key := "INPUT_" + strings.ToUpper(strings.ReplaceAll(name, " ", "_"))
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	// GitHub Actions keeps hyphens in INPUT_* env vars, while some runners normalize to underscores.
	altKey := "INPUT_" + strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(name, "-", "_"), " ", "_"))
	return strings.TrimSpace(os.Getenv(altKey))
}

// InputBool returns a boolean GitHub Actions input with a default fallback.
func InputBool(name string, defaultVal bool) bool {
	raw := strings.ToLower(Input(name))
	switch raw {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return defaultVal
	}
}

// InputLines splits a multiline GitHub Actions input into non-empty trimmed lines.
func InputLines(name string) []string {
	raw := Input(name)
	if raw == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// State reads a value previously saved via SaveState (STATE_<NAME>).
func State(name string) string {
	return strings.TrimSpace(os.Getenv("STATE_" + name))
}

// SetOutput writes a key/value pair to GITHUB_OUTPUT.
func SetOutput(name, value string) error {
	return appendFileCommand(os.Getenv("GITHUB_OUTPUT"), name, value)
}

// SaveState writes a key/value pair to GITHUB_STATE for the post hook.
func SaveState(name, value string) error {
	return appendFileCommand(os.Getenv("GITHUB_STATE"), name, value)
}

// SetEnv writes a key/value pair to GITHUB_ENV for subsequent steps.
func SetEnv(name, value string) error {
	return appendFileCommand(os.Getenv("GITHUB_ENV"), name, value)
}

// Mask registers a secret value so GitHub Actions redacts it from logs.
func Mask(value string) {
	if value != "" {
		_, _ = fmt.Fprintf(os.Stdout, "::add-mask::%s\n", value)
	}
}

// Notice emits a GitHub Actions workflow notice annotation.
func Notice(msg string) {
	_, _ = fmt.Fprintf(os.Stdout, "::notice::%s\n", msg)
}

// Warning emits a GitHub Actions workflow warning annotation.
func Warning(msg string) {
	_, _ = fmt.Fprintf(os.Stdout, "::warning::%s\n", msg)
}

func appendFileCommand(filePath, name, value string) error {
	if filePath == "" {
		return nil
	}
	// #nosec G304,G703 -- filePath is strictly provided by GitHub Actions runner env (GITHUB_OUTPUT/GITHUB_STATE)
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open github file command %s: %w", filePath, err)
	}
	defer func() { _ = f.Close() }()

	if !strings.ContainsAny(value, "\r\n") {
		_, err = fmt.Fprintf(f, "%s=%s\n", name, value)
		return err
	}

	var buf [8]byte
	_, _ = rand.Read(buf[:])
	delim := "ghadelim_" + hex.EncodeToString(buf[:])
	_, err = fmt.Fprintf(f, "%s<<%s\n%s\n%s\n", name, delim, value, delim)
	return err
}
