package baiduopen

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestPathHelpersKeepTrailingSpaces(t *testing.T) {
	d := &Driver{}
	d.add.RootFolderID = "/"
	if got := d.normalizePath("/电影 "); got != "/电影 " {
		t.Fatalf("normalizePath 应保留尾空格，得到 %q", got)
	}
	if got := normalizePaths(d, []string{"/电影 "}); len(got) != 1 || got[0] != "/电影 " {
		t.Fatalf("删除路径应保留尾空格，得到 %#v", got)
	}
	if got := d.childPath("/", "电影 "); got != "/电影 " {
		t.Fatalf("childPath 应保留名称尾空格，得到 %q", got)
	}

	entry := fileEntry{Path: "/电影 ", ServerFilename: "电影 "}
	if entry.itemID() != "/电影 " || entry.entryName() != "电影 " {
		t.Fatalf("列表项 ID/名称应保留尾空格：id=%q name=%q", entry.itemID(), entry.entryName())
	}
	if got := baseName("/电影 "); got != "电影 " {
		t.Fatalf("baseName 应保留尾空格，得到 %q", got)
	}
}

type simRoundTripFunc func(*http.Request) (*http.Response, error)

func (f simRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRequestsKeepTrailingSpaces(t *testing.T) {
	type request struct {
		url  *url.URL
		form url.Values
	}
	var mu sync.Mutex
	var requests []request
	client := &http.Client{Transport: simRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		var raw []byte
		if r.Body != nil {
			raw, _ = io.ReadAll(r.Body)
		}
		form, _ := url.ParseQuery(string(raw))
		mu.Lock()
		requests = append(requests, request{url: r.URL, form: form})
		mu.Unlock()
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"errno":0,"list":[]}`)),
			Request:    r,
		}, nil
	})}

	d := &Driver{client: client, token: "test-token"}
	d.add.RootFolderID = "/"
	ctx := context.Background()
	if items, err := d.ListFiles(ctx, "/电影 "); err != nil || len(items) != 0 {
		t.Fatalf("读取目录失败：items=%v err=%v", items, err)
	}
	if err := d.DeleteFiles(ctx, []string{"/电影 "}); err != nil {
		t.Fatal(err)
	}
	if err := d.RenameFile(ctx, "/电影 ", "新名 "); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatalf("请求数 = %d，期望 3", len(requests))
	}
	if got := requests[0].url.Query().Get("dir"); got != "/电影 " {
		t.Fatalf("列目录参数丢失尾空格：%q", got)
	}
	var deleted []string
	if err := json.Unmarshal([]byte(requests[1].form.Get("filelist")), &deleted); err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 1 || deleted[0] != "/电影 " {
		t.Fatalf("删除参数丢失尾空格：%#v", deleted)
	}
	var renamed []map[string]string
	if err := json.Unmarshal([]byte(requests[2].form.Get("filelist")), &renamed); err != nil {
		t.Fatal(err)
	}
	if len(renamed) != 1 || renamed[0]["path"] != "/电影 " || renamed[0]["newname"] != "新名 " {
		t.Fatalf("改名参数丢失尾空格：%#v", renamed)
	}
}

func TestMoveConflictPolicy(t *testing.T) {
	var policy, name string
	reply := "{\"errno\":0,\"info\":[{\"errno\":0}]}"
	d := &Driver{token: "test-token", client: &http.Client{Transport: simRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		policy = r.PostForm.Get("ondup")
		var list []map[string]string
		if err := json.Unmarshal([]byte(r.PostForm.Get("filelist")), &list); err != nil {
			return nil, err
		}
		name = list[0]["newname"]
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
	})}}
	ctx := t.Context()
	if err := d.MoveFileTo(ctx, "/a/旧名", "/b", "旧名", true); err != nil || policy != "overwrite" || name != "旧名" {
		t.Fatalf("覆盖移动：%q %q %v", policy, name, err)
	}
	if err := d.MoveFileTo(ctx, "/a/旧名", "/b", "新名 ", false); err != nil || policy != "fail" || name != "新名 " {
		t.Fatalf("指定新名称：%q %q %v", policy, name, err)
	}
	if err := d.MoveFiles(ctx, []string{"/a/旧名"}, "/b", "/a"); err != nil || policy != "newcopy" || name != "旧名" {
		t.Fatalf("常规移动：%q %q %v", policy, name, err)
	}
	if err := d.CopyFiles(ctx, []string{"/a/旧名"}, "/b"); err != nil || policy != "newcopy" || name != "旧名" {
		t.Fatalf("常规复制：%q %q %v", policy, name, err)
	}
	reply = "{\"errno\":0,\"info\":[{\"errno\":-8}]}"
	if err := d.MoveFileTo(ctx, "/a/旧名", "/b", "旧名", true); err == nil {
		t.Fatal("单项失败不能报告为覆盖成功")
	}
}

func TestRenameReportsPerItemError(t *testing.T) {
	d := &Driver{token: "test-token", client: &http.Client{Transport: simRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"errno":0,"info":[{"errno":-8,"errmsg":"文件已存在"}]}`)),
			Request:    r,
		}, nil
	})}}
	if err := d.RenameFile(t.Context(), "/a/旧名", "新名"); err == nil {
		t.Fatal("改名接口顶层成功但单项失败时不能报告成功")
	}
}
