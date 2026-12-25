package check

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../testdata/benign.diff")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const validResponse = `{"id":"gen-test","model":"typesafe/jev-1.14-20261014","provider":"TypeSafe","answers":{"security_triage":{"type":"choice","choice":"no_obvious_red_flags","probabilities":{"no_obvious_red_flags":0.95,"needs_manual_review":0.05,"suspicious_behavior":0},"confidence":0.92}},"usage":{"input_tokens":100,"output_tokens":53,"cost":0.00001}}`

func skipIfOfflineSandbox(t *testing.T) {
	t.Helper()
	if os.Getenv("MAUR_STAGE") == "check" {
		t.Skip("loopback socket blocked in offline maur check sandbox")
	}
}

func TestRequestContract(t *testing.T) {
	skipIfOfflineSandbox(t)
	data := fixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/alpha/decisions" || r.Method != "POST" {
			t.Error("wrong endpoint/method")
		}
		if r.Header.Get("Authorization") != "Bearer private-test-key" {
			t.Error("missing auth")
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Error("wrong content type")
		}
		var body struct {
			Model     string
			State     map[string]string
			Questions map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != DefaultModel || body.State["git_diff"] != string(data) || len(body.State) != 2 {
			t.Error("unexpected state or model", body)
		}
		encoded, _ := json.Marshal(body.Questions)
		want, _ := json.Marshal(map[string]any{"security_triage": Question()})
		if !bytes.Equal(encoded, want) {
			t.Error("question drift")
		}
		// Stable category semantics, separate from human-facing short labels.
		criteria := Question()["criteria"].(map[string]string)
		if len(criteria) != 3 || !strings.Contains(criteria[Nothing], "does not certify upstream source safety") ||
			!strings.Contains(criteria[Manual], "specific unresolved security concern") ||
			!strings.Contains(criteria[Suspicious], "concrete signs") {
			t.Error("rubric drift")
		}
		io.WriteString(w, validResponse)
	}))
	defer server.Close()
	client := NewClient("private-test-key", DefaultModel, time.Second)
	client.URL = server.URL + "/api/alpha/decisions"
	got, err := client.Assess(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || got.Decision != Nothing || got.DiffSHA256 != Hash(data) || got.PromptVersion != PromptVersion ||
		got.Probabilities[Nothing] != 0.95 || got.Confidence == nil || *got.Confidence != 0.92 {
		t.Fatalf("bad result: %+v", got)
	}
}

func TestQuestionMatchesOriginalExperiment(t *testing.T) {
	data, err := os.ReadFile("../../testdata/security-triage-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]any
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	actual, _ := json.Marshal(map[string]any{"security_triage": Question()})
	want, _ := json.Marshal(golden)
	if !bytes.Equal(actual, want) {
		t.Fatal("security-triage-v1 rubric changed")
	}
}

func TestBadResponsesNeverBecomeSafe(t *testing.T) {
	cases := map[string]string{
		"missing answers":     `{}`,
		"missing probability": strings.Replace(validResponse, `"suspicious_behavior":0`, `"unexpected":0`, 1),
		"null probability":    strings.Replace(validResponse, `"suspicious_behavior":0`, `"suspicious_behavior":null`, 1),
		"negative":            strings.Replace(validResponse, `"suspicious_behavior":0`, `"suspicious_behavior":-0.1`, 1),
		"sum":                 strings.Replace(validResponse, `"no_obvious_red_flags":0.95`, `"no_obvious_red_flags":0.3`, 1),
		"wrong winner":        strings.Replace(validResponse, `"choice":"no_obvious_red_flags"`, `"choice":"suspicious_behavior"`, 1),
		"unknown choice":      strings.Replace(validResponse, `"choice":"no_obvious_red_flags"`, `"choice":"safe"`, 1),
		"chat model":          strings.Replace(validResponse, `typesafe/jev-1.14-20261014`, `typesafe/jev-router`, 1),
		"wrong type":          strings.Replace(validResponse, `"type":"choice"`, `"type":"refusal"`, 1),
		"bad confidence":      strings.Replace(validResponse, `"confidence":0.92`, `"confidence":2`, 1),
		"negative cost":       strings.Replace(validResponse, `"cost":0.00001`, `"cost":-1`, 1),
		"provider error":      strings.TrimSuffix(validResponse, "}") + `,"error":{"message":"secret"}}`,
		"trailing content":    validResponse + `{}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if r, err := decode([]byte(data)); err == nil || r != nil {
				t.Fatalf("accepted malformed response: %s", data)
			}
		})
	}
}

func TestHTTPErrorsAndRedirectsDoNotLeakOrRetry(t *testing.T) {
	skipIfOfflineSandbox(t)
	for _, status := range []int{http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(status)
				io.WriteString(w, "private-test-key and malicious response")
			}))
			defer server.Close()
			client := NewClient("private-test-key", DefaultModel, time.Second)
			client.URL = server.URL
			result, err := client.Assess(context.Background(), fixture(t))
			if result != nil || err == nil || calls != 1 || strings.Contains(err.Error(), "private-test-key") {
				t.Fatalf("unsafe error: %v", err)
			}
		})
	}
	followed := false
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed = true }))
	defer sink.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	client := NewClient("key", DefaultModel, time.Second)
	client.URL = redirect.URL
	if _, err := client.Assess(context.Background(), fixture(t)); err == nil || followed {
		t.Fatal("redirect followed")
	}
}

func TestMissingKeyAndRouterRejectedBeforeNetwork(t *testing.T) {
	for _, tc := range []struct{ key, model string }{{"", DefaultModel}, {"key", "typesafe/jev-router"}, {"bad\nkey", DefaultModel}} {
		client := NewClient(tc.key, tc.model, time.Second)
		client.URL = "http://127.0.0.1:1"
		if _, err := client.Assess(context.Background(), fixture(t)); err == nil {
			t.Fatal("invalid auth/model accepted")
		}
	}
}

func TestCancellationAndResponseLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := NewClient("key", DefaultModel, time.Second)
	if _, err := client.Assess(ctx, fixture(t)); err != context.Canceled {
		t.Fatalf("cancellation lost: %v", err)
	}
	if os.Getenv("MAUR_STAGE") == "check" {
		return
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("x", (1<<20)+1)) }))
	defer server.Close()
	client.URL = server.URL
	if _, err := client.Assess(context.Background(), fixture(t)); err == nil {
		t.Fatal("oversized response accepted")
	}
}

func TestBinaryWarningAndNoFabricatedConfidence(t *testing.T) {
	skipIfOfflineSandbox(t)
	data, err := os.ReadFile("../../testdata/validator-reconstruction.diff")
	if err != nil {
		t.Fatal(err)
	}
	response := strings.Replace(validResponse, `,"confidence":0.92`, "", 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, response) }))
	defer server.Close()
	client := NewClient("key", DefaultModel, time.Second)
	client.URL = server.URL
	result, err := client.Assess(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 1 || result.Confidence != nil {
		t.Fatal("missing binary warning or invented confidence")
	}
}
