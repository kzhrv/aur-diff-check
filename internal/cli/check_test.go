package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"aur-diff-check/internal/check"
)

const apiResponse = `{"model":"typesafe/jev-1.14-test","answers":{"security_triage":{"type":"choice","choice":"suspicious_behavior","probabilities":{"suspicious_behavior":0.6,"needs_manual_review":0.39,"no_obvious_red_flags":0.01},"confidence":0.4}}}`

func skipIfOfflineSandbox(t *testing.T) {
	t.Helper()
	if os.Getenv("MAUR_STAGE") == "check" {
		t.Skip("loopback socket blocked in offline maur check sandbox")
	}
}

func TestCLIJSONPreservesKeysAndNeverBlocksForScore(t *testing.T) {
	skipIfOfflineSandbox(t)
	data, err := os.ReadFile("../../testdata/validator-reconstruction.diff")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; io.WriteString(w, apiResponse) }))
	defer server.Close()
	factory := func(key, model string, timeout time.Duration) *check.Client {
		client := check.NewClient(key, model, timeout)
		client.URL = server.URL
		return client
	}
	var out, stderr bytes.Buffer
	code := Check(context.Background(), []string{"--format=json", "--label=display-only"}, bytes.NewReader(data),
		&out, &stderr, func(string) string { return "test-key" }, false, factory)
	if code != 0 || calls != 1 {
		t.Fatalf("code=%d: %s", code, stderr.String())
	}
	var result check.Result
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Decision != check.Suspicious || result.Label != "display-only" || result.Probabilities[check.Manual] != 0.39 {
		t.Fatal("changed decision categories")
	}
}

func TestCLIInvalidInputMissingKeyAndArguments(t *testing.T) {
	data, err := os.ReadFile("../../testdata/benign.diff")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		data []byte
		key  string
	}{
		{"empty", []string{"--format=json"}, nil, "key"},
		{"key", []string{"--format=json"}, data, ""},
		{"oversize", []string{"--format=json", "--max-diff-bytes=1"}, data, "key"},
		{"positional", []string{"file.diff"}, data, "key"},
		{"batch", []string{"first.diff", "second.diff"}, data, "key"},
		{"format", []string{"--format=xml"}, data, "key"},
		{"timeout", []string{"--timeout=0s"}, data, "key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Check(context.Background(), tc.args, bytes.NewReader(tc.data), &out, &stderr, func(string) string { return tc.key }, false, check.NewClient)
			if code != 2 {
				t.Fatalf("expected operational failure, got %d", code)
			}
			if strings.Contains(out.String(), `"status":"checked"`) || strings.Contains(out.String(), `"no_obvious_red_flags":1`) {
				t.Fatal("manufactured safe score")
			}
		})
	}
}

func TestReviewRequiresTTYBeforeAnyRequest(t *testing.T) {
	called := false
	factory := func(key, model string, timeout time.Duration) *check.Client {
		called = true
		return check.NewClient(key, model, timeout)
	}
	var out bytes.Buffer
	code := Review(context.Background(), nil, bytes.NewReader(manifestJSON(t)), &out, &out, os.Getenv, false,
		func() (io.ReadWriteCloser, error) { return nil, errors.New("no tty") }, factory)
	if code != 1 || called || !strings.Contains(out.String(), "no controlling terminal") {
		t.Fatal("noninteractive approval or API charge")
	}
}

func manifestJSON(t *testing.T) []byte {
	t.Helper()
	diff, err := os.ReadFile("../../testdata/benign.diff")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"schema_version": 1, "bases": []map[string]any{{"base": "demo", "diff_base64": diff}}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestHelpNeedsNeitherKeyNorInput(t *testing.T) {
	var out bytes.Buffer
	code := Check(context.Background(), []string{"--help"}, strings.NewReader(""), &out, &out, func(string) string { return "" }, false, check.NewClient)
	if code != 0 || !strings.Contains(out.String(), "One net diff") {
		t.Fatal("help failed")
	}
}
