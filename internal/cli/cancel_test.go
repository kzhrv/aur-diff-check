package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"aur-diff-check/internal/check"
)

type testTTY struct {
	reader   *io.PipeReader
	prompted chan struct{}
	once     sync.Once
}

func (t *testTTY) Read(p []byte) (int, error) { return t.reader.Read(p) }
func (t *testTTY) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "Proceed with these package sources?") {
		t.once.Do(func() { close(t.prompted) })
	}
	return len(p), nil
}
func (t *testTTY) Close() error { return t.reader.Close() }

func TestCancellationUnblocksTerminalPrompt(t *testing.T) {
	skipIfOfflineSandbox(t)
	input := manifestJSON(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, apiResponse) }))
	defer server.Close()
	factory := func(key, model string, timeout time.Duration) *check.Client {
		c := check.NewClient(key, model, timeout)
		c.URL = server.URL
		return c
	}
	reader, writer := io.Pipe()
	defer writer.Close()
	tty := &testTTY{reader: reader, prompted: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var output bytes.Buffer
	result := make(chan int, 1)
	go func() {
		result <- Review(ctx, nil, bytes.NewReader(input), &output, &output, func(string) string { return "test-key" }, false,
			func() (io.ReadWriteCloser, error) { return tty, nil }, factory)
	}()
	select {
	case <-tty.prompted:
		cancel()
	case code := <-result:
		t.Fatalf("returned before prompt (%d): %s", code, output.String())
	case <-time.After(5 * time.Second):
		t.Fatal("never reached confirmation")
	}
	select {
	case code := <-result:
		if code != 1 || !strings.Contains(output.String(), "context canceled") {
			t.Fatalf("bad cancellation (%d): %s", code, output.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation left terminal read blocked")
	}
}
