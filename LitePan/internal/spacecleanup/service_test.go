package spacecleanup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"litepan/internal/domain"
	"litepan/internal/store"
)

func TestCleanupStrmHistoryUsesCompletedRunsFromScan(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, store.Options{Memory: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	accountID, err := st.Accounts.Create(ctx, &domain.Account{Name: "账单测试账号", DriverType: "mock", Config: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := st.StrmTasks.Create(ctx, &domain.StrmTask{Name: "测试任务", AccountID: accountID, OutputFolder: "任务"})
	if err != nil {
		t.Fatal(err)
	}
	dataDir, strmDir := testCleanupDirs(t)
	output := filepath.Join(strmDir, "任务", "保留.strm")
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, output, "保留")
	service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir, StrmTasks: st.StrmTasks, DB: db})

	begin := func() int64 {
		t.Helper()
		id, err := st.StrmRuns.Begin(ctx, taskID, domain.StrmRun{Source: domain.StrmRunManual, StartedAt: "2026-12-04T03:00:00Z"})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.StrmRuns.Append(ctx, id, []domain.StrmRunEntry{{Action: domain.StrmRunCreated, Kind: "strm", Path: "任务/保留.strm"}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	finish := func(id int64, status string) {
		t.Helper()
		if err := st.StrmRuns.Finish(ctx, taskID, domain.StrmRun{ID: id, Status: status, FinishedAt: "2026-12-04T03:00:01Z"}); err != nil {
			t.Fatal(err)
		}
	}
	first := begin()
	finish(first, "ok")
	ongoing := begin()
	second := begin()
	finish(second, "failed")
	stillRunning := begin()

	scan := scanCleanupReport(t, service)
	var history Item
	for _, group := range scan.Groups {
		for _, item := range group.Items {
			if item.Name == "STRM 同步账单" {
				history = item
			}
		}
	}
	if history.ID == "" || history.Category != CategoryDatabase || history.DefaultSelected ||
		history.Risk != RiskReview || !strings.Contains(history.Reason, "2 份") {
		t.Fatalf("账单应是独立的可选清理项：%+v", history)
	}
	finish(ongoing, "ok")
	newer := begin()
	finish(newer, "ok")
	result, err := service.Cleanup(ctx, CleanupRequest{ScanID: scan.ScanID, ItemIDs: []string{history.ID}})
	if err != nil || result.CleanedItems != 1 || len(result.Results) != 1 || !strings.Contains(result.Results[0].Message, "2 份") {
		t.Fatalf("账单清理应只删除扫描时已结束的两份：%+v，%v", result, err)
	}

	runs, err := st.StrmRuns.List(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	var kept []int64
	for _, run := range runs {
		kept = append(kept, run.ID)
		if page, err := st.StrmRuns.Entries(ctx, taskID, run.ID, "", 0); err != nil || len(page.Items) != 1 {
			t.Fatalf("保留的账单仍应有明细：%+v，%v", page, err)
		}
	}
	if !slices.Equal(kept, []int64{newer, stillRunning, ongoing}) {
		t.Fatalf("清理后应保留当前执行和扫描后开始或结束的账单：%v", kept)
	}
	if _, err := st.StrmTasks.Get(ctx, taskID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != "保留" {
		t.Fatalf("清理账单不应修改生成文件：%q，%v", data, err)
	}
}

type strmTaskRepoStub struct {
	mu    sync.Mutex
	tasks []*domain.StrmTask
}

func (r *strmTaskRepoStub) Create(context.Context, *domain.StrmTask) (int64, error) { return 0, nil }
func (r *strmTaskRepoStub) Update(context.Context, *domain.StrmTask) error          { return nil }
func (r *strmTaskRepoStub) Delete(context.Context, int64) error                     { return nil }
func (r *strmTaskRepoStub) UpdateScan(context.Context, int64, domain.StrmScanPatch) error {
	return nil
}
func (r *strmTaskRepoStub) ListByAccount(context.Context, int64) ([]*domain.StrmTask, error) {
	return r.List(context.Background())
}
func (r *strmTaskRepoStub) Get(_ context.Context, id int64) (*domain.StrmTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, task := range r.tasks {
		if task != nil && task.ID == id {
			copy := *task
			return &copy, nil
		}
	}
	return nil, domain.Errorf(domain.CodeNotFound, "STRM 任务不存在")
}
func (r *strmTaskRepoStub) List(context.Context) ([]*domain.StrmTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*domain.StrmTask, 0, len(r.tasks))
	for _, task := range r.tasks {
		if task == nil {
			continue
		}
		copy := *task
		out = append(out, &copy)
	}
	return out, nil
}
func (r *strmTaskRepoStub) set(tasks ...*domain.StrmTask) {
	r.mu.Lock()
	r.tasks = tasks
	r.mu.Unlock()
}

func TestScanProtectsActiveStrmAndClassifiesOrphans(t *testing.T) {
	dataDir, strmDir := testCleanupDirs(t)
	activeDir := filepath.Join(strmDir, "电影", "现有任务")
	orphanDir := filepath.Join(strmDir, "电影", "旧任务")
	emptyDir := filepath.Join(strmDir, "空分组")
	junkDir := filepath.Join(strmDir, "只有杂项")
	pendingDir := filepath.Join(strmDir, "待刮削")
	for _, dir := range []string{activeDir, orphanDir, emptyDir, junkDir, pendingDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(activeDir, "a.strm"), "active")
	writeTestFile(t, filepath.Join(activeDir, ".DS_Store"), "junk")
	writeTestFile(t, filepath.Join(orphanDir, "b.strm"), "orphan")
	writeTestFile(t, filepath.Join(junkDir, ".DS_Store"), "junk")
	writeTestFile(t, filepath.Join(pendingDir, ".litepan-scrape-pending"), "pending")

	repo := &strmTaskRepoStub{tasks: []*domain.StrmTask{{ID: 1, GroupDir: "电影", OutputFolder: "现有任务"}}}
	service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir, StrmTasks: repo})
	report := scanCleanupReport(t, service)

	items := reportItems(report)
	if item, ok := findItemByPath(items, activeDir); ok {
		t.Fatalf("现有任务目录不应成为清理项：%+v", item)
	}
	if item, ok := findItemByPath(items, filepath.Join(activeDir, ".DS_Store")); !ok || !item.DefaultSelected {
		t.Fatalf("现有任务中的系统杂项应可安全清理：%+v", item)
	}
	if item, ok := findItemByPath(items, orphanDir); !ok || item.Risk != RiskReview || item.DefaultSelected {
		t.Fatalf("未关联且含媒体内容的目录应要求确认：%+v", item)
	}
	if item, ok := findItemByPath(items, emptyDir); !ok || item.Risk != RiskSafe || !item.DefaultSelected {
		t.Fatalf("空目录应默认选择：%+v", item)
	}
	if item, ok := findItemByPath(items, junkDir); !ok || item.Risk != RiskSafe || !item.DefaultSelected {
		t.Fatalf("只含系统杂项的目录应归为空目录：%+v", item)
	}
	if item, ok := findItemByPath(items, pendingDir); !ok || item.Risk != RiskReview || item.DefaultSelected {
		t.Fatalf("刮削待处理标记不得被当成系统垃圾或空目录：%+v", item)
	}
}

func TestScanProtectsActiveUploadTemp(t *testing.T) {
	dataDir, strmDir := testCleanupDirs(t)
	tempDir := filepath.Join(dataDir, "upload_tasks")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(tempDir, "active.tmp")
	orphan := filepath.Join(tempDir, "orphan.tmp")
	writeTestFile(t, active, "active")
	writeTestFile(t, orphan, "orphan")

	service := newCleanupTestService(t, Options{
		DataDir:           dataDir,
		StrmDir:           strmDir,
		UploadActivePaths: func() []string { return []string{active} },
	})
	report := scanCleanupReport(t, service)
	items := reportItems(report)
	if _, ok := findItemByPath(items, active); ok {
		t.Fatal("正在使用的上传临时文件不应出现在扫描结果中")
	}
	if item, ok := findItemByPath(items, orphan); !ok || !item.DefaultSelected || item.Risk != RiskSafe {
		t.Fatalf("无任务引用的上传临时文件应可安全清理：%+v", item)
	}
}

func TestCleanupRemovesSelectedSafeTempOnly(t *testing.T) {
	dataDir, strmDir := testCleanupDirs(t)
	tempDir := filepath.Join(dataDir, "upload_tasks")
	selectedPath := filepath.Join(tempDir, "selected.tmp")
	untouchedPath := filepath.Join(tempDir, "untouched.tmp")
	writeTestFile(t, selectedPath, "selected")
	writeTestFile(t, untouchedPath, "untouched")

	service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir})
	report := scanCleanupReport(t, service)
	item, ok := findItemByPath(reportItems(report), selectedPath)
	if !ok {
		t.Fatal("预期扫描到无引用的上传临时文件")
	}
	result, err := service.Cleanup(t.Context(), CleanupRequest{ScanID: report.ScanID, ItemIDs: []string{item.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if result.CleanedItems != 1 || result.FailedItems != 0 || result.FreedBytes != int64(len("selected")) {
		t.Fatalf("清理结果不符合预期：%+v", result)
	}
	if _, err := os.Stat(selectedPath); !os.IsNotExist(err) {
		t.Fatalf("选中的临时文件应被删除：%v", err)
	}
	if _, err := os.Stat(untouchedPath); err != nil {
		t.Fatalf("未选中的临时文件不应受影响：%v", err)
	}
}

func TestLogsKeepTodayAndCleanEarlierDays(t *testing.T) {
	dataDir, strmDir := testCleanupDirs(t)
	logDir := filepath.Join(dataDir, "log")
	today := time.Now().Local().Format("2006-01-02") + ".log"
	yesterday := time.Now().Local().AddDate(0, 0, -1).Format("2006-01-02") + ".log"
	writeTestFile(t, filepath.Join(logDir, today), "today")
	writeTestFile(t, filepath.Join(logDir, yesterday), "yesterday")

	service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir})
	report := scanCleanupReport(t, service)
	items := reportItems(report)
	if _, ok := findItemByPath(items, filepath.Join(logDir, today)); ok {
		t.Fatal("今天的日志不应出现在清理结果中")
	}
	oldItem, ok := findItemByPath(items, filepath.Join(logDir, yesterday))
	if !ok || oldItem.Name != "历史日志" || !oldItem.DefaultSelected {
		t.Fatalf("今天之前的日志应默认可清理：%+v", oldItem)
	}
	result, err := service.Cleanup(t.Context(), CleanupRequest{ScanID: report.ScanID, ItemIDs: []string{oldItem.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if result.CleanedItems != 1 {
		t.Fatalf("历史日志应清理成功：%+v", result)
	}
	if _, err := os.Stat(filepath.Join(logDir, today)); err != nil {
		t.Fatalf("今天的日志必须保留：%v", err)
	}
}

func TestCleanupRechecksStrmTaskBeforeDeleting(t *testing.T) {
	dataDir, strmDir := testCleanupDirs(t)
	target := filepath.Join(strmDir, "刚创建的任务")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(target, "a.strm"), "content")

	repo := &strmTaskRepoStub{}
	service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir, StrmTasks: repo})
	report := scanCleanupReport(t, service)
	item, ok := findItemByPath(reportItems(report), target)
	if !ok {
		t.Fatal("预期扫描到未关联 STRM 目录")
	}

	repo.set(&domain.StrmTask{ID: 2, OutputFolder: "刚创建的任务"})
	cleaned, err := service.Cleanup(t.Context(), CleanupRequest{ScanID: report.ScanID, ItemIDs: []string{item.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if cleaned.SkippedItems != 1 || cleaned.CleanedItems != 0 {
		t.Fatalf("任务在扫描后占用目录时应跳过删除：%+v", cleaned)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("已被任务使用的目录不应删除：%v", err)
	}
}

func TestScanPlansAreBounded(t *testing.T) {
	service := newCleanupTestService(t, Options{})
	for index := 0; index < maxScanPlans+3; index++ {
		scanCleanupReport(t, service)
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if len(service.scans) != maxScanPlans {
		t.Fatalf("扫描计划应限制为 %d 份，实际为 %d", maxScanPlans, len(service.scans))
	}
}

func TestSharedToolsFFmpegIsNotScanned(t *testing.T) {
	dataDir, strmDir := testCleanupDirs(t)
	ffmpegPath := filepath.Join(dataDir, "tools", "ffmpeg")
	writeTestFile(t, ffmpegPath, "ffmpeg-binary")
	writeTestFile(t, filepath.Join(dataDir, "tools", ".ffmpeg-leftover.tmp"), "leftover")
	service := newCleanupTestService(t, Options{DataDir: dataDir, StrmDir: strmDir})

	report := scanCleanupReport(t, service)
	items := reportItems(report)
	for _, item := range items {
		if item.Path != "" && strings.HasPrefix(filepath.Clean(item.Path), filepath.Clean(dataDir)+string(filepath.Separator)) {
			t.Fatalf("共享 data/tools 不应进入清理项：%+v", item)
		}
	}
	if _, ok := findItemByPath(items, ffmpegPath); ok {
		t.Fatal("共享 tools/ffmpeg 不应被垃圾清理扫描")
	}
}

func testCleanupDirs(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	return filepath.Join(root, "data"), filepath.Join(root, "strm")
}

func newCleanupTestService(t *testing.T, opts Options) *Service {
	t.Helper()
	if opts.DataDir == "" {
		opts.DataDir = t.TempDir()
	}
	if opts.StrmDir == "" {
		opts.StrmDir = t.TempDir()
	}
	if opts.StrmTasks == nil {
		opts.StrmTasks = &strmTaskRepoStub{}
	}
	service, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func scanCleanupReport(t *testing.T, service *Service) Report {
	t.Helper()
	report, err := service.Scan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func reportItems(report Report) []Item {
	var out []Item
	for _, group := range report.Groups {
		out = append(out, group.Items...)
	}
	return out
}

func findItemByPath(items []Item, path string) (Item, bool) {
	path = filepath.Clean(path)
	for _, item := range items {
		if filepath.Clean(item.Path) == path {
			return item, true
		}
	}
	return Item{}, false
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findItemByName(items []Item, name string) (Item, bool) {
	for _, it := range items {
		if it.Name == name {
			return it, true
		}
	}
	return Item{}, false
}
