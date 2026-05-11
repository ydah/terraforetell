package releasenotes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/ydah/terraforetell/internal/domain"
	"github.com/ydah/terraforetell/internal/semver"
)

type Release struct {
	Version     string `json:"version"`
	Name        string `json:"name"`
	TagName     string `json:"tag_name,omitempty"`
	URL         string `json:"url,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Body        string `json:"body,omitempty"`
}

type ProviderNotes struct {
	Provider    string    `json:"provider"`
	Repo        string    `json:"repo"`
	FromVersion string    `json:"from_version,omitempty"`
	ToVersion   string    `json:"to_version,omitempty"`
	Releases    []Release `json:"releases"`
}

type CollectResult struct {
	ReleaseNotes []any
	Limitations  []string
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Body        string `json:"body"`
}

func ProviderRepoForSource(source string) string {
	normalized := strings.TrimPrefix(source, "registry.terraform.io/")
	parts := strings.Split(normalized, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + "/terraform-provider-" + parts[1]
}

func FetchProviderReleaseNotes(source, repo, fromVersion, toVersion, token string) (ProviderNotes, error) {
	releaseRepo := repo
	if releaseRepo == "" {
		releaseRepo = ProviderRepoForSource(source)
	}
	if releaseRepo == "" {
		return ProviderNotes{}, fmt.Errorf("cannot infer release note repository for provider %s", source)
	}
	releases, err := githubReleases(releaseRepo, token)
	if err != nil {
		return ProviderNotes{}, err
	}
	selected := make([]Release, 0, len(releases))
	for _, release := range releases {
		normalized := normalizeRelease(release)
		if normalized.Version == "" || !semver.InRange(normalized.Version, fromVersion, toVersion) {
			continue
		}
		selected = append(selected, normalized)
	}
	sort.Slice(selected, func(i, j int) bool {
		return semver.Compare(selected[i].Version, selected[j].Version) < 0
	})
	return ProviderNotes{
		Provider:    source,
		Repo:        releaseRepo,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Releases:    selected,
	}, nil
}

func Collect(candidates []domain.Candidate, token string) CollectResult {
	var result CollectResult
	for _, candidate := range candidates {
		if candidate.Kind != "provider" || candidate.FromVersion == "" || candidate.ToVersion == "" {
			continue
		}
		notes, err := FetchProviderReleaseNotes(candidate.Source, "", candidate.FromVersion, candidate.ToVersion, token)
		if err != nil {
			result.Limitations = append(result.Limitations, "release notes skipped for "+candidate.Source+": "+err.Error())
			continue
		}
		result.ReleaseNotes = append(result.ReleaseNotes, notes)
	}
	return result
}

func Markdown(notes ProviderNotes) string {
	var builder strings.Builder
	for _, release := range notes.Releases {
		builder.WriteString("- " + release.Name)
		if release.URL != "" {
			builder.WriteString(" (" + release.URL + ")")
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

func githubReleases(repo, token string) ([]githubRelease, error) {
	req, err := http.NewRequest("GET", "https://api.github.com/repos/"+repo+"/releases?per_page=100", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "terraforetell")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	bytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub releases request failed %d: %s", resp.StatusCode, string(bytes))
	}
	var releases []githubRelease
	return releases, json.Unmarshal(bytes, &releases)
}

func normalizeRelease(release githubRelease) Release {
	name := release.Name
	if name == "" {
		name = release.TagName
	}
	return Release{
		Version:     semver.NormalizeReleaseVersion(firstNonEmpty(release.TagName, release.Name)),
		Name:        name,
		TagName:     release.TagName,
		URL:         release.HTMLURL,
		PublishedAt: release.PublishedAt,
		Body:        summarizeBody(release.Body),
	}
}

func summarizeBody(body string) string {
	if body == "" {
		return ""
	}
	lines := strings.Split(body, "\n")
	kept := make([]string, 0, min(len(lines), 20))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			kept = append(kept, line)
		}
		if len(kept) == 20 {
			break
		}
	}
	return strings.Join(kept, "\n")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
