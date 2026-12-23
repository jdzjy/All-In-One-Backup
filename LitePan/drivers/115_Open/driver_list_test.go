package pan115open

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type scriptedRoundTripper struct {
	responses []string
	requests  []url.Values
}

func (rt *scriptedRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.requests = append(rt.requests, req.URL.Query())
	i := len(rt.requests) - 1
	if i >= len(rt.responses) {
		return nil, fmt.Errorf("unexpected request %d", i+1)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(rt.responses[i])),
		Header:     make(http.Header),
		Request:    req,
	}, nil
}

func listResponse115Open(count int, ids ...string) string {
	items := make([]string, 0, len(ids))
	for _, id := range ids {
		items = append(items, fmt.Sprintf(`{"file_id":%q,"file_name":%q}`, id, id+".mkv"))
	}
	return fmt.Sprintf(`{"state":true,"count":%d,"data":[%s]}`, count, strings.Join(items, ","))
}

func TestListFilesContinuesShortPageWhenTotalCountKnown(t *testing.T) {
	rt := &scriptedRoundTripper{responses: []string{
		listResponse115Open(4, "a", "b"),
		listResponse115Open(4, "c", "d"),
	}}
	d := &Driver{client: &http.Client{Transport: rt}}

	items, err := d.ListFiles(context.Background(), "root")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("列目录返回 %d 项，期望 4", len(items))
	}
	if len(rt.requests) != 2 {
		t.Fatalf("短页后应继续读取，请求次数 = %d，期望 2", len(rt.requests))
	}
	if got := rt.requests[1].Get("offset"); got != "2" {
		t.Fatalf("第二页 offset = %q，期望 2", got)
	}
}

func TestListFilesRetriesEarlyEmptyPage(t *testing.T) {
	rt := &scriptedRoundTripper{responses: []string{
		listResponse115Open(3, "a", "b"),
		listResponse115Open(3),
		listResponse115Open(3, "c"),
	}}
	d := &Driver{client: &http.Client{Transport: rt}}

	items, err := d.ListFiles(context.Background(), "root")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("列目录返回 %d 项，期望 3", len(items))
	}
	if got := rt.requests[2].Get("offset"); got != rt.requests[1].Get("offset") {
		t.Fatalf("空页重试应使用同一 offset：%q -> %q", rt.requests[1].Get("offset"), got)
	}
}

func TestListFilesKeepsTotalOnFirstPageRetry(t *testing.T) {
	for _, retry := range []string{listResponse115Open(0), listResponse115Open(0, "a"), listResponse115Open(3)} {
		rt := &scriptedRoundTripper{responses: []string{listResponse115Open(3), retry, listResponse115Open(0), listResponse115Open(0)}}
		d := &Driver{client: &http.Client{Transport: rt}}
		if items, err := d.ListFiles(t.Context(), "root"); err == nil || !strings.Contains(err.Error(), "目录列表不完整") || len(items) > 0 {
			t.Fatalf("首屏复查丢失总数，返回不完整列表 %v, %v", items, err)
		}
	}
}
