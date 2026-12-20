package localfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seedFolderTree 造一棵最小目录树：Markdown、非 Markdown、隐藏目录、node_modules 与子目录。
func seedFolderTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("b.md", "b")
	write("a.markdown", "a")
	write("ignore.txt", "x")
	write("sub/c.md", "c")
	write("sub/deep/d.md", "d")
	write("node_modules/skip.md", "skip")
	write(".hidden/skip.md", "skip")
	return root
}

func TestOpenRootRegistersAndPersists(t *testing.T) {
	svc := openTestService(t)
	rootPath := seedFolderTree(t)

	root, err := svc.openRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	if !root.Exists || root.Name == "" {
		t.Fatalf("root = %+v", root)
	}

	roots, err := svc.ListRoots()
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 || !samePath(roots[0].Path, root.Path) {
		t.Fatalf("roots = %+v", roots)
	}

	// 重新构造 Service（模拟重启）：ListRoots 应恢复登记，ListDir 仍可用。
	restarted := New(svc.db)
	roots, err = restarted.ListRoots()
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 {
		t.Fatalf("restart roots = %+v", roots)
	}
	if _, err := restarted.ListDir(roots[0].Path, ""); err != nil {
		t.Fatalf("重启后 ListDir: %v", err)
	}
}

func TestOpenRootRejectsFile(t *testing.T) {
	svc := openTestService(t)
	file := writeTempFile(t, "note.md", []byte("x"))
	if _, err := svc.openRoot(file); err == nil {
		t.Fatal("文件不应作为文件夹打开")
	}
}

func TestListDirFiltersSortsAndIgnoresNoise(t *testing.T) {
	svc := openTestService(t)
	root, err := svc.openRoot(seedFolderTree(t))
	if err != nil {
		t.Fatal(err)
	}

	listing, err := svc.ListDir(root.Path, "")
	if err != nil {
		t.Fatal(err)
	}
	if listing.Truncated || listing.DepthLimited {
		t.Fatalf("listing = %+v", listing)
	}
	var names []string
	for _, entry := range listing.Entries {
		names = append(names, entry.Name)
	}
	// 目录在前，文件按名称升序；非 Markdown / 隐藏目录 / node_modules 不出现。
	want := []string{"sub", "a.markdown", "b.md"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("entries = %v, want %v", names, want)
	}
	if listing.Entries[0].IsDir != true || listing.Entries[1].IsDir != false {
		t.Fatalf("排序错误: %+v", listing.Entries)
	}

	sub, err := svc.ListDir(root.Path, "sub")
	if err != nil {
		t.Fatal(err)
	}
	if len(sub.Entries) != 2 || sub.Entries[0].Name != "deep" || sub.Entries[1].Name != "c.md" {
		t.Fatalf("sub entries = %+v", sub.Entries)
	}
}

func TestListDirRejectsEscapesAndUnknownRoots(t *testing.T) {
	svc := openTestService(t)
	rootPath := seedFolderTree(t)
	root, err := svc.openRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, sub := range []string{"..", "../", "sub/../..", filepath.Join(rootPath, "sub")} {
		if _, err := svc.ListDir(root.Path, sub); err == nil {
			t.Fatalf("子路径 %q 应被拒绝", sub)
		}
	}
	if _, err := svc.ListDir(t.TempDir(), ""); err == nil {
		t.Fatal("未打开的根应被拒绝")
	}
}

func TestListDirDepthLimit(t *testing.T) {
	svc := openTestService(t)
	root := t.TempDir()
	depthDir := root
	for i := 1; i <= maxFolderBrowseDepth; i++ {
		depthDir = filepath.Join(depthDir, "level")
		if err := os.MkdirAll(depthDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(depthDir, "deep.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	opened, err := svc.openRoot(root)
	if err != nil {
		t.Fatal(err)
	}

	sub := ""
	for i := 0; i <= maxFolderBrowseDepth; i++ {
		listing, err := svc.ListDir(opened.Path, sub)
		if err != nil {
			t.Fatalf("depth %d: %v", i, err)
		}
		if i == maxFolderBrowseDepth {
			if !listing.DepthLimited || len(listing.Entries) != 0 {
				t.Fatalf("depth limit listing = %+v", listing)
			}
			return
		}
		if len(listing.Entries) != 1 || !listing.Entries[0].IsDir {
			t.Fatalf("depth %d entries = %+v", i, listing.Entries)
		}
		sub = strings.TrimPrefix(filepath.Join(sub, "level"), string(filepath.Separator))
	}
	t.Fatal("未触发层级上限")
}

func TestRemoveRootUnregisters(t *testing.T) {
	svc := openTestService(t)
	root, err := svc.openRoot(seedFolderTree(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RemoveRoot(root.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListDir(root.Path, ""); err == nil {
		t.Fatal("移除后不应还能列目录")
	}
	roots, err := svc.ListRoots()
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 0 {
		t.Fatalf("roots = %+v", roots)
	}
}

func TestListRootsMarksMissingRoot(t *testing.T) {
	svc := openTestService(t)
	if err := svc.db.UpsertRecentFolder(`C:\does-not-exist\notes`, "notes", 1); err != nil {
		t.Fatal(err)
	}
	roots, err := svc.ListRoots()
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 || roots[0].Exists {
		t.Fatalf("roots = %+v", roots)
	}
}
