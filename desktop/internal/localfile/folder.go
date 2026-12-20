package localfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"cc.naihao/simplenotes/desktop/internal/store"
)

// 文件夹浏览上限（docs/desktop-local-file.md §3.10）：
// 单目录最多返回 2000 项、相对根最多展开 20 级；超出只截断不递归。
const (
	maxFolderEntriesPerDir = 2000
	maxFolderBrowseDepth   = 20
	maxOpenedRoots         = 10
)

// FolderRoot 是「文件夹」页签打开的磁盘根；Exists 用于提示目录已移动 / 删除。
type FolderRoot struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	OpenedAt int64  `json:"openedAt"`
	Exists   bool   `json:"exists"`
}

// FolderEntry 是目录中的一项；只含元数据，不读正文。
type FolderEntry struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	IsDir    bool   `json:"isDir"`
	Size     int64  `json:"size"`
	MtimeMs  int64  `json:"mtimeMs"`
	TooLarge bool   `json:"tooLarge"`
}

// DirListing 是单层目录的懒加载结果。
type DirListing struct {
	Path         string        `json:"path"`
	Entries      []FolderEntry `json:"entries"`
	Truncated    bool          `json:"truncated"`
	DepthLimited bool          `json:"depthLimited"`
}

// OpenFolderDialog 选择磁盘目录并登记为已打开的根；用户取消时返回 nil。
func (s *Service) OpenFolderDialog() (*FolderRoot, error) {
	path, err := application.Get().Dialog.OpenFile().
		SetTitle("打开文件夹").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
	path, err = normalizeDialogResult(path, err)
	if err != nil || path == "" {
		return nil, err
	}
	return s.openRoot(path)
}

// openRoot 校验目录、写入最近记录并登记到内存；由对话框与单测共用。
func (s *Service) openRoot(path string) (*FolderRoot, error) {
	rootPath, err := canonicalRootDir(path)
	if err != nil {
		return nil, err
	}
	openedAt := time.Now().UnixMilli()
	if err := s.db.UpsertRecentFolder(rootPath, filepath.Base(rootPath), openedAt); err != nil {
		return nil, fmt.Errorf("保存文件夹记录: %w", err)
	}
	roots, err := s.ListRoots()
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		if samePath(root.Path, rootPath) {
			return &root, nil
		}
	}
	return nil, errors.New("打开文件夹失败")
}

// ListRoots 返回最近打开的磁盘根，并重建本次会话的路径白名单。
func (s *Service) ListRoots() ([]FolderRoot, error) {
	rows, err := s.db.ListRecentFolders(maxOpenedRoots)
	if err != nil {
		return nil, err
	}
	s.replaceRoots(rows)

	out := make([]FolderRoot, 0, len(rows))
	for _, row := range rows {
		info, statErr := os.Stat(row.Path)
		out = append(out, FolderRoot{
			Path:     row.Path,
			Name:     row.Name,
			OpenedAt: row.OpenedAt,
			Exists:   statErr == nil && info.IsDir(),
		})
	}
	return out, nil
}

// RemoveRoot 移除一条磁盘根记录；只接受已登记的根。
func (s *Service) RemoveRoot(path string) error {
	registered, ok := s.openedRoot(path)
	if !ok {
		return errors.New("该文件夹未打开")
	}
	if err := s.db.DeleteRecentFolder(registered); err != nil {
		return err
	}
	s.rootsMu.Lock()
	delete(s.roots, registered)
	s.rootsMu.Unlock()
	return nil
}

