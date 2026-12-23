package dav

import (
	"os"
	"testing"
	"time"

	"litepan/internal/domain"
)

func TestFileInfoFromNode(t *testing.T) {
	mod := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		node     Node
		wantName string
		wantDir  bool
	}{
		{
			name: "普通文件",
			node: Node{Item: domain.FileItem{
				ID: "file-1", Name: "电影.mkv", Size: 100, ModTime: mod,
			}},
			wantName: "电影.mkv",
			wantDir:  false,
		},
		{
			name: "普通目录",
			node: Node{Item: domain.FileItem{
				ID: "dir-1", Name: "电影", IsDir: true, ModTime: mod,
			}},
			wantName: "电影",
			wantDir:  true,
		},
		{
			name: "根目录",
			node: Node{
				IsRoot: true,
				Item:   domain.FileItem{Name: "ignored", ModTime: mod},
			},
			wantName: "/",
			wantDir:  true,
		},
		{
			name: "账号目录",
			node: Node{
				IsAccount: true,
				Item:      domain.FileItem{Name: "115 网盘", ModTime: mod},
			},
			wantName: "115 网盘",
			wantDir:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fileInfoFromNode(&tt.node)
			if got.Name() != tt.wantName {
				t.Fatalf("名称 = %q，期望 %q", got.Name(), tt.wantName)
			}
			if got.IsDir() != tt.wantDir {
				t.Fatalf("IsDir = %v，期望 %v", got.IsDir(), tt.wantDir)
			}
			wantMode := os.FileMode(0o644)
			if tt.wantDir {
				wantMode = os.ModeDir | 0o755
			}
			if got.Mode() != wantMode {
				t.Fatalf("Mode = %v，期望 %v", got.Mode(), wantMode)
			}
			if got.ModTime() != mod {
				t.Fatalf("ModTime = %v，期望 %v", got.ModTime(), mod)
			}
		})
	}
}
