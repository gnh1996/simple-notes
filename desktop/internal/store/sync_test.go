package store

import (
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := OpenAt(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestApplyRemoteNotesCreatesStubAndPreservesContent(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "srv:x:user:u", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatalf("save scope: %v", err)
	}

	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{
		ID: "n1", Kind: "NOTE", Title: "第一版", Version: 1, UpdatedAt: 1000,
	}}); err != nil {
		t.Fatalf("apply manifest: %v", err)
	}

	row, ok, err := db.GetNote(scope.ScopeID, "n1")
	if err != nil || !ok {
		t.Fatalf("get note: ok=%v err=%v", ok, err)
	}
	if row.ContentLoaded {
		t.Fatal("存根不应预加载正文")
	}
	if row.RemoteVersion != 1 {
		t.Fatalf("remote_version = %d", row.RemoteVersion)
	}

	row.Content = "正文"
	row.ContentLoaded = true
	if err := db.SaveNoteDetail(scope.ScopeID, row, `[]`, "hash"); err != nil {
		t.Fatalf("save detail: %v", err)
	}

	// 远端只改标题：正文缓存与 base_version 必须保留。
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{
		ID: "n1", Kind: "NOTE", Title: "第二版", Version: 2, UpdatedAt: 2000,
	}}); err != nil {
		t.Fatalf("re-apply manifest: %v", err)
	}
	row, _, err = db.GetNote(scope.ScopeID, "n1")
	if err != nil {
		t.Fatal(err)
	}
	if row.Title != "第二版" || row.Content != "正文" || !row.ContentLoaded {
		t.Fatalf("缓存被破坏: %+v", row)
	}
	if row.BaseVersion != 1 || row.RemoteVersion != 2 {
		t.Fatalf("版本基线错误: base=%d remote=%d", row.BaseVersion, row.RemoteVersion)
	}
}

func TestApplyRemoteNotesMarksTombstone(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	_ = db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{ID: "n1", Kind: "NOTE", Title: "a", Version: 1}})
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{
		ID: "n1", Kind: "NOTE", Title: "a", Version: 2, Deleted: true,
	}}); err != nil {
		t.Fatal(err)
	}

	rows, err := db.ListNotes(scope.ScopeID, "NOTE", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("墓碑不应出现在列表: %+v", rows)
	}
}

func TestRemoteDeleteKeepsLocalDirtyRow(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	_ = db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{ID: "n1", Kind: "NOTE", Title: "a", Version: 1}})
	row, _, _ := db.GetNote(scope.ScopeID, "n1")
	row.Content = "本地修改"
	_ = db.SaveNoteLocal(scope.ScopeID, row, `[]`, "h")

	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{
		ID: "n1", Kind: "NOTE", Title: "a", Version: 2, Deleted: true,
	}}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListNotes(scope.ScopeID, "NOTE", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].RemoteDeleted || !rows[0].Dirty {
		t.Fatalf("远端删除 + 本地修改应保留为冲突行: %+v", rows)
	}
}

func TestUpsertRemoteFoldersReplacesMirror(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRemoteFolder(scope.ScopeID, FolderRow{ID: "f1", Name: "旧名", CreateTime: 100}); err != nil {
		t.Fatal(err)
	}
	// 改名是云端命令：服务端是唯一权威，镜像直接跟随服务端，create_time 保留首次值。
	if err := db.UpsertRemoteFolders(scope.ScopeID, []FolderRow{{ID: "f1", Name: "新名", CreateTime: 999}}); err != nil {
		t.Fatal(err)
	}
	folders, _ := db.ListFolders(scope.ScopeID)
	if len(folders) != 1 || folders[0].Name != "新名" || folders[0].CreateTime != 100 {
		t.Fatalf("镜像应跟随服务端且保留首次 create_time: %+v", folders)
	}
	// 服务端已删除的文件夹从镜像移除。
	if err := db.UpsertRemoteFolders(scope.ScopeID, nil); err != nil {
		t.Fatal(err)
	}
	if folders, _ := db.ListFolders(scope.ScopeID); len(folders) != 0 {
		t.Fatalf("服务端已删除的文件夹应移除: %+v", folders)
	}
}

func TestApplyRemoteNotesKeepsDirtyFields(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{
		{ID: "n1", Kind: "NOTE", Title: "远端标题", Version: 1, UpdatedAt: 100},
	}); err != nil {
		t.Fatal(err)
	}
	// 模拟一次推送失败的本地编辑：dirty=1，标题 / 置顶已改。
	if _, err := db.db.Exec(`UPDATE note_local SET title = '本地标题', pinned = 1, dirty = 1
		WHERE scope_id = ? AND id = 'n1'`, scope.ScopeID); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{
		{ID: "n1", Kind: "NOTE", Title: "远端又改", Version: 2, UpdatedAt: 200},
	}); err != nil {
		t.Fatal(err)
	}
	got, _, _ := db.GetNote(scope.ScopeID, "n1")
	if got.Title != "本地标题" || !got.Pinned {
		t.Fatalf("dirty 行不应被 manifest 覆盖: %+v", got)
	}
	if got.RemoteVersion != 2 {
		t.Fatalf("remote_version 应跟随 manifest: %+v", got)
	}
}

