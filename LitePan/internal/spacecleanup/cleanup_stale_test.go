package spacecleanup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanupStrmSkipsDirectoryChangedAfterScan(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace bool
	}{{"新增文件", false}, {"同大小文件替换", true}} {
		t.Run(tc.name, func(t *testing.T) {
			strmDir := filepath.Join(t.TempDir(), "strm")
			dataDir := t.TempDir()
			orphanDir := filepath.Join(strmDir, "旧任务")
			if err := os.MkdirAll(orphanDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(orphanDir, "a.strm"), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir})
			scan := scanCleanupReport(t, service)
			itemID := ""
			for _, group := range scan.Groups {
				for _, item := range group.Items {
					if item.Path == orphanDir {
						itemID = item.ID
					}
				}
			}
			if itemID == "" {
				t.Fatal("扫描应列出未关联的 STRM 目录")
			}
			if tc.replace {
				if err := os.Remove(filepath.Join(orphanDir, "a.strm")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(orphanDir, "new.strm"), []byte("new"), 0o644); err != nil {
				t.Fatal(err)
			}

			result, err := service.Cleanup(t.Context(), CleanupRequest{ScanID: scan.ScanID, ItemIDs: []string{itemID}})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Results) != 1 || result.Results[0].Status != "skipped" {
				t.Fatalf("扫描后内容变化的目录应跳过清理：%+v", result)
			}
			if _, err := os.Stat(orphanDir); err != nil {
				t.Fatalf("旧报告不应删除目录：%v", err)
			}
			if data, err := os.ReadFile(filepath.Join(orphanDir, "new.strm")); err != nil || string(data) != "new" {
				t.Fatalf("扫描后新增的文件应保留：%q err=%v", data, err)
			}
		})
	}
}
