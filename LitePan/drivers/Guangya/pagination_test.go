package guangya

import (
	"context"
	"strings"
	"testing"
)

func TestListAllPagesRejectsShortPageBeforeTotal(t *testing.T) {
	d := &Driver{}
	calls := 0
	_, err := d.listAllPages(context.Background(), 2, func(context.Context, int) (listData, error) {
		calls++
		if calls == 1 {
			return listData{Total: 5, List: []fileEntry{{FileID: "1", FileName: "a"}, {FileID: "2", FileName: "b"}}}, nil
		}
		return listData{Total: 5, List: []fileEntry{{FileID: "3", FileName: "c"}}}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "分页返回不完整") {
		t.Fatalf("未读满总数的短页应返回错误，得到 %v", err)
	}
	if calls != 2 {
		t.Fatalf("应在第二页停止，实际读取 %d 页", calls)
	}
}

func TestListAllPagesRetainsTotalWhenLaterPagesOmitIt(t *testing.T) {
	for _, later := range [][]fileEntry{nil, {{FileID: "3", FileName: "c"}}} {
		d := &Driver{}
		calls := 0
		_, err := d.listAllPages(context.Background(), 2, func(context.Context, int) (listData, error) {
			calls++
			if calls == 1 {
				return listData{Total: 5, List: []fileEntry{{FileID: "1", FileName: "a"}, {FileID: "2", FileName: "b"}}}, nil
			}
			return listData{List: later}, nil
		})
		if err == nil || !strings.Contains(err.Error(), "分页返回不完整") {
			t.Fatalf("后续页缺总数但未读满时必须报错，短页=%v，得到 %v", later, err)
		}
		if calls != 2 {
			t.Fatalf("应在第二页发现不完整，实际读取 %d 页", calls)
		}
	}
}

func TestListAllPagesContinuesWithMissingTotalAndFullPage(t *testing.T) {
	d := &Driver{}
	calls := 0
	items, err := d.listAllPages(context.Background(), 2, func(context.Context, int) (listData, error) {
		calls++
		switch calls {
		case 1:
			return listData{Total: 6, List: []fileEntry{{FileID: "1"}, {FileID: "2"}}}, nil
		case 2:
			return listData{List: []fileEntry{{FileID: "3"}, {FileID: "4"}}}, nil
		case 3:
			return listData{List: []fileEntry{{FileID: "5"}, {FileID: "6"}}}, nil
		default:
			return listData{}, nil
		}
	})
	if err != nil || len(items) != 6 || calls != 3 {
		t.Fatalf("缺总数但后续页完整时应继续到空页：items=%d calls=%d err=%v", len(items), calls, err)
	}
}

func TestListAllPagesDoesNotLowerKnownTotal(t *testing.T) {
	d := &Driver{}
	calls := 0
	_, err := d.listAllPages(context.Background(), 2, func(context.Context, int) (listData, error) {
		calls++
		switch calls {
		case 1:
			return listData{Total: 5, List: []fileEntry{{FileID: "1"}, {FileID: "2"}}}, nil
		case 2:
			return listData{Total: 4, List: []fileEntry{{FileID: "3"}, {FileID: "4"}}}, nil
		default:
			return listData{}, nil
		}
	})
	if err == nil || !strings.Contains(err.Error(), "分页返回不完整") {
		t.Fatalf("后续页总数变小也不能把未读满的列表当成功，得到 %v", err)
	}
}