func TestSaveScopeActivatesOnlyOne(t *testing.T) {
	db := openTestStore(t)
	first := Scope{ScopeID: "a", ServerURL: "http://a/api", UserID: "u1", Username: "u1"}
	second := Scope{ScopeID: "b", ServerURL: "http://b/api", UserID: "u2", Username: "u2"}
	if err := db.SaveScope(first); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveScope(second); err != nil {
		t.Fatal(err)
	}

	active, ok, err := db.ActiveScope()
	if err != nil || !ok {
		t.Fatalf("active scope: ok=%v err=%v", ok, err)
	}
	if active.ScopeID != "b" {
		t.Fatalf("active = %q", active.ScopeID)
	}
}

func TestSaveNoteLocalAndMarkSynced(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	_ = db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{{ID: "n1", Kind: "NOTE", Title: "t", Version: 1}})
	row, _, _ := db.GetNote(scope.ScopeID, "n1")
	row.Content = "旧正文"
	if err := db.SaveNoteDetail(scope.ScopeID, row, `[]`, "hash1"); err != nil {
		t.Fatal(err)
	}

	row.Content = "新正文"
	if err := db.SaveNoteLocal(scope.ScopeID, row, `[]`, "hash2"); err != nil {
		t.Fatal(err)
	}
	edited, _, _ := db.GetNote(scope.ScopeID, "n1")
	if !edited.Dirty || edited.Content != "新正文" || edited.BaseVersion != 1 {
		t.Fatalf("本地编辑状态错误: %+v", edited)
	}

	if err := db.MarkNoteSynced(scope.ScopeID, "n1", 2, "hash2"); err != nil {
		t.Fatal(err)
	}
	synced, _, _ := db.GetNote(scope.ScopeID, "n1")
	if synced.Dirty || synced.BaseVersion != 2 || synced.RemoteVersion != 2 {
		t.Fatalf("同步后状态错误: %+v", synced)
	}
}

func TestReplaceAndListFolders(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRemoteFolders(scope.ScopeID, []FolderRow{
		{ID: "f2", Name: "B", Sort: 2, CreateTime: 2000},
		{ID: "f1", Name: "A", Sort: 1, CreateTime: 1000},
	}); err != nil {
		t.Fatal(err)
	}
	folders, err := db.ListFolders(scope.ScopeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 2 || folders[0].Name != "A" {
		t.Fatalf("folders = %+v", folders)
	}
}

func TestListFoldersSortsBySortThenCreateTimeDesc(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRemoteFolders(scope.ScopeID, []FolderRow{
		{ID: "old", Name: "旧", Sort: 0, CreateTime: 1000},
		{ID: "new", Name: "新", Sort: 0, CreateTime: 2000},
	}); err != nil {
		t.Fatal(err)
	}
	folders, err := db.ListFolders(scope.ScopeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 2 || folders[0].ID != "new" || folders[1].ID != "old" {
		t.Fatalf("排序应与服务端一致（sort ASC, create_time DESC）: %+v", folders)
	}
}

func TestApplyRemoteNotesPreservesDirtyFolder(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{
		{ID: "n1", Kind: "NOTE", Title: "a", FolderID: "f1", Version: 1},
	}); err != nil {
		t.Fatal(err)
	}
	row, _, _ := db.GetNote(scope.ScopeID, "n1")
	row.FolderID = "f2"
	if err := db.SaveNoteLocal(scope.ScopeID, row, `[]`, "h"); err != nil {
		t.Fatal(err)
	}

	// 离线改归类后，manifest 不应把它打回 f1
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{
		{ID: "n1", Kind: "NOTE", Title: "a", FolderID: "f1", Version: 2},
	}); err != nil {
		t.Fatal(err)
	}
	row, _, _ = db.GetNote(scope.ScopeID, "n1")
	if row.FolderID != "f2" || !row.Dirty {
		t.Fatalf("dirty 行的 folder_id 应保留本地值: %+v", row)
	}
}

func TestUncategorizedFilterAndFolderCounts(t *testing.T) {
	db := openTestStore(t)
	scope := Scope{ScopeID: "s", ServerURL: "http://x/api", UserID: "u", Username: "u"}
	if err := db.SaveScope(scope); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRemoteNotes(scope.ScopeID, []RemoteNote{
		{ID: "n1", Kind: "NOTE", Title: "a", FolderID: "f1", Version: 1},
		{ID: "n2", Kind: "NOTE", Title: "b", FolderID: "f1", Version: 1},
		{ID: "n3", Kind: "NOTE", Title: "c", Version: 1},
		{ID: "p1", Kind: "POST", Title: "d", Version: 1},
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := db.ListNotes(scope.ScopeID, "NOTE", UncategorizedFolderID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "n3" {
		t.Fatalf("未分类 = %+v", rows)
	}

	counts, err := db.CountNotesByFolder(scope.ScopeID)
	if err != nil {
		t.Fatal(err)
	}
	if counts["f1"] != 2 || counts[""] != 1 || counts["p1"] != 0 {
		t.Fatalf("counts = %+v", counts)
	}
}
