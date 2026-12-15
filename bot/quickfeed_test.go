package helpbot

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/quickfeed/quickfeed/qf"
)

func TestQuickFeedRejectsUntrustedTLS(t *testing.T) {
	var called atomic.Bool
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called.Store(true) }))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	_, err := newQuickFeed("secret-token", server.URL).client.GetCourses(context.Background(), connect.NewRequest(&qf.Void{}))
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("expected certificate validation error, got %v", err)
	}
	if called.Load() {
		t.Error("sent an authenticated request to an untrusted server")
	}
}
