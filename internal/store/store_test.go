package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mrkinte/cleaner/internal/model"
)

// 保存报告后只保留最新的 KeepReports 份。
func TestSavePrunesOldReports(t *testing.T) {
	dir := t.TempDir()
	st := Store{Dir: dir}
	base := time.Now().Add(-time.Hour)

	for i := 0; i < KeepReports+5; i++ {
		id := fmt.Sprintf("r-%02d", i)
		if err := st.Save(&model.Report{ID: id}); err != nil {
			t.Fatalf("Save 失败: %v", err)
		}
		at := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(filepath.Join(dir, id+".json"), at, at); err != nil {
			t.Fatalf("设置时间失败: %v", err)
		}
	}

	metas, err := st.List()
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(metas) != KeepReports {
		t.Fatalf("报告份数 = %d, want %d", len(metas), KeepReports)
	}
	if metas[0].ID != "r-24" {
		t.Fatalf("最新报告 = %s", metas[0].ID)
	}
	for _, meta := range metas {
		if meta.ID == "r-00" || meta.ID == "r-04" {
			t.Fatalf("旧报告未被清理: %s", meta.ID)
		}
	}
}
