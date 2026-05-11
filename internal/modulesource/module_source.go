package modulesource

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ydah/terraforetell/internal/semver"
)

type ParsedSource struct {
	Raw    string
	Query  string
	Subdir string
	Ref    string
}

type RegistrySource struct {
	Host      string
	Namespace string
	Name      string
	Provider  string
	Subdir    string
}

type ResolvedSource struct {
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	Version  string `json:"version,omitempty"`
	Root     string `json:"root"`
	CacheDir string `json:"cacheDir,omitempty"`
}

type Pair struct {
	OldResolved ResolvedSource
	NewResolved ResolvedSource
}

func ResolvePair(source, oldSource, newSource, fromVersion, toVersion, baseDir, cacheDir, token string) (Pair, error) {
	if source == "" && (oldSource == "" || newSource == "") {
		return Pair{}, fmt.Errorf("module source resolver requires --source or both --old-source and --new-source")
	}
	oldResolved, err := Resolve(firstNonEmpty(oldSource, source), fromVersion, baseDir, cacheDir, token)
	if err != nil {
		return Pair{}, err
	}
	newResolved, err := Resolve(firstNonEmpty(newSource, source), toVersion, baseDir, cacheDir, token)
	if err != nil {
		return Pair{}, err
	}
	return Pair{OldResolved: oldResolved, NewResolved: newResolved}, nil
}

func Resolve(source, version, baseDir, cacheDir, token string) (ResolvedSource, error) {
	if source == "" {
		return ResolvedSource{}, fmt.Errorf("module source is required")
	}
	if cacheDir == "" {
		cacheDir = filepath.Join(baseDir, ".terraforetell", "module-cache")
	}
	if isLocalSource(source) {
		root := filepath.Join(baseDir, source)
		if filepath.IsAbs(source) {
			root = source
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return ResolvedSource{}, fmt.Errorf("local module source not found: %s", root)
		}
		return ResolvedSource{Kind: "local", Source: source, Version: version, Root: root}, nil
	}
	if isGitSource(source) {
		return resolveGit(source, version, baseDir, cacheDir)
	}
	return resolveRegistry(source, version, cacheDir, firstNonEmpty(token, registryTokenForSource(source)))
}

func Parse(source string) ParsedSource {
	withoutPrefix := strings.TrimPrefix(source, "git::")
	schemeIndex := strings.Index(withoutPrefix, "://")
	searchFrom := 0
	if schemeIndex != -1 {
		searchFrom = schemeIndex + 3
	}
	subdirIndex := strings.Index(withoutPrefix[searchFrom:], "//")
	if subdirIndex != -1 {
		subdirIndex += searchFrom
	}
	sourceWithQuery := withoutPrefix
	subdirAndQuery := ""
	if subdirIndex != -1 {
		sourceWithQuery = withoutPrefix[:subdirIndex]
		subdirAndQuery = withoutPrefix[subdirIndex+2:]
	}
	queryIndex := strings.Index(sourceWithQuery, "?")
	raw := sourceWithQuery
	rawQuery := ""
	if queryIndex != -1 {
		raw = sourceWithQuery[:queryIndex]
		rawQuery = sourceWithQuery[queryIndex+1:]
	}
	subdir := subdirAndQuery
	subdirQuery := ""
	if index := strings.Index(subdirAndQuery, "?"); index != -1 {
		subdir = subdirAndQuery[:index]
		subdirQuery = subdirAndQuery[index+1:]
	}
	query := strings.Join(filterEmpty([]string{rawQuery, subdirQuery}), "&")
	params, _ := url.ParseQuery(query)
	return ParsedSource{Raw: raw, Query: query, Subdir: subdir, Ref: params.Get("ref")}
}

func ParseRegistry(source string) (RegistrySource, error) {
	parsed := Parse(source)
	parts := filterEmpty(strings.Split(parsed.Raw, "/"))
	if len(parts) == 3 {
		return RegistrySource{Host: "registry.terraform.io", Namespace: parts[0], Name: parts[1], Provider: parts[2], Subdir: parsed.Subdir}, nil
	}
	if len(parts) == 4 {
		return RegistrySource{Host: parts[0], Namespace: parts[1], Name: parts[2], Provider: parts[3], Subdir: parsed.Subdir}, nil
	}
	return RegistrySource{}, fmt.Errorf("unsupported registry module source: %s", source)
}