// ListDir 懒加载一层目录：只返回目录与 Markdown 文件元数据，不读正文。
// subPath 必须是相对根的路径；根必须来自 OpenFolderDialog / ListRoots。
func (s *Service) ListDir(rootPath, subPath string) (*DirListing, error) {
	root, ok := s.openedRoot(rootPath)
	if !ok {
		return nil, errors.New("请先打开文件夹")
	}
	dir, depth, err := resolveDir(root, subPath)
	if err != nil {
		return nil, err
	}
	if depth >= maxFolderBrowseDepth {
		return &DirListing{Path: dir, Entries: []FolderEntry{}, DepthLimited: true}, nil
	}

	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取文件夹: %w", err)
	}

	entries := make([]FolderEntry, 0, len(items))
	for _, item := range items {
		// 跳过符号链接：既避免目录环，也避免通过链接逃出已打开的根。
		if item.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := item.Name()
		if item.IsDir() {
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			entries = append(entries, FolderEntry{
				Path: filepath.Join(dir, name), Name: name, IsDir: true,
			})
			continue
		}
		if !isMarkdownPath(name) {
			continue
		}
		info, infoErr := item.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			continue
		}
		entries = append(entries, FolderEntry{
			Path:     filepath.Join(dir, name),
			Name:     name,
			Size:     info.Size(),
			MtimeMs:  info.ModTime().UnixMilli(),
			TooLarge: info.Size() > maxFileSize,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		left, right := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if left != right {
			return left < right
		}
		return entries[i].Name < entries[j].Name
	})

	truncated := false
	if len(entries) > maxFolderEntriesPerDir {
		entries = entries[:maxFolderEntriesPerDir]
		truncated = true
	}
	return &DirListing{Path: dir, Entries: entries, Truncated: truncated}, nil
}

// canonicalRootDir 解析真实路径并确认是目录；后续所有比较都基于该路径。
func canonicalRootDir(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("文件夹路径不能为空")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("解析文件夹路径: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("打开文件夹: %w", err)
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", fmt.Errorf("打开文件夹: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("只能打开文件夹")
	}
	return realPath, nil
}

// resolveDir 把相对子路径收敛到根内，返回真实目录与层级深度。
func resolveDir(root, subPath string) (string, int, error) {
	subPath = strings.TrimSpace(subPath)
	if subPath == "" || subPath == "." {
		return root, 0, nil
	}
	if filepath.IsAbs(subPath) {
		return "", 0, errors.New("子路径必须是相对路径")
	}
	clean := filepath.Clean(subPath)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", 0, errors.New("子路径超出当前文件夹")
	}
	full := filepath.Join(root, clean)
	if !withinRoot(root, full) {
		return "", 0, errors.New("子路径超出当前文件夹")
	}
	realPath, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", 0, fmt.Errorf("打开子文件夹: %w", err)
	}
	if !withinRoot(root, realPath) {
		return "", 0, errors.New("子路径超出当前文件夹")
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", 0, err
	}
	if !info.IsDir() {
		return "", 0, errors.New("只能展开文件夹")
	}
	depth := len(strings.Split(clean, string(filepath.Separator)))
	return realPath, depth, nil
}

// withinRoot 校验 target 在 root 之内；Windows 下路径大小写不敏感。
func withinRoot(root, target string) bool {
	if samePath(root, target) {
		return true
	}
	prefix := strings.TrimRight(root, `/\`) + string(filepath.Separator)
	if runtime.GOOS == "windows" {
		return strings.HasPrefix(strings.ToLower(target), strings.ToLower(prefix))
	}
	return strings.HasPrefix(target, prefix)
}

// samePath 比较规范化后的路径；Windows 下忽略大小写。
func samePath(left, right string) bool {
	left, right = filepath.Clean(left), filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func (s *Service) replaceRoots(rows []store.RecentFolder) {
	s.rootsMu.Lock()
	defer s.rootsMu.Unlock()
	s.roots = make(map[string]struct{}, len(rows))
	for _, row := range rows {
		s.roots[row.Path] = struct{}{}
	}
}

// openedRoot 返回已登记根的规范路径；大小写差异按同一路径处理。
func (s *Service) openedRoot(path string) (string, bool) {
	s.rootsMu.RLock()
	defer s.rootsMu.RUnlock()
	if _, ok := s.roots[path]; ok {
		return path, true
	}
	for registered := range s.roots {
		if samePath(registered, path) {
			return registered, true
		}
	}
	return "", false
}
