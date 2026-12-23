package playback

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"litepan/internal/domain"
)

func TestProbeLinkHeadAndRangeFallback(t *testing.T) {
	var methods []string
	var rangeHeader string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Header.Get("X-Test-Header") != "probe-secret" || r.UserAgent() != "TestPlayer/1.0" {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodGet {
			rangeHeader = r.Header.Get("Range")
		}
		if r.Method == http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Content-Range", "bytes 0-0/100")
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("x"))
	}))
	defer upstream.Close()
	svc := NewService(nil, nil)
	link := domain.DownloadInfo{URL: upstream.URL + "/secret-signature", Headers: http.Header{"X-Test-Header": {"probe-secret"}}}
	result := svc.probeLink(context.Background(), link, "TestPlayer/1.0")
	if !result.OK || result.Status != http.StatusPartialContent || result.Method != http.MethodGet {
		t.Fatalf("probe result = %+v", result)
	}
	if len(methods) != 2 || methods[0] != http.MethodHead || methods[1] != http.MethodGet || rangeHeader != "bytes=0-0" {
		t.Fatalf("requests = %#v, range=%q", methods, rangeHeader)
	}
	if result.ContentType != "video/x-matroska" || result.ContentRange != "bytes 0-0/100" || result.AcceptRanges != "bytes" {
		t.Fatalf("headers = %+v", result)
	}
	if strings.Contains(result.Error, "secret-signature") {
		t.Fatalf("probe error leaked URL: %q", result.Error)
	}
}

func TestProbeLinkDoesNotFollowNonHTTPRedirect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "file:///etc/passwd")
		w.WriteHeader(http.StatusFound)
	}))
	defer upstream.Close()
	svc := NewService(nil, nil)
	result := svc.probeLink(context.Background(), domain.DownloadInfo{URL: upstream.URL + "/video"}, "TestPlayer/1.0")
	if result.OK || result.Error == "" {
		t.Fatalf("result = %+v", result)
	}
}
