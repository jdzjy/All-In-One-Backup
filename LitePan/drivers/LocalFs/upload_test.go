package localfs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepan/internal/driver"
)

func newLocalUploadTestDriver(t *testing.T) (*Driver, string) {
	t.Helper()
	root := t.TempDir()
	return &Driver{add: Addition{RootPath: root}}, root
}

func writeLocalUploadTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUploadLocalFileUsesUniqueTempFile(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	source := filepath.Join(t.TempDir(), "source.mkv")
	writeLocalUploadTestFile(t, source, "new-content")
	name := strings.Repeat("a", 246) + ".mkv"
	legacyPart := filepath.Join(root, name+".part")
	writeLocalUploadTestFile(t, legacyPart, "other-downloader")

	var states []map[string]any
	result, err := d.UploadLocalFile(context.Background(), driver.LocalUploadRequest{
		LocalPath: source,
		FileName:  name,
		ParentID:  root,
		OnResumeState: func(state map[string]any) {
			states = append(states, state)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.FileID != filepath.Join(root, name) {
		t.Fatalf("上传路径 = %q", result.FileID)
	}
	if data, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(data) != "new-content" {
		t.Fatalf("上传内容 = %q，err=%v", data, err)
	}
	if data, err := os.ReadFile(legacyPart); err != nil || string(data) != "other-downloader" {
		t.Fatalf("其他下载器的 .part 文件被改动：content=%q err=%v", data, err)
	}
	if len(states) == 0 {
		t.Fatal("上传过程应持久化续传状态")
	}
	tempPath, _ := states[len(states)-1]["temp_path"].(string)
	if tempPath == "" || tempPath == legacyPart || !strings.HasPrefix(filepath.Base(tempPath), localUploadTempPrefix) {
		t.Fatalf("续传状态未记录独占临时文件：%q", tempPath)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("上传完成后临时文件应已改名，stat err=%v", err)
	}
}

func TestUploadLocalFileResumesFromRecordedTempFile(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	source := filepath.Join(t.TempDir(), "source.mkv")
	writeLocalUploadTestFile(t, source, "hello world")
	dst := filepath.Join(root, "movie.mkv")
	legacyPart := filepath.Join(root, "movie.mkv.part")
	writeLocalUploadTestFile(t, legacyPart, "foreign")
	tempPath := filepath.Join(root, ".movie.mkv.part-resume")
	writeLocalUploadTestFile(t, tempPath, "hello")

	_, err := d.UploadLocalFile(context.Background(), driver.LocalUploadRequest{
		LocalPath: source,
		FileName:  "movie.mkv",
		ParentID:  root,
		ResumeState: map[string]any{
			"parent_id":      root,
			"requested_name": "movie.mkv",
			"target_path":    dst,
			"temp_path":      tempPath,
			"file_size":      int64(len("hello world")),
			"uploaded_bytes": int64(len("hello")),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "hello world" {
		t.Fatalf("续传内容 = %q，err=%v", data, err)
	}
	if data, err := os.ReadFile(legacyPart); err != nil || string(data) != "foreign" {
		t.Fatalf("续传不应写入固定的 .part 路径：content=%q err=%v", data, err)
	}
}

func TestCleanupUploadStateRemovesOnlyValidatedTempFile(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	tempPath := filepath.Join(root, localUploadTempPrefix+"owned")
	writeLocalUploadTestFile(t, tempPath, "partial")
	state := map[string]any{
		"parent_id": root, "requested_name": "movie.mkv",
		"target_path": filepath.Join(root, "movie.mkv"), "temp_path": tempPath,
		"file_size": int64(10), "uploaded_bytes": int64(7),
	}
	if err := d.CleanupUploadState(t.Context(), state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("任务的临时文件应被删除：%v", err)
	}

	target := filepath.Join(root, "movie.mkv")
	writeLocalUploadTestFile(t, target, "keep")
	state["temp_path"] = target
	if err := d.CleanupUploadState(t.Context(), state); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("不是上传临时文件的路径不应被删除：%q %v", data, err)
	}
}

// 提交前会再次检查冲突，保证已经出现的同名文件按策略跳过或改名；
// 这次检查与最终 Rename 之间的极窄并发窗口按已接受风险处理。
func TestUploadLocalFileLateConflict(t *testing.T) {
	for _, policy := range []string{"skip", "rename", "overwrite"} {
		t.Run(policy, func(t *testing.T) {
			d, root := newLocalUploadTestDriver(t)
			src := filepath.Join(t.TempDir(), "src")
			dst := filepath.Join(root, "movie.mkv")
			writeLocalUploadTestFile(t, src, "new")
			var temp string
			res, err := d.UploadLocalFile(t.Context(), driver.LocalUploadRequest{
				ParentID: root, FileName: "movie.mkv", LocalPath: src, ConflictPolicy: policy,
				OnResumeState: func(state map[string]any) {
					if temp == "" {
						temp = state["temp_path"].(string)
						writeLocalUploadTestFile(t, dst, "other")
					}
				},
			})
			if err != nil || res.Skipped != (policy == "skip") {
				t.Fatalf("结果 %+v，错误 %v", res, err)
			}
			want := "other"
			if policy == "overwrite" {
				want = "new"
			}
			if b, err := os.ReadFile(dst); err != nil || string(b) != want {
				t.Fatalf("原文件 %q，期望 %q，错误 %v", b, want, err)
			}
			if policy == "rename" {
				if b, err := os.ReadFile(res.FileID); err != nil || string(b) != "new" || res.FileName != "movie (1).mkv" {
					t.Fatalf("另存结果 %+v，内容 %q，错误 %v", res, b, err)
				}
			}
			if _, err := os.Stat(temp); !os.IsNotExist(err) {
				t.Errorf("遗留上传临时文件 %s", temp)
			}
		})
	}
}

func TestUploadLocalFileRenameExhausted(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	src := filepath.Join(t.TempDir(), "src")
	writeLocalUploadTestFile(t, src, "new")
	writeLocalUploadTestFile(t, filepath.Join(root, "a"), "other")
	for i := 1; i <= 999; i++ {
		writeLocalUploadTestFile(t, filepath.Join(root, fmt.Sprintf("a (%d)", i)), "other")
	}
	_, err := d.UploadLocalFile(t.Context(), driver.LocalUploadRequest{ParentID: root, FileName: "a", LocalPath: src, ConflictPolicy: "rename"})
	if b, _ := os.ReadFile(filepath.Join(root, "a (999)")); err == nil || string(b) != "other" {
		t.Fatalf("候选用尽时应报错且不能覆盖最后一个文件，err=%v", err)
	}
}

func TestUploadLocalFileResumeConflictDoesNotOverwrite(t *testing.T) {
	for _, policy := range []string{"skip", "rename"} {
		t.Run(policy, func(t *testing.T) {
			d, root := newLocalUploadTestDriver(t)
			src := filepath.Join(t.TempDir(), "source.mkv")
			writeLocalUploadTestFile(t, src, "hello world")
			dst := filepath.Join(root, "movie.mkv")
			tempPath := filepath.Join(root, ".movie.mkv.part-resume")
			writeLocalUploadTestFile(t, tempPath, "hello")
			writeLocalUploadTestFile(t, dst, "other")

			res, err := d.UploadLocalFile(t.Context(), driver.LocalUploadRequest{
				ParentID: root, FileName: "movie.mkv", LocalPath: src, ConflictPolicy: policy,
				ResumeState: map[string]any{
					"parent_id": root, "requested_name": "movie.mkv", "target_path": dst,
					"temp_path": tempPath, "file_size": int64(len("hello world")), "uploaded_bytes": int64(len("hello")),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if policy == "skip" {
				if !res.Skipped {
					t.Fatalf("恢复后出现同名文件应跳过：%+v", res)
				}
			} else if res.FileName != "movie (1).mkv" || res.FileID != filepath.Join(root, res.FileName) {
				t.Fatalf("恢复后出现同名文件应自动改名：%+v", res)
			} else if b, err := os.ReadFile(res.FileID); err != nil || string(b) != "hello world" {
				t.Fatalf("改名校验失败：%q，err=%v", b, err)
			}
			if b, err := os.ReadFile(dst); err != nil || string(b) != "other" {
				t.Fatalf("已有文件被覆盖：%q，err=%v", b, err)
			}
			if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
				t.Fatalf("冲突处理后应清理临时文件，stat err=%v", err)
			}
		})
	}
}

func TestUploadLocalFilePreservesTrailingSpaceNameAndSourcePath(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	src := filepath.Join(t.TempDir(), "source file ")
	writeLocalUploadTestFile(t, src, "new-content")
	res, err := d.UploadLocalFile(t.Context(), driver.LocalUploadRequest{
		ParentID: root, FileName: "movie.mkv ", LocalPath: src, ConflictPolicy: "overwrite",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(root, "movie.mkv ")
	if res.FileID != wantPath || res.FileName != "movie.mkv " {
		t.Fatalf("尾空格名称被裁剪：%+v", res)
	}
	if got, err := os.ReadFile(wantPath); err != nil || string(got) != "new-content" {
		t.Fatalf("尾空格目标文件内容=%q err=%v", got, err)
	}
}

func TestUploadLocalFileResumesLegacyPartState(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	source := filepath.Join(t.TempDir(), "source.mkv")
	writeLocalUploadTestFile(t, source, "hello world")
	dst := filepath.Join(root, "movie.mkv")
	legacyPart := dst + ".part"
	writeLocalUploadTestFile(t, legacyPart, "hello")
	result, err := d.UploadLocalFile(t.Context(), driver.LocalUploadRequest{
		LocalPath: source, FileName: "movie.mkv", ParentID: root,
		ResumeState: map[string]any{
			"parent_id": root, "requested_name": "movie.mkv", "target_path": dst,
			"file_size": int64(len("hello world")), "uploaded_bytes": int64(len("hello")),
		},
	})
	if err != nil || result.FileID != dst {
		t.Fatalf("旧 .part 断点应可恢复：%+v %v", result, err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "hello world" {
		t.Fatalf("旧 .part 恢复内容错误：%q %v", data, err)
	}
}

func TestUploadLocalFileRemovesStaleResumeTemp(t *testing.T) {
	d, root := newLocalUploadTestDriver(t)
	source := filepath.Join(t.TempDir(), "source.mkv")
	writeLocalUploadTestFile(t, source, "new")
	dst := filepath.Join(root, "movie.mkv")
	stale := filepath.Join(root, localUploadTempPrefix+"stale")
	writeLocalUploadTestFile(t, stale, "too-long-stale")
	states := map[string]any{
		"parent_id": root, "requested_name": "movie.mkv", "target_path": dst,
		"temp_path": stale, "file_size": int64(3), "uploaded_bytes": int64(0),
	}
	if _, err := d.UploadLocalFile(t.Context(), driver.LocalUploadRequest{
		LocalPath: source, FileName: "movie.mkv", ParentID: root, ResumeState: states,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("失效的旧临时文件应清理：%v", err)
	}
}
