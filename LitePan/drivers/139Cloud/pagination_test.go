package cloud139

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestListFilesRejectsRepeatedPageCursor(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"success":true,"code":"200","data":{"items":[],"nextPageCursor":"same"}}`)
	}))
	defer server.Close()
	d := &Driver{client: server.Client(), personalHost: server.URL}
	_, err := d.ListFiles(context.Background(), "/")
	if err == nil || !strings.Contains(err.Error(), "分页游标重复") {
		t.Fatalf("重复游标应返回错误，得到 %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("重复游标应在第二次响应后停止，实际请求 %d 次", got)
	}
}