func resolveGit(source, version, baseDir, cacheDir string) (ResolvedSource, error) {
	parsed := Parse(source)
	ref := firstNonEmpty(version, parsed.Ref)
	cacheKey := cacheKeyFor("git", parsed.Raw, firstNonEmpty(ref, "HEAD"))
	destination := filepath.Join(cacheDir, cacheKey)
	root := destination
	if parsed.Subdir != "" {
		root = filepath.Join(destination, parsed.Subdir)
	}
	if _, err := os.Stat(destination); err != nil {
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return ResolvedSource{}, err
		}
		args := []string{"clone", "--depth", "1"}
		if ref != "" {
			args = append(args, "--branch", ref)
		}
		args = append(args, parsed.Raw, destination)
		cmd := exec.Command("git", args...)
		cmd.Dir = baseDir
		output, err := cmd.CombinedOutput()
		if err != nil {
			return ResolvedSource{}, fmt.Errorf("git module clone failed for %s: %s", redactURL(parsed.Raw), strings.TrimSpace(string(output)))
		}
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return ResolvedSource{}, fmt.Errorf("git module subdir not found: %s", root)
	}
	return ResolvedSource{Kind: "git", Source: source, Version: ref, Root: root, CacheDir: destination}, nil
}

func resolveRegistry(source, version, cacheDir, token string) (ResolvedSource, error) {
	registry, err := ParseRegistry(source)
	if err != nil {
		return ResolvedSource{}, err
	}
	selected := version
	if selected == "" {
		selected, err = latestRegistryVersion(registry, token)
		if err != nil {
			return ResolvedSource{}, err
		}
	}
	cacheKey := cacheKeyFor("registry", source, selected)
	destination := filepath.Join(cacheDir, cacheKey)
	root := destination
	if registry.Subdir != "" {
		root = filepath.Join(destination, registry.Subdir)
	}
	if info, err := os.Stat(root); err == nil && info.IsDir() {
		return ResolvedSource{Kind: "registry", Source: source, Version: selected, Root: root, CacheDir: destination}, nil
	}
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return ResolvedSource{}, err
	}
	location, err := registryDownloadLocation(registry, selected, token)
	if err != nil {
		return ResolvedSource{}, err
	}
	if err := materializeDownloadLocation(location, destination, cacheDir); err != nil {
		return ResolvedSource{}, err
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return ResolvedSource{}, fmt.Errorf("registry module subdir not found after download: %s", root)
	}
	return ResolvedSource{Kind: "registry", Source: source, Version: selected, Root: root, CacheDir: destination}, nil
}

func registryDownloadLocation(registry RegistrySource, version, token string) (string, error) {
	path := fmt.Sprintf("https://%s/v1/modules/%s/%s/%s/%s/download", registry.Host, registry.Namespace, registry.Name, registry.Provider, version)
	resp, err := registryRequest(path, token)
	if err != nil {
		return "", err
	}
	location := resp.Header.Get("x-terraform-get")
	_ = resp.Body.Close()
	if location == "" {
		return "", fmt.Errorf("registry did not return x-terraform-get for %s/%s/%s", registry.Namespace, registry.Name, registry.Provider)
	}
	return location, nil
}

