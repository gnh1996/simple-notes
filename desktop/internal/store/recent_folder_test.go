package store

import (
	"fmt"
	"testing"
)

func TestRecentFoldersLifecycle(t *testing.T) {
	db := openTestStore(t)

	if err := db.UpsertRecentFolder(`C:\notes\a`, "a", 1000); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRecentFolder(`C:\notes\b`, "b", 2000); err != nil {
		t.Fatal(err)
	}
	items, err := db.ListRecentFolders(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Path != `C:\notes\b` {
		t.Fatalf("recent folders = %+v", items)
	}

	// 同一路径只保留一条，并更新时间。
	if err := db.UpsertRecentFolder(`C:\notes\a`, "a", 3000); err != nil {
		t.Fatal(err)
	}
	items, _ = db.ListRecentFolders(10)
	if len(items) != 2 || items[0].Path != `C:\notes\a` {
		t.Fatalf("recent folders = %+v", items)
	}

	if err := db.DeleteRecentFolder(`C:\notes\a`); err != nil {
		t.Fatal(err)
	}
	items, _ = db.ListRecentFolders(10)
	if len(items) != 1 || items[0].Path != `C:\notes\b` {
		t.Fatalf("recent folders = %+v", items)
	}
}

func TestRecentFoldersKeepsLatestTen(t *testing.T) {
	db := openTestStore(t)
	for i := 1; i <= 15; i++ {
		path := fmt.Sprintf(`C:\notes\folder-%02d`, i)
		if err := db.UpsertRecentFolder(path, "x", int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	items, err := db.ListRecentFolders(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 10 {
		t.Fatalf("len = %d", len(items))
	}
	if items[0].Path != `C:\notes\folder-15` || items[9].Path != `C:\notes\folder-06` {
		t.Fatalf("裁剪顺序错误: first=%s last=%s", items[0].Path, items[9].Path)
	}
}
