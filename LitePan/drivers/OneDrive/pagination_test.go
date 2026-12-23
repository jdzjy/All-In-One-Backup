package onedrive

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type paginationRoundTripFunc func(*http.Request) (*http.Response, error)

func (f paginationRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestListFilesRejectsRepeatedNextLink(t *testing.T) {
	var calls atomic.Int32
	d := &Driver{client: &http.Client{Transport: paginationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"value":[],"@odata.nextLink":"https://graph.microsoft.com/v1.0/repeat"}`)),
			Request:    r,
		}, nil
	})}}
	_, err := d.ListFiles(context.Background(), "root")
	if err == nil || !strings.Contains(err.Error(), "分页链接重复") {
		t.Fatalf("重复分页链接应返回错误，得到 %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("重复分页链接应在第二次响应后停止，实际请求 %d 次", got)
	}
}
