package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepan/internal/plugin"
	"litepan/internal/spacecleanup"
	"litepan/internal/store"
	"litepan/internal/upload"
)

func TestOpenV1PluginTokenMetaAndScopes(t *testing.T) {
	root := t.TempDir()
	const token = "lpp_test_token"
	manifest := map[string]any{
		"id": "scope-test", "name": "Scope Test", "version": "1.0.0",
		"api_version": 1, "permissions": []string{"playback.probe"},
		"executables": map[string]string{plugin.CurrentPlatformKey(): "bin/test"},
		"tools":       []map[string]any{{"id": "diagnose", "name": "Diagnose"}},
	}
	state := map[string]any{
		"version": 1,
		"installs": []map[string]any{{
			"manifest": manifest, "enabled": true, "token": token,
			"installed_at": time.Now().UTC().Format(time.RFC3339),
		}},
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "state.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	plugins, err := plugin.New(plugin.Options{RootDir: root, APIBaseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(Deps{Plugins: plugins, Uploads: new(upload.Manager)})
	request := httptest.NewRequest(http.MethodGet, "/api/open/v1/meta", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("meta = %d %s", response.Code, response.Body.String())
	}
	var meta struct {
		APIVersion    int      `json:"api_version"`
		GrantedScopes []string `json:"granted_scopes"`
		Client        struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		} `json:"client"`
	}
	decodeOpenData(t, response, &meta)
	if meta.APIVersion != 1 || meta.Client.Kind != "plugin" || meta.Client.ID != "scope-test" ||
		strings.Join(meta.GrantedScopes, ",") != "playback.probe" {
		t.Fatalf("meta = %+v", meta)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("meta cache-control = %q", got)
	}

	// 这个插件只申请了 playback.probe，任何没有声明 scope 的 v1 路由都必须拒绝。
	accountsRequest := httptest.NewRequest(http.MethodGet, "/api/open/v1/accounts", nil)
	accountsRequest.Header.Set("Authorization", "Bearer "+token)
	accountsResponse := httptest.NewRecorder()
	router.ServeHTTP(accountsResponse, accountsRequest)
	if accountsResponse.Code != http.StatusForbidden {
		t.Fatalf("accounts scope = %d %s", accountsResponse.Code, accountsResponse.Body.String())
	}

	cleanupRequest := httptest.NewRequest(http.MethodPost, "/api/open/v1/cleanup/scan", nil)
	cleanupRequest.Header.Set("Authorization", "Bearer "+token)
	cleanupResponse := httptest.NewRecorder()
	router.ServeHTTP(cleanupResponse, cleanupRequest)
	if cleanupResponse.Code != http.StatusForbidden {
		t.Fatalf("cleanup scope = %d %s", cleanupResponse.Code, cleanupResponse.Body.String())
	}
}

func TestOpenV1CleanupScanReportAndExecute(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, store.Options{Memory: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	repos := store.New(db)

	dataDir := t.TempDir()
	strmDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "log"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldLog := filepath.Join(dataDir, "log", "2000-01-01.log")
	if err := os.WriteFile(oldLog, []byte("old log"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanup, err := spacecleanup.New(spacecleanup.Options{
		DataDir:   dataDir,
		StrmDir:   strmDir,
		StrmTasks: repos.StrmTasks,
	})
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	const scanToken = "lpp_cleanup_scan"
	const fullToken = "lpp_cleanup_full"
	pluginRecord := func(id, token string, permissions []string) map[string]any {
		return map[string]any{
			"manifest": map[string]any{
				"id": id, "name": id, "version": "1.0.0", "api_version": 1,
				"permissions": permissions,
				"executables": map[string]string{plugin.CurrentPlatformKey(): "bin/test"},
				"tools":       []map[string]any{{"id": "cleanup", "name": "Cleanup"}},
			},
			"enabled": true, "token": token,
			"installed_at": time.Now().UTC().Format(time.RFC3339),
		}
	}
	raw, err := json.Marshal(map[string]any{
		"version": 1,
		"installs": []map[string]any{
			pluginRecord("cleanup-scan", scanToken, []string{"cleanup.scan"}),
			pluginRecord("cleanup-full", fullToken, []string{"cleanup.scan", "cleanup.execute"}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "state.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	plugins, err := plugin.New(plugin.Options{RootDir: root, APIBaseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(Deps{Plugins: plugins, SpaceCleanup: cleanup, Uploads: new(upload.Manager)})
	do := func(method, path, token string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		var body *strings.Reader
		if payload == nil {
			body = strings.NewReader("")
		} else {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = strings.NewReader(string(raw))
		}
		request := httptest.NewRequest(method, path, body)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}

	scanResponse := do(http.MethodPost, "/api/open/v1/cleanup/scan", scanToken, nil)
	if scanResponse.Code != http.StatusOK {
		t.Fatalf("cleanup scan = %d %s", scanResponse.Code, scanResponse.Body.String())
	}
	var report spacecleanup.Report
	decodeOpenData(t, scanResponse, &report)
	if report.ScanID == "" {
		t.Fatal("cleanup scan missing scan_id")
	}
	var logItemID string
	for _, group := range report.Groups {
		for _, item := range group.Items {
			if group.Key == spacecleanup.CategoryLogs && item.Name == "历史日志" {
				logItemID = item.ID
			}
		}
	}
	if logItemID == "" {
		t.Fatal("cleanup scan did not find the old log")
	}

	reportResponse := do(http.MethodGet, "/api/open/v1/cleanup/report", scanToken, nil)
	if reportResponse.Code != http.StatusOK {
		t.Fatalf("cleanup report = %d %s", reportResponse.Code, reportResponse.Body.String())
	}
	var latest struct {
		Report *spacecleanup.Report `json:"report"`
	}
	decodeOpenData(t, reportResponse, &latest)
	if latest.Report == nil || latest.Report.ScanID != report.ScanID {
		t.Fatalf("latest cleanup report = %+v", latest.Report)
	}

	executePayload := map[string]any{"scan_id": report.ScanID, "item_ids": []string{logItemID}}
	denied := do(http.MethodPost, "/api/open/v1/cleanup/execute", scanToken, executePayload)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("cleanup execute without scope = %d %s", denied.Code, denied.Body.String())
	}
	executed := do(http.MethodPost, "/api/open/v1/cleanup/execute", fullToken, executePayload)
	if executed.Code != http.StatusOK {
		t.Fatalf("cleanup execute = %d %s", executed.Code, executed.Body.String())
	}
	var result spacecleanup.CleanupReport
	decodeOpenData(t, executed, &result)
	if result.CleanedItems != 1 || result.FailedItems != 0 {
		t.Fatalf("cleanup result = %+v", result)
	}
	if _, err := os.Stat(oldLog); !os.IsNotExist(err) {
		t.Fatalf("old log was not removed: %v", err)
	}
}
