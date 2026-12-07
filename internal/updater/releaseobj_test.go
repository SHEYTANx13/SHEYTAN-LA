package updater

// v1.11.2 (NEXT-004, run 47247596066 work order §5.A) — the release-list
// response classifier.
//
// Observed twice in the operator's app.log (2026-12-03): the GitHub API
// answered a rate-limit/error OBJECT where the lister expected an array,
// and the decode failure surfaced as the cryptic
// "json: cannot unmarshal object into Go value of type []updater.ghRelease".
// The classifier must name the real condition — status first, then body
// shape — while the atom-feed fallback keeps release resolution working.

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func responseWithStatus(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{},
	}
}

// A 403 rate-limit object must be a typed rate-limit error carrying the
// API's own message — never a JSON type-mismatch string.
func TestReleaseListRateLimitObjectClassified(t *testing.T) {
	resp := responseWithStatus(http.StatusForbidden,
		`{"message":"API rate limit exceeded for 203.0.113.9.","documentation_url":"https://docs.github.com/rest/overview/resources-in-the-rest-api#rate-limiting"}`)

	_, err := parseReleaseListResponse(resp, "https://api.github.com/repos/ggml-org/llama.cpp/releases")
	if err == nil {
		t.Fatal("a 403 object body must fail the list call")
	}
	msg := err.Error()
	if !strings.Contains(msg, "rate limit") {
		t.Fatalf("the error must name the rate-limit condition: %v", err)
	}
	if !strings.Contains(msg, "API rate limit exceeded") {
		t.Fatalf("the error must carry the API's own message: %v", err)
	}
	if strings.Contains(msg, "cannot unmarshal") {
		t.Fatalf("the decode-mismatch wording must be gone: %v", err)
	}
}

// A 429 without a message body still names the rate-limit condition.
func TestReleaseList429WithoutBodyClassified(t *testing.T) {
	resp := responseWithStatus(http.StatusTooManyRequests, "")

	_, err := parseReleaseListResponse(resp, "https://api.github.com/repos/ggml-org/llama.cpp/releases")
	if err == nil {
		t.Fatal("a 429 response must fail the list call")
	}
	if !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("the error must name the rate-limit condition: %v", err)
	}
}

// A non-list object on HTTP 200 (the API error shape reaching a success
// status) is classified from its own message.
func TestReleaseListObjectOn200Classified(t *testing.T) {
	resp := responseWithStatus(http.StatusOK,
		`{"message":"Repository access blocked","documentation_url":"https://docs.github.com"}`)

	_, err := parseReleaseListResponse(resp, "https://api.github.com/repos/ggml-org/llama.cpp/releases")
	if err == nil {
		t.Fatal("an object body on HTTP 200 must fail the list call")
	}
	if !strings.Contains(err.Error(), "API error object") || !strings.Contains(err.Error(), "Repository access blocked") {
		t.Fatalf("the error must classify the object shape with its message: %v", err)
	}
	if strings.Contains(err.Error(), "cannot unmarshal") {
		t.Fatalf("the decode-mismatch wording must be gone: %v", err)
	}
}

// A genuine release list still parses and keeps the newest-first order.
func TestReleaseListStillParses(t *testing.T) {
	resp := responseWithStatus(http.StatusOK,
		`[{"tag_name":"b12973","assets":[{"name":"llama-b12973-bin-win-cpu-x64.zip"}]},{"tag_name":"b12929","assets":[]}]`)

	releases, err := parseReleaseListResponse(resp, "https://api.github.com/repos/ggml-org/llama.cpp/releases")
	if err != nil {
		t.Fatalf("a valid list must parse: %v", err)
	}
	if len(releases) != 2 || releases[0].TagName != "b12973" {
		t.Fatalf("unexpected release list: %+v", releases)
	}
}

// A non-200 non-rate-limit status keeps the honest HTTP wording.
func TestReleaseListGenericStatusClassified(t *testing.T) {
	resp := responseWithStatus(http.StatusInternalServerError, `{"message":"boom"}`)

	_, err := parseReleaseListResponse(resp, "https://api.github.com/repos/ggml-org/llama.cpp/releases")
	if err == nil {
		t.Fatal("a 500 must fail the list call")
	}
	if !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("the error must carry the status and the API message: %v", err)
	}
}
