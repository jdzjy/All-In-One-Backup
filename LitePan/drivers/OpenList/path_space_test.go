package openlist

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestPathHelpersKeepTrailingSpaces(t *testing.T) {
	d := &Driver{}
	d.add.RootPath = "/"

	for _, tc := range []struct {
		input, want string
	}{
		{"/电影 ", "/电影 "},
		{"电影 ", "/电影 "},
		{"/电影", "/电影"},
	} {
		got, err := d.normalizePath(tc.input)
		if err != nil || got != tc.want {
			t.Fatalf("normalizePath(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
		}
	}

	groups, err := d.groupByParent([]string{"/电影 ", "/电影"}, "删除")
	if err != nil {
		t.Fatal(err)
	}
	names := groups["/"]
	if len(names) != 2 || names[0] != "电影 " || names[1] != "电影" {
		t.Fatalf("删除参数不应裁掉路径尾空格：%#v", names)
	}
}

func TestRequestsKeepTrailingSpaces(t *testing.T) {
	type request struct {
		path string
		body map[string]any
	}
	var mu sync.Mutex
	var requests []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		requests = append(requests, request{path: r.URL.Path, body: body})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/fs/get" {
			_, _ = io.WriteString(w, `{"code":200,"data":{"name":"电影 ","size":3,"is_dir":true}}`)
			return
		}
		_, _ = io.WriteString(w, `{"code":200,"data":null}`)
	}))
	defer server.Close()

	d := &Driver{token: "test-token"}
	d.add.Address = server.URL
	d.add.RootPath = "/"
	d.client = server.Client()
	ctx := context.Background()
	item, err := d.GetFileInfo(ctx, "/电影 ")
	if err != nil || item.ID != "/电影 " || item.Name != "电影 " {
		t.Fatalf("读取应保留尾空格：item=%+v err=%v", item, err)
	}
	if err := d.DeleteFiles(ctx, []string{"/电影 "}); err != nil {
		t.Fatal(err)
	}
	if err := d.RenameFile(ctx, "/电影 ", "新名 "); err != nil {
		t.Fatal(err)
	}

	if len(requests) != 3 {
		t.Fatalf("请求数 = %d，期望 3：%+v", len(requests), requests)
	}
	if requests[0].body["path"] != "/电影 " {
		t.Fatalf("读取参数丢失尾空格：%+v", requests[0].body)
	}
	names, _ := requests[1].body["names"].([]any)
	if len(names) != 1 || names[0] != "电影 " {
		t.Fatalf("删除参数丢失尾空格：%+v", requests[1].body)
	}
	rename, _ := requests[2].body["path"].(string)
	newName, _ := requests[2].body["name"].(string)
	if rename != "/电影 " || newName != "新名 " {
		t.Fatalf("改名参数丢失尾空格：%+v", requests[2].body)
	}
}