func latestRegistryVersion(registry RegistrySource, token string) (string, error) {
	path := fmt.Sprintf("https://%s/v1/modules/%s/%s/%s/versions", registry.Host, registry.Namespace, registry.Name, registry.Provider)
	resp, err := registryRequest(path, token)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	bytes, _ := io.ReadAll(resp.Body)
	var body struct {
		Modules []struct {
			Versions []struct {
				Version string `json:"version"`
			} `json:"versions"`
		} `json:"modules"`
		Versions []struct {
			Version string `json:"version"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(bytes, &body); err != nil {
		return "", err
	}
	var versions []string
	for _, module := range body.Modules {
		for _, version := range module.Versions {
			if version.Version != "" {
				versions = append(versions, version.Version)
			}
		}
	}
	for _, version := range body.Versions {
		if version.Version != "" {
			versions = append(versions, version.Version)
		}
	}
	sort.Slice(versions, func(i, j int) bool { return semver.Compare(versions[i], versions[j]) < 0 })
	if len(versions) == 0 {
		return "", fmt.Errorf("registry returned no versions for %s/%s/%s", registry.Namespace, registry.Name, registry.Provider)
	}
	return versions[len(versions)-1], nil
}

func registryRequest(path, token string) (*http.Response, error) {
	req, err := http.NewRequest("GET", path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		defer resp.Body.Close()
		bytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("registry request failed %d: %s", resp.StatusCode, string(bytes))
	}
	return resp, nil
}

func materializeDownloadLocation(location, destination, cacheDir string) error {
	if isGitSource(location) {
		resolved, err := resolveGit(location, "", destination, cacheDir)
		if err != nil {
			return err
		}
		return copyDirectory(resolved.Root, destination)
	}
	archivePath := filepath.Join(destination, "module-download")
	if err := downloadFile(location, archivePath); err != nil {
		return err
	}
	return extractArchive(archivePath, destination)
}

func downloadFile(location, destination string) error {
	resp, err := http.Get(location)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed %d: %s", resp.StatusCode, location)
	}
	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(file, resp.Body)
	return err
}

func extractArchive(archivePath, destination string) error {
	if archiveLooksLikeZip(archivePath) {
		return extractZip(archivePath, destination)
	}
	if err := extractTarGzip(archivePath, destination); err == nil {
		return nil
	}
	return extractTar(archivePath, destination)
}

func extractZip(archivePath, destination string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, file := range reader.File {
		target := filepath.Join(destination, file.Name)
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		source, err := file.Open()
		if err != nil {
			return err
		}
		if err := writeStream(target, source, file.Mode()); err != nil {
			_ = source.Close()
			return err
		}
		_ = source.Close()
	}
	return nil
}

func extractTarGzip(archivePath, destination string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer reader.Close()
	return extractTarReader(reader, destination)
}

func extractTar(archivePath, destination string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	return extractTarReader(file, destination)
}

func extractTarReader(reader io.Reader, destination string) error {
	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(destination, header.Name)
		if header.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := writeStream(target, tarReader, header.FileInfo().Mode()); err != nil {
			return err
		}
	}
}

func writeStream(target string, source io.Reader, mode os.FileMode) error {
	file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(file, source)
	return err
}

func copyDirectory(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == ".git" && entry.IsDir() {
			return filepath.SkipDir
		}
		relative, err := filepath.Rel(source, path)
		if err != nil || relative == "." {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		sourceBytes, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, sourceBytes, 0o644)
	})
}

func archiveLooksLikeZip(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	buffer := make([]byte, 4)
	n, _ := file.Read(buffer)
	return n >= 2 && buffer[0] == 0x50 && buffer[1] == 0x4b
}

func isLocalSource(source string) bool {
	return strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") || filepath.IsAbs(source)
}

func isGitSource(source string) bool {
	parsed := Parse(source)
	return strings.HasPrefix(source, "git::") ||
		strings.HasSuffix(parsed.Raw, ".git") ||
		strings.HasPrefix(parsed.Raw, "ssh://") ||
		strings.HasPrefix(parsed.Raw, "git@")
}

func registryTokenForSource(source string) string {
	host := "registry.terraform.io"
	if registry, err := ParseRegistry(source); err == nil {
		host = registry.Host
	}
	hostKey := strings.ReplaceAll(host, ".", "_")
	for _, key := range []string{"TF_TOKEN_" + host, "TF_TOKEN_" + hostKey, "TERRAFORM_REGISTRY_TOKEN", "TFE_TOKEN"} {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func cacheKeyFor(parts ...string) string {
	hash := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(hash[:])[:16]
}

func redactURL(value string) string {
	prefix := strings.Index(value, "://")
	at := strings.Index(value, "@")
	if prefix != -1 && at > prefix {
		return value[:prefix+3] + "<redacted>" + value[at:]
	}
	return value
}

func filterEmpty(values []string) []string {
	var result []string
	for _, value := range values {
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
