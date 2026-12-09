package cache

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/klauspost/compress/zstd"
)

// ResolvePaths expands multi-line glob/path patterns (including ~ and ! exclusions)
// relative to baseDir and returns deduplicated, sorted absolute file/symlink/dir paths.
func ResolvePaths(baseDir string, patterns []string) ([]string, error) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve base dir: %w", err)
	}
	homeDir, _ := os.UserHomeDir()

	included := make(map[string]struct{})
	for _, raw := range patterns {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		negate := strings.HasPrefix(line, "!")
		if negate {
			line = strings.TrimSpace(strings.TrimPrefix(line, "!"))
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "~/") || line == "~" {
			if homeDir != "" {
				line = filepath.Join(homeDir, strings.TrimPrefix(line, "~"))
			}
		}

		pattern := line
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(absBase, pattern)
		}
		pattern = filepath.Clean(pattern)

		matches, err := matchPattern(pattern)
		if err != nil {
			return nil, fmt.Errorf("match pattern %q: %w", raw, err)
		}

		for _, m := range matches {
			if negate {
				delete(included, m)
			} else {
				included[m] = struct{}{}
			}
		}
	}

	result := make([]string, 0, len(included))
	for p := range included {
		result = append(result, p)
	}
	sort.Strings(result)
	return result, nil
}

func matchPattern(absPattern string) ([]string, error) {
	hasGlob := strings.ContainsAny(absPattern, "*?[")
	if !hasGlob {
		info, err := os.Lstat(absPattern)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		if !info.IsDir() {
			return []string{absPattern}, nil
		}
		return walkDir(absPattern)
	}

	slashPattern := filepath.ToSlash(absPattern)
	base, relPattern := doublestar.SplitPattern(slashPattern)
	fsys := os.DirFS(filepath.FromSlash(base))
	rawMatches, err := doublestar.Glob(fsys, relPattern)
	if err != nil {
		return nil, err
	}

	var expanded []string
	for _, rel := range rawMatches {
		full := filepath.Join(filepath.FromSlash(base), filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil {
			continue
		}
		if info.IsDir() {
			children, err := walkDir(full)
			if err != nil {
				return nil, err
			}
			expanded = append(expanded, children...)
		} else {
			expanded = append(expanded, full)
		}
	}
	return expanded, nil
}

func walkDir(root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	return paths, err
}

// Pack archives all resolved paths relative to baseDir (or rooted under __abs__/ for paths outside baseDir)
// as a compressed tar stream written to w. Returns the number of entries archived.
func Pack(ctx context.Context, baseDir string, patterns []string, compression string, w io.Writer) (int, error) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return 0, fmt.Errorf("resolve base dir: %w", err)
	}

	paths, err := ResolvePaths(absBase, patterns)
	if err != nil {
		return 0, err
	}
	if len(paths) == 0 {
		return 0, nil
	}

	compWriter, closeComp, err := newCompressionWriter(compression, w)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeComp != nil {
			_ = closeComp()
		}
	}()

	tw := tar.NewWriter(compWriter)
	count := 0

	for _, fullPath := range paths {
		if err := ctx.Err(); err != nil {
			return count, err
		}

		info, err := os.Lstat(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return count, err
		}

		var linkTarget string
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err = os.Readlink(fullPath)
			if err != nil {
				return count, err
			}
		}

		hdr, err := tar.FileInfoHeader(info, linkTarget)
		if err != nil {
			return count, err
		}

		archiveName, err := toArchiveName(absBase, fullPath)
		if err != nil {
			return count, err
		}
		hdr.Name = archiveName

		if err := tw.WriteHeader(hdr); err != nil {
			return count, err
		}

		if info.Mode().IsRegular() {
			if err := copyFileToTar(fullPath, tw); err != nil {
				return count, err
			}
		}
		count++
	}

	if err := tw.Close(); err != nil {
		return count, fmt.Errorf("close tar writer: %w", err)
	}
	if closeComp != nil {
		err = closeComp()
		closeComp = nil
		if err != nil {
			return count, fmt.Errorf("close compression writer: %w", err)
		}
	}
	return count, nil
}

