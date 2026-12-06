package notes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cc.naihao/simplenotes/desktop/internal/api"
	"cc.naihao/simplenotes/desktop/internal/media"
	"cc.naihao/simplenotes/desktop/internal/store"
)

func TestContentHashNormalizesLineEndings(t *testing.T) {
	base := store.NoteRow{Title: "t", Content: "a\nb", Tags: []string{"x", "y"}}
	crlf := base
	crlf.Content = "a\r\nb"

	if ContentHash(base) != ContentHash(crlf) {
		t.Fatal("CRLF 与 LF 应得到相同 hash")
	}
}

func TestContentHashCoversSyncFields(t *testing.T) {
	base := store.NoteRow{Title: "t", Content: "a", Tags: []string{"x"}}
	changedTitle := base
	changedTitle.Title = "t2"
	changedFolder := base
	changedFolder.FolderID = "f1"
	changedPinned := base
	changedPinned.Pinned = true

	seen := map[string]bool{ContentHash(base): true}
	for _, row := range []store.NoteRow{changedTitle, changedFolder, changedPinned} {
		hash := ContentHash(row)
		if seen[hash] {
			t.Fatalf("同步字段变化应改变 hash: %+v", row)
		}
		seen[hash] = true
	}
}

func TestSortedTagNames(t *testing.T) {
	got := sortedTagNames([]tagBrief{{Name: "b"}, {Name: " a "}, {Name: ""}, {Name: "b"}})
	want := []string{"a", "b"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func openTestNotes(t *testing.T) *Service {
	t.Helper()
	db, err := store.OpenAt(filepath.Join(t.TempDir(), "desktop.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return New(db, api.New(db, "http://127.0.0.1:1/api"))
}

func TestImportFileLocalWorksWithoutLogin(t *testing.T) {
	svc := openTestNotes(t)
	result, err := svc.ImportFile(ImportInput{Title: "本地导入", Content: "正文", Target: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.Note == nil {
		t.Fatalf("result = %+v", result)
	}
	note := result.Note
	if !note.LocalOnly || note.FolderID != "" || note.Dirty {
		t.Fatalf("本地导入状态错误: %+v", note)
	}

	rows, err := svc.List("NOTE", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != note.ID || !rows[0].LocalOnly {
		t.Fatalf("列表 = %+v", rows)
	}
	filtered, err := svc.List("NOTE", UncategorizedFolderID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 {
		t.Fatalf("未分类 = %+v", filtered)
	}

	folders, err := svc.Folders()
	if err != nil {
		t.Fatal(err)
	}
	wantFolders := []struct {
		id    string
		name  string
		count int
	}{
		{"", "全部笔记", 1},
		{UncategorizedFolderID, "未分类", 1},
	}
	if len(folders) != len(wantFolders) {
		t.Fatalf("folders = %+v", folders)
	}
	for i, want := range wantFolders {
		if folders[i].ID != want.id || folders[i].Name != want.name || folders[i].NoteCount != want.count {
			t.Fatalf("folders[%d] = %+v, want %+v", i, folders[i], want)
		}
	}

	saved, err := svc.Save(SaveInput{
		ID: note.ID, Title: "改名", Content: "新正文", FolderID: "",
	})
	if err != nil || saved == nil || saved.State != "synced" {
		t.Fatalf("save = %+v, err=%v", saved, err)
	}
	deleted, err := svc.Delete(note.ID)
	if err != nil || deleted == nil || deleted.State != "deleted" {
		t.Fatalf("delete = %+v, err=%v", deleted, err)
	}
	rows, _ = svc.List("NOTE", "", "")
	if len(rows) != 0 {
		t.Fatalf("删除后仍有记录: %+v", rows)
	}
}

func TestSaveLocalNoteMovesBetweenUncategorizedAndFolder(t *testing.T) {
	svc := openTestNotes(t)
	if err := svc.db.SaveLocalFolder("lf1", "工作", 0, ""); err != nil {
		t.Fatalf("创建本地文件夹: %v", err)
	}
	imported, err := svc.ImportFile(ImportInput{Title: "归类测试", Content: "正文", Target: "local"})
	if err != nil || imported == nil || imported.Note == nil {
		t.Fatalf("import: %+v, err=%v", imported, err)
	}

	// 移到本地文件夹
	saved, err := svc.Save(SaveInput{
		ID: imported.Note.ID, Title: "归类测试", Content: "正文", FolderID: "lf1",
	})
	if err != nil || saved == nil || saved.Note == nil || saved.Note.FolderID != "lf1" {
		t.Fatalf("save folder: %+v, err=%v", saved, err)
	}
	folders, err := svc.Folders()
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if folder.ID == "lf1" && folder.NoteCount != 1 {
			t.Fatalf("文件夹数量 = %d", folder.NoteCount)
		}
		if folder.ID == UncategorizedFolderID && folder.NoteCount != 0 {
			t.Fatalf("未分类数量 = %d", folder.NoteCount)
		}
	}

	// 再移回未分类
	saved, err = svc.Save(SaveInput{
		ID: imported.Note.ID, Title: "归类测试", Content: "正文", FolderID: UncategorizedFolderID,
	})
	if err != nil || saved == nil || saved.Note == nil || saved.Note.FolderID != "" {
		t.Fatalf("save uncategorized: %+v, err=%v", saved, err)
	}
	rows, err := svc.List("NOTE", UncategorizedFolderID, "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("未分类列表 = %+v, err=%v", rows, err)
	}
}

func TestCreateWithoutLoginWritesLocal(t *testing.T) {
	svc := openTestNotes(t)
	result, err := svc.Create(CreateInput{Kind: "POST", Title: "本地新建", Content: ""})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.Note == nil || !result.Note.LocalOnly {
		t.Fatalf("result = %+v", result)
	}
	if result.Note.Kind != "NOTE" {
		t.Fatalf("免登录模式应强制 NOTE，got %s", result.Note.Kind)
	}
	if result.Note.FolderID != "" {
		t.Fatalf("应用内新建应为未分类，got %q", result.Note.FolderID)
	}
}

func TestCreateTargetLocalWhileLoggedIn(t *testing.T) {
	db, err := store.OpenAt(filepath.Join(t.TempDir(), "desktop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SaveScope(store.Scope{
		ScopeID: "srv:s", ServerURL: "http://s", UserID: "u", Username: "u",
	}); err != nil {
		t.Fatal(err)
	}
	svc := New(db, api.New(db, "http://unused"))

	result, err := svc.Create(CreateInput{Kind: "POST", Title: "本地优先", Target: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.Note == nil || !result.Note.LocalOnly {
		t.Fatalf("result = %+v", result)
	}
	if result.Note.Kind != "NOTE" || result.Note.FolderID != "" || result.Note.Dirty {
		t.Fatalf("本地新建状态错误: %+v", result.Note)
	}
	if _, found, err := db.GetNote("local", result.Note.ID); err != nil || !found {
		t.Fatalf("应写入 local scope: found=%v err=%v", found, err)
	}
	if _, found, err := db.GetNote("srv:s", result.Note.ID); err != nil || found {
		t.Fatalf("不应写入服务端 scope: found=%v err=%v", found, err)
	}
}

func TestCreateServerWithoutLoginReturnsError(t *testing.T) {
	svc := openTestNotes(t)
	result, err := svc.Create(CreateInput{Title: "云端新建", Target: "server"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "error" || result.Note != nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestCreateServerOnlineWritesSyncedRow(t *testing.T) {
	db := openPromoteStore(t)
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/desktop/notes" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": body["id"], "title": "未命名", "content": "",
			"folderId": nil, "tags": []string{}, "pinned": false,
			"version": 5, "updateTime": "2026-12-06T00:00:00Z",
		})
	}))
	defer server.Close()

	svc := New(db, api.New(db, server.URL))
	result, err := svc.Create(CreateInput{Kind: "NOTE", Title: "未命名", Content: "", Target: "server"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "synced" || result.Note == nil {
		t.Fatalf("result = %+v", result)
	}
	note := result.Note
	if note.LocalOnly || note.Dirty || note.BaseVersion != 5 || note.RemoteVersion != 5 {
		t.Fatalf("创建后状态错误: %+v", note)
	}
	if body["id"] != note.ID {
		t.Fatalf("POST id = %v, want %s", body["id"], note.ID)
	}
	row, found, err := db.GetNote("srv:s", note.ID)
	if err != nil || !found {
		t.Fatalf("应写入服务端 scope: found=%v err=%v", found, err)
	}
	if row.Dirty || row.RemoteVersion != 5 || row.ContentLoaded != true {
		t.Fatalf("本地行状态错误: %+v", row)
	}
}

func TestCreateServerFailureLeavesNoRow(t *testing.T) {
	db := openPromoteStore(t)
	var postedID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		postedID, _ = body["id"].(string)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"没有操作权限"}`))
	}))
	defer server.Close()

	svc := New(db, api.New(db, server.URL))
	result, err := svc.Create(CreateInput{Title: "会被拒绝", Target: "server"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "error" || result.Note != nil || result.Message != "没有操作权限" {
		t.Fatalf("result = %+v", result)
	}
	if _, found, _ := db.GetNote("srv:s", postedID); found {
		t.Fatal("失败后不应写入服务端 scope")
	}
}

func TestCreateServerOfflineLeavesNoRow(t *testing.T) {
	db := openPromoteStore(t)
	svc := New(db, api.New(db, "http://127.0.0.1:1"))

	result, err := svc.Create(CreateInput{Title: "离线新建", Target: "server"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "offline" || result.Note != nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestImportFileServerOnlineWritesSyncedRow(t *testing.T) {
	db := openPromoteStore(t)
	var postedID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/desktop/notes" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		postedID, _ = body["id"].(string)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": postedID, "title": "导入", "content": "正文",
			"folderId": nil, "tags": []string{}, "pinned": false,
			"version": 2, "updateTime": "2026-12-06T00:00:00Z",
		})
	}))
	defer server.Close()

	svc := New(db, api.New(db, server.URL))
	result, err := svc.ImportFile(ImportInput{Title: "导入", Content: "正文", Target: "server"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "synced" || result.Note == nil || result.Note.LocalOnly {
		t.Fatalf("result = %+v", result)
	}
	row, found, err := db.GetNote("srv:s", postedID)
	if err != nil || !found || row.Dirty || row.RemoteVersion != 2 {
		t.Fatalf("云端导入行错误: found=%v row=%+v err=%v", found, row, err)
	}
}

func TestImportFileServerFailureLeavesNoRow(t *testing.T) {
	db := openPromoteStore(t)
	var postedID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		postedID, _ = body["id"].(string)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"没有操作权限"}`))
	}))
	defer server.Close()

	svc := New(db, api.New(db, server.URL))
	result, err := svc.ImportFile(ImportInput{Title: "导入", Content: "正文", Target: "server"})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "error" || result.Note != nil {
		t.Fatalf("result = %+v", result)
	}
	if _, found, _ := db.GetNote("srv:s", postedID); found {
		t.Fatal("失败后不应写入服务端 scope")
	}
}

func TestPromoteLocalMovesScopeAndCreates(t *testing.T) {
	db, err := store.OpenAt(filepath.Join(t.TempDir(), "desktop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SaveScope(store.Scope{
		ScopeID: "srv:s", ServerURL: "http://s", UserID: "u", Username: "u",
	}); err != nil {
		t.Fatal(err)
	}

	svc := New(db, api.New(db, "http://unused"))
	imported, err := svc.ImportFile(ImportInput{Title: "待同步", Content: "正文", Target: "local"})
	if err != nil || imported == nil || imported.Note == nil {
		t.Fatalf("import: %+v, err=%v", imported, err)
	}

	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/desktop/notes" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + imported.Note.ID + `","title":"待同步","content":"正文","folderId":null,"tags":[],"pinned":false,"version":7,"updateTime":"2026-12-06T00:00:00Z"}`))
	}))
	defer server.Close()
	svc = New(db, api.New(db, server.URL))

	result, err := svc.PromoteLocal(imported.Note.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "synced" || result.Note == nil {
		t.Fatalf("result = %+v", result)
	}
	if result.Note.LocalOnly || result.Note.FolderID != "" || result.Note.Dirty {
		t.Fatalf("迁移后状态错误: %+v", result.Note)
	}
	if body["id"] != imported.Note.ID {
		t.Fatalf("POST id = %v, want %s", body["id"], imported.Note.ID)
	}
	if body["folderId"] != nil {
		t.Fatalf("未分类不应发送 folderId: %v", body["folderId"])
	}
	if _, found, _ := db.GetNote("local", imported.Note.ID); found {
		t.Fatal("迁移后不应仍在 local")
	}
	moved, found, err := db.GetNote("srv:s", imported.Note.ID)
	if err != nil || !found {
		t.Fatalf("moved: found=%v err=%v", found, err)
	}
	if moved.Dirty || moved.BaseVersion != 7 || moved.Title != "待同步" || moved.Content != "正文" {
		t.Fatalf("同步后本地状态错误: %+v", moved)
	}
}

func TestPromoteLocalKeepsLocalOnServerRejection(t *testing.T) {
	db, err := store.OpenAt(filepath.Join(t.TempDir(), "desktop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SaveScope(store.Scope{
		ScopeID: "srv:s", ServerURL: "http://s", UserID: "u", Username: "u",
	}); err != nil {
		t.Fatal(err)
	}

	svc := New(db, api.New(db, "http://unused"))
	imported, err := svc.ImportFile(ImportInput{Title: "会被拒绝", Content: "正文", Target: "local"})
	if err != nil || imported == nil || imported.Note == nil {
		t.Fatalf("import: %+v, err=%v", imported, err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad folder"}`))
	}))
	defer server.Close()
	svc = New(db, api.New(db, server.URL))

	result, err := svc.PromoteLocal(imported.Note.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "error" || result.Note != nil {
		t.Fatalf("result = %+v", result)
	}
	if _, found, _ := db.GetNote("srv:s", imported.Note.ID); found {
		t.Fatal("失败后不应写入服务端 scope")
	}
	local, found, _ := db.GetNote("local", imported.Note.ID)
	if !found || local.Dirty || local.Content != "正文" {
		t.Fatalf("失败后本地行应保持原样: found=%v row=%+v", found, local)
	}
}

var promoteTestPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

func openPromoteStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.OpenAt(filepath.Join(t.TempDir(), "desktop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SaveScope(store.Scope{
		ScopeID: "srv:s", ServerURL: "http://s", UserID: "u", Username: "u",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetToken("token"); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedLocalMedia(t *testing.T, db *store.Store) {
	t.Helper()
	root := filepath.Join(filepath.Dir(db.Path()), "media", "local")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "att1.png"), promoteTestPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertLocalAttachment(store.LocalAttachment{
		ID: "att1", ScopeID: "local", OriginalName: "a.png",
		MimeType: "image/png", SizeBytes: int64(len(promoteTestPNG)), StorageKey: "att1.png",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPromoteLocalPersistsRewrittenMediaRefs(t *testing.T) {
	db := openPromoteStore(t)
	seedLocalMedia(t, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/desktop/media":
			_, _ = w.Write([]byte(`{"id":"srv-att"}`))
		case "/desktop/notes":
			_, _ = w.Write([]byte(`{"id":"n1","title":"带图","content":"正文 ![a](/api/media/srv-att) 结束","folderId":null,"tags":[],"pinned":false,"version":3,"updateTime":"2026-12-06T00:00:00Z"}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	apiService := api.New(db, server.URL)
	svc := New(db, apiService, media.New(db, apiService))

	row := store.NoteRow{
		ID: "n1", Kind: "NOTE", Title: "带图", Content: "正文 ![a](local-media/att1) 结束",
		ContentLoaded: true, UpdatedAt: time.Now().UnixMilli(),
	}
	if err := db.InsertNoteLocal("local", row, "[]", ContentHash(row)); err != nil {
		t.Fatal(err)
	}

	result, err := svc.PromoteLocal("n1", "")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "synced" || result.Note == nil {
		t.Fatalf("result = %+v", result)
	}
	moved, found, err := db.GetNote("srv:s", "n1")
	if err != nil || !found {
		t.Fatalf("moved: found=%v err=%v", found, err)
	}
	if !strings.Contains(moved.Content, "/api/media/srv-att") {
		t.Fatalf("本地缓存应改写为服务端引用，实际: %q", moved.Content)
	}
	if !strings.Contains(result.Note.Content, "/api/media/srv-att") {
		t.Fatalf("返回内容应改写为服务端引用，实际: %q", result.Note.Content)
	}
}

func TestPromoteLocalKeepsLocalRefsOnRejection(t *testing.T) {
	db := openPromoteStore(t)
	seedLocalMedia(t, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/desktop/media":
			_, _ = w.Write([]byte(`{"id":"srv-att"}`))
		case "/desktop/notes":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"bad"}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	apiService := api.New(db, server.URL)
	svc := New(db, apiService, media.New(db, apiService))

	original := "正文 ![a](local-media/att1) 结束"
	row := store.NoteRow{
		ID: "n1", Kind: "NOTE", Title: "带图", Content: original,
		ContentLoaded: true, UpdatedAt: time.Now().UnixMilli(),
	}
	if err := db.InsertNoteLocal("local", row, "[]", ContentHash(row)); err != nil {
		t.Fatal(err)
	}

	result, err := svc.PromoteLocal("n1", "")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "error" || result.Note != nil {
		t.Fatalf("result = %+v", result)
	}
	if _, found, _ := db.GetNote("srv:s", "n1"); found {
		t.Fatal("失败后不应写入服务端 scope")
	}
	local, found, err := db.GetNote("local", "n1")
	if err != nil || !found {
		t.Fatalf("local: found=%v err=%v", found, err)
	}
	if local.Content != original {
		t.Fatalf("失败后本地缓存应保持本地引用，实际: %q", local.Content)
	}
}

func TestDeleteOnlineMarksTombstone(t *testing.T) {
	db := openPromoteStore(t)
	var request string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request = r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	svc := New(db, api.New(db, server.URL))
	if err := db.UpsertNoteFromServer("srv:s", store.NoteRow{
		ID: "n1", Kind: "NOTE", Title: "t", Content: "c", ContentLoaded: true,
	}, "[]", "h"); err != nil {
		t.Fatal(err)
	}

	result, err := svc.Delete("n1")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "deleted" {
		t.Fatalf("result = %+v", result)
	}
	if request != "DELETE /desktop/notes/n1" {
		t.Fatalf("request = %q", request)
	}
	row, found, err := db.GetNote("srv:s", "n1")
	if err != nil || !found {
		t.Fatalf("row: found=%v err=%v", found, err)
	}
	if !row.Deleted || row.Dirty || !row.RemoteDeleted {
		t.Fatalf("服务端成功后应打墓碑: %+v", row)
	}
}

func TestDeleteOfflineLeavesNoteIntact(t *testing.T) {
	db := openPromoteStore(t)
	svc := New(db, api.New(db, "http://127.0.0.1:1"))
	if err := db.UpsertNoteFromServer("srv:s", store.NoteRow{
		ID: "n1", Kind: "NOTE", Title: "t", Content: "c", ContentLoaded: true,
	}, "[]", "h"); err != nil {
		t.Fatal(err)
	}

	result, err := svc.Delete("n1")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.State != "offline" || result.Message == "" {
		t.Fatalf("result = %+v", result)
	}
	row, found, err := db.GetNote("srv:s", "n1")
	if err != nil || !found {
		t.Fatalf("row: found=%v err=%v", found, err)
	}
	if row.Deleted || row.Dirty {
		t.Fatalf("删除失败不应改本地: %+v", row)
	}
}
