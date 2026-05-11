package github

import (
	"strings"
	"testing"

	"github.com/ydah/terraforetell/internal/report"
)

func TestRenderCommentIncludesStableMarker(t *testing.T) {
	body := RenderComment(report.New("", "", nil, nil, nil, nil), "")
	if !strings.HasPrefix(body, DefaultCommentMarker) {
		t.Fatalf("body = %s", body)
	}
	if !strings.Contains(body, "TerraForetell Upgrade Impact Report") {
		t.Fatalf("body = %s", body)
	}
}
