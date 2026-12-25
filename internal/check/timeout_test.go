package check

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTimeoutDoesNotRetryOrExposeKey(t *testing.T) {
	skipIfOfflineSandbox(t)
	release := make(chan struct{})
	called := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	client := NewClient("private-test-key", DefaultModel, 50*time.Millisecond)
	client.URL = server.URL
	_, err := client.Assess(context.Background(), fixture(t))
	if err == nil || strings.Contains(err.Error(), "private-test-key") {
		t.Fatalf("unsafe timeout: %v", err)
	}
	if len(called) != 1 {
		t.Fatal("timed out request retried")
	}
}