// Unpack extracts a compressed tar stream into baseDir (and restores __abs__/ entries
// only when they fall within the user's home directory or baseDir).
func Unpack(ctx context.Context, baseDir string, compression string, r io.Reader) (int, error) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return 0, fmt.Errorf("resolve base dir: %w", err)
	}
	homeDir, _ := os.UserHomeDir()
	if homeDir != "" {
		homeDir, _ = filepath.Abs(homeDir)
	}

	compReader, closeComp, err := newCompressionReader(compression, r)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeComp != nil {
			_ = closeComp()
		}
	}()

	tr := tar.NewReader(compReader)
	count := 0

	for {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, fmt.Errorf("read tar header: %w", err)
		}

		targetPath, err := fromArchiveName(absBase, homeDir, hdr.Name)
		if err != nil {
			return count, err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(targetPath, fs.FileMode(hdr.Mode).Perm()|0o700); err != nil {
				return count, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
				return count, err
			}
			if err := extractFile(targetPath, fs.FileMode(hdr.Mode).Perm(), tr); err != nil {
				return count, err
			}
			_ = os.Chtimes(targetPath, hdr.AccessTime, hdr.ModTime)
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
				return count, err
			}
			_ = os.Remove(targetPath)
			if err := os.Symlink(hdr.Linkname, targetPath); err != nil {
				return count, err
			}
		default:
			continue
		}
		count++
	}

	return count, nil
}

func toArchiveName(absBase, fullPath string) (string, error) {
	rel, err := filepath.Rel(absBase, fullPath)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel), nil
	}
	homeDir, err := os.UserHomeDir()
	if err == nil && homeDir != "" {
		absHome, _ := filepath.Abs(homeDir)
		if relHome, err := filepath.Rel(absHome, fullPath); err == nil && relHome != ".." && !strings.HasPrefix(relHome, ".."+string(filepath.Separator)) {
			return "__home__/" + filepath.ToSlash(relHome), nil
		}
	}
	return "", fmt.Errorf("refusing to archive path outside workspace and home directory: %s", fullPath)
}

func fromArchiveName(absBase, absHome, name string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
	if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", fmt.Errorf("unsafe archive entry path: %q", name)
	}
	if strings.HasPrefix(clean, "__home__/") {
		if absHome == "" {
			return "", fmt.Errorf("cannot restore home-relative entry without home directory: %q", name)
		}
		rel := strings.TrimPrefix(clean, "__home__/")
		target := filepath.Join(absHome, filepath.FromSlash(rel))
		if !isWithin(absHome, target) {
			return "", fmt.Errorf("archive entry escapes home directory: %q", name)
		}
		return target, nil
	}
	target := filepath.Join(absBase, filepath.FromSlash(clean))
	if !isWithin(absBase, target) {
		return "", fmt.Errorf("archive entry escapes workspace: %q", name)
	}
	return target, nil
}

func isWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyFileToTar(path string, w io.Writer) error {
	// #nosec G304 -- path is resolved by ResolvePaths and constrained by toArchiveName
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(w, f)
	return err
}

func extractFile(path string, mode fs.FileMode, r io.Reader) error {
	if mode == 0 {
		mode = 0o600
	}
	// #nosec G304 -- path is validated against workspace/home containment by fromArchiveName
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func newCompressionWriter(compression string, w io.Writer) (io.Writer, func() error, error) {
	switch strings.ToLower(strings.TrimSpace(compression)) {
	case "", "zstd":
		enc, err := zstd.NewWriter(w,
			zstd.WithEncoderLevel(zstd.SpeedDefault),
			zstd.WithEncoderConcurrency(runtime.NumCPU()),
		)
		if err != nil {
			return nil, nil, err
		}
		return enc, enc.Close, nil
	case "zstd-fast":
		enc, err := zstd.NewWriter(w,
			zstd.WithEncoderLevel(zstd.SpeedFastest),
			zstd.WithEncoderConcurrency(runtime.NumCPU()),
		)
		if err != nil {
			return nil, nil, err
		}
		return enc, enc.Close, nil
	case "gzip", "gz":
		gw := gzip.NewWriter(w)
		return gw, gw.Close, nil
	case "none", "tar":
		return w, nil, nil
	default:
		return nil, nil, fmt.Errorf("unsupported compression %q", compression)
	}
}

func newCompressionReader(compression string, r io.Reader) (io.Reader, func() error, error) {
	switch strings.ToLower(strings.TrimSpace(compression)) {
	case "", "zstd", "zstd-fast":
		dec, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(runtime.NumCPU()))
		if err != nil {
			return nil, nil, err
		}
		return dec, func() error { dec.Close(); return nil }, nil
	case "gzip", "gz":
		gr, err := gzip.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return gr, gr.Close, nil
	case "none", "tar":
		return r, nil, nil
	default:
		return nil, nil, fmt.Errorf("unsupported compression %q", compression)
	}
}
