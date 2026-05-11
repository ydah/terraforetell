package github

import (
	bytebuf "bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/ydah/terraforetell/internal/report"
)

const DefaultCommentMarker = "<!-- terraforetell-report -->"

type Context struct {
	Repo     string
	PRNumber string
	Token    string
}

type UpsertOptions struct {
	Report   report.Report
	Repo     string
	PRNumber string
	Token    string
	Marker   string
	DryRun   bool
}

type UpsertResult struct {
	Action string `json:"action"`
	ID     int64  `json:"id,omitempty"`
	Body   string `json:"body,omitempty"`
}

type comment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
}

func RenderComment(rep report.Report, marker string) string {
	if marker == "" {
		marker = DefaultCommentMarker
	}
	return marker + "\n" + report.Markdown(rep)
}

func UpsertPullRequestComment(options UpsertOptions) (UpsertResult, error) {
	if options.Repo == "" {
		return UpsertResult{}, fmt.Errorf("GitHub repo is required, for example owner/repo")
	}
	if options.PRNumber == "" {
		return UpsertResult{}, fmt.Errorf("GitHub pull request number is required")
	}
	if options.Marker == "" {
		options.Marker = DefaultCommentMarker
	}
	body := RenderComment(options.Report, options.Marker)
	if options.DryRun {
		return UpsertResult{Action: "dry-run", Body: body}, nil
	}
	if options.Token == "" {
		return UpsertResult{}, fmt.Errorf("GitHub token is required unless --dry-run is used")
	}

	var comments []comment
	if err := request("GET", "/repos/"+options.Repo+"/issues/"+options.PRNumber+"/comments?per_page=100", options.Token, nil, &comments); err != nil {
		return UpsertResult{}, err
	}
	for _, existing := range comments {
		if strings.Contains(existing.Body, options.Marker) {
			var updated comment
			if err := request("PATCH", "/repos/"+options.Repo+"/issues/comments/"+strconv.FormatInt(existing.ID, 10), options.Token, map[string]string{"body": body}, &updated); err != nil {
				return UpsertResult{}, err
			}
			return UpsertResult{Action: "updated", ID: updated.ID, Body: body}, nil
		}
	}
	var created comment
	if err := request("POST", "/repos/"+options.Repo+"/issues/"+options.PRNumber+"/comments", options.Token, map[string]string{"body": body}, &created); err != nil {
		return UpsertResult{}, err
	}
	return UpsertResult{Action: "created", ID: created.ID, Body: body}, nil
}

func ContextFromEnv() Context {
	ctx := Context{
		Repo:  os.Getenv("GITHUB_REPOSITORY"),
		Token: os.Getenv("GITHUB_TOKEN"),
	}
	event := map[string]any{}
	if eventPath := os.Getenv("GITHUB_EVENT_PATH"); eventPath != "" {
		bytes, err := os.ReadFile(eventPath)
		if err == nil {
			_ = json.Unmarshal(bytes, &event)
		}
	}
	if pullRequest, ok := event["pull_request"].(map[string]any); ok {
		ctx.PRNumber = numberString(pullRequest["number"])
	}
	if ctx.PRNumber == "" {
		ctx.PRNumber = numberString(event["number"])
	}
	if ctx.PRNumber == "" {
		match := regexp.MustCompile(`refs/pull/(\d+)/`).FindStringSubmatch(os.Getenv("GITHUB_REF"))
		if match != nil {
			ctx.PRNumber = match[1]
		}
	}
	return ctx
}

func request(method, pathName, token string, body any, target any) error {
	var payload io.Reader
	if body != nil {
		payloadBytes, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytebuf.NewReader(payloadBytes)
	}
	req, err := http.NewRequest(method, "https://api.github.com"+pathName, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "terraforetell")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	bytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub API %s %s failed %d: %s", method, pathName, resp.StatusCode, string(bytes))
	}
	if target == nil || len(bytes) == 0 {
		return nil
	}
	return json.Unmarshal(bytes, target)
}

func numberString(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int:
		return strconv.Itoa(typed)
	case string:
		return typed
	default:
		return ""
	}
}
