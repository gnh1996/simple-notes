package store

import "time"

// RecentFolder 是一条「最近打开的磁盘文件夹」记录（docs/desktop-local-file.md §3.10）。
// 只保存路径 / 名称 / 时间，不保存展开状态或文件内容。
type RecentFolder struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	OpenedAt int64  `json:"openedAt"`
}

const recentFolderLimit = 10

// UpsertRecentFolder 记录一次打开，并把记录裁剪到最近 10 条。
func (s *Store) UpsertRecentFolder(path, name string, openedAt int64) error {
	if openedAt == 0 {
		openedAt = time.Now().UnixMilli()
	}
	if _, err := s.db.Exec(`
		INSERT INTO recent_folder (path, name, opened_at) VALUES (?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET name = excluded.name, opened_at = excluded.opened_at
	`, path, name, openedAt); err != nil {
		return err
	}
	_, err := s.db.Exec(`
		DELETE FROM recent_folder WHERE path NOT IN (
			SELECT path FROM recent_folder ORDER BY opened_at DESC LIMIT ?
		)
	`, recentFolderLimit)
	return err
}

// ListRecentFolders 按打开时间倒序返回最近记录。
func (s *Store) ListRecentFolders(limit int) ([]RecentFolder, error) {
	if limit <= 0 || limit > recentFolderLimit {
		limit = recentFolderLimit
	}
	rows, err := s.db.Query(`
		SELECT path, name, opened_at FROM recent_folder
		 ORDER BY opened_at DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RecentFolder, 0, limit)
	for rows.Next() {
		var item RecentFolder
		if err := rows.Scan(&item.Path, &item.Name, &item.OpenedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteRecentFolder 移除一条磁盘文件夹记录。
func (s *Store) DeleteRecentFolder(path string) error {
	_, err := s.db.Exec(`DELETE FROM recent_folder WHERE path = ?`, path)
	return err
}
