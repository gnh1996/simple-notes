package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// 同步域的本地表（docs/desktop-sync.md §4）。
//
// 只落地 M0 需要的最小集合：scope、笔记存根/缓存、文件夹、outbox。
// 正文按需缓存（content_loaded = 0 表示只有索引），未缓存时 content 为 NULL。

// Scope 是一次「服务器 + 账号」的数据归属。
type Scope struct {
	ScopeID   string `json:"scopeId"`
	ServerURL string `json:"serverUrl"`
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	Nickname  string `json:"nickname"`
	Active    bool   `json:"active"`
	CreatedAt int64  `json:"createdAt"`
}

// RemoteNote 是同步索引中的一行（manifest item）。
type RemoteNote struct {
	ID            string
	Kind          string
	Title         string
	FolderID      string
	Pinned        bool
	PublishStatus string
	Version       int64
	UpdatedAt     int64 // epoch ms
	Deleted       bool
}

// NoteRow 是本地缓存的笔记行；Content 为空表示正文尚未拉取。
type NoteRow struct {
	ID                    string   `json:"id"`
	Kind                  string   `json:"kind"`
	Title                 string   `json:"title"`
	FolderID              string   `json:"folderId"`
	Pinned                bool     `json:"pinned"`
	PublishStatus         string   `json:"publishStatus"`
	Tags                  []string `json:"tags"`
	Content               string   `json:"content"`
	ContentLoaded         bool     `json:"contentLoaded"`
	HasUnpublishedChanges bool     `json:"hasUnpublishedChanges"`
	RemoteVersion         int64    `json:"remoteVersion"`
	BaseVersion           int64    `json:"baseVersion"`
	Dirty                 bool     `json:"dirty"`
	Deleted               bool     `json:"deleted"`
	RemoteDeleted         bool     `json:"remoteDeleted"`
	LocalOnly             bool     `json:"localOnly"`
	Conflict              bool     `json:"conflict"`
	LocalHash             string   `json:"-"`
	UpdatedAt             int64    `json:"updatedAt"`
}

// 虚拟分组：只存在于桌面端，不写入 folder_local、不参与同步。
const (
	// UncategorizedFolderID 是「未分类」筛选（folder_id 为空）。
	UncategorizedFolderID = "uncategorized"
)

// FolderRow 是本地镜像的文件夹；虚拟分组也复用该结构。
type FolderRow struct {
	ID         string `json:"id"`
	ParentID   string `json:"parentId"`
	Name       string `json:"name"`
	Sort       int    `json:"sort"`
	NoteCount  int    `json:"noteCount"`
	CreateTime int64  `json:"createTime"`
	UpdatedAt  int64  `json:"updatedAt"`
	// Local 表示本地 scope 的文件夹，前端据此区分来源。
	Local bool `json:"local"`
}

// OutboxItem 是待重试的写操作。
type OutboxItem struct {
	ScopeID     string
	Entity      string
	ID          string
	Op          string
	Payload     string
	RetryCount  int
	NextRetryAt int64
}

func tagsJSON(tags []string) string {
	if tags == nil {
		return "[]"
	}
	raw, err := json.Marshal(tags)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// SaveScope 写入并激活一个 scope；同一时间只允许一个远端 scope 处于激活状态。
func (s *Store) SaveScope(scope Scope) error {
	if scope.CreatedAt == 0 {
		scope.CreatedAt = time.Now().UnixMilli()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE sync_scope SET active = 0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO sync_scope (scope_id, server_url, user_id, username, nickname, active, created_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(scope_id) DO UPDATE SET
			server_url = excluded.server_url,
			username   = excluded.username,
			nickname   = excluded.nickname,
			active     = 1
	`, scope.ScopeID, scope.ServerURL, scope.UserID, scope.Username, scope.Nickname, scope.CreatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

// ActiveScope 返回当前激活的 scope。
func (s *Store) ActiveScope() (Scope, bool, error) {
	var scope Scope
	var active int
	err := s.db.QueryRow(`
		SELECT scope_id, server_url, user_id, username, nickname, active, created_at
		  FROM sync_scope WHERE active = 1 LIMIT 1
	`).Scan(&scope.ScopeID, &scope.ServerURL, &scope.UserID, &scope.Username,
		&scope.Nickname, &active, &scope.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Scope{}, false, nil
	}
	if err != nil {
		return Scope{}, false, err
	}
	scope.Active = active == 1
	return scope, true, nil
}

// DeactivateScopes 让所有 scope 失活（登出 / 切号）；数据保留，切回即恢复。
func (s *Store) DeactivateScopes() error {
	_, err := s.db.Exec(`UPDATE sync_scope SET active = 0`)
	return err
}

// SetBaseURL 记录后端地址（含 /api）。
func (s *Store) SetBaseURL(url string) error {
	return s.Set("server.baseUrl", url)
}

// BaseURL 读取后端地址。
func (s *Store) BaseURL() (string, bool, error) {
	return s.Get("server.baseUrl")
}

// ApplyRemoteNotes 把 manifest 结果写入本地：新行只建存根，已缓存正文保持不变。
func (s *Store) ApplyRemoteNotes(scopeID string, rows []RemoteNote) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, row := range rows {
		v := 0
		if row.Pinned {
			v = 1
		}
		del := 0
		if row.Deleted {
			del = 1
		}
		if _, err := tx.Exec(`
			INSERT INTO note_local
				(scope_id, id, kind, title, folder_id, pinned, publish_status,
				 remote_version, updated_at, deleted, remote_deleted)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(scope_id, id) DO UPDATE SET
				kind           = excluded.kind,
				title          = excluded.title,
				-- 本地有未推送的归类修改时保留本地 folder_id，避免离线改文件夹被 manifest 打回
				folder_id      = CASE WHEN note_local.dirty = 1 THEN note_local.folder_id
				                      ELSE excluded.folder_id END,
				pinned         = excluded.pinned,
				publish_status = excluded.publish_status,
				remote_version = excluded.remote_version,
				updated_at     = excluded.updated_at,
				-- 本地有未推送修改时不跟随远端删除，交给冲突处理
				deleted        = CASE WHEN note_local.dirty = 1 THEN note_local.deleted
				                      ELSE excluded.deleted END,
				remote_deleted = excluded.remote_deleted
		`, scopeID, row.ID, row.Kind, row.Title, nullable(row.FolderID), v,
			nullable(row.PublishStatus), row.Version, row.UpdatedAt, del, del); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListNotes 返回本地索引（不含未缓存的正文）。
func (s *Store) ListNotes(scopeID, kind, folderID, keyword string) ([]NoteRow, error) {
	sqlText := `
		SELECT id, kind, title, folder_id, pinned, publish_status, tags_json,
		       content, content_loaded, has_unpublished_changes, remote_version, base_version,
		       dirty, deleted, remote_deleted, updated_at
		  FROM note_local
		 WHERE scope_id = ? AND kind = ? AND deleted = 0`
	args := []any{scopeID, kind}
	if folderID == UncategorizedFolderID {
		sqlText += ` AND (folder_id IS NULL OR folder_id = '')`
	} else if folderID != "" {
		sqlText += ` AND folder_id = ?`
		args = append(args, folderID)
	}
	if keyword != "" {
		sqlText += ` AND title LIKE '%' || ? || '%'`
		args = append(args, keyword)
	}
	sqlText += ` ORDER BY pinned DESC, updated_at DESC`
	return s.queryNoteRows(sqlText, args...)
}

// ListNotesInFolders 返回指定文件夹集合（含子树）中的笔记；ids 为空时返回空列表。
func (s *Store) ListNotesInFolders(scopeID, kind string, folderIDs []string, keyword string) ([]NoteRow, error) {
	if len(folderIDs) == 0 {
		return []NoteRow{}, nil
	}
	placeholders := make([]string, 0, len(folderIDs))
	args := []any{scopeID, kind}
	for _, id := range folderIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	sqlText := `
		SELECT id, kind, title, folder_id, pinned, publish_status, tags_json,
		       content, content_loaded, has_unpublished_changes, remote_version, base_version,
		       dirty, deleted, remote_deleted, updated_at
		  FROM note_local
		 WHERE scope_id = ? AND kind = ? AND deleted = 0
		   AND folder_id IN (` + strings.Join(placeholders, ",") + `)`
	if keyword != "" {
		sqlText += ` AND title LIKE '%' || ? || '%'`
		args = append(args, keyword)
	}
	sqlText += ` ORDER BY pinned DESC, updated_at DESC`
	return s.queryNoteRows(sqlText, args...)
}

func (s *Store) queryNoteRows(sqlText string, args ...any) ([]NoteRow, error) {
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]NoteRow, 0, 32)
	for rows.Next() {
		var row NoteRow
		var folder, content, publish sql.NullString
		var hasChanges sql.NullInt64
		var tags string
		var loaded, pinned, dirty, deleted, remoteDeleted int
		if err := rows.Scan(&row.ID, &row.Kind, &row.Title, &folder, &pinned, &publish,
			&tags, &content, &loaded, &hasChanges, &row.RemoteVersion, &row.BaseVersion,
			&dirty, &deleted, &remoteDeleted, &row.UpdatedAt); err != nil {
			return nil, err
		}
		row.FolderID = folder.String
		row.Content = content.String
		row.PublishStatus = publish.String
		row.HasUnpublishedChanges = hasChanges.Valid && hasChanges.Int64 == 1
		row.Tags = parseTags(tags)
		row.ContentLoaded = loaded == 1
		row.Pinned = pinned == 1
		row.Dirty = dirty == 1
		row.Deleted = deleted == 1
		row.RemoteDeleted = remoteDeleted == 1
		out = append(out, row)
	}
	return out, rows.Err()
}

// GetNote 按 id 读取本地行（scope 内唯一）。
func (s *Store) GetNote(scopeID, id string) (NoteRow, bool, error) {
	var row NoteRow
	var folder, content, publish sql.NullString
	var hasChanges sql.NullInt64
	var tags string
	var loaded, pinned, dirty, deleted, remoteDeleted int
	err := s.db.QueryRow(`
		SELECT id, kind, title, folder_id, pinned, publish_status, tags_json,
		       content, content_loaded, has_unpublished_changes, remote_version, base_version,
		       dirty, deleted, remote_deleted, updated_at
		  FROM note_local WHERE scope_id = ? AND id = ?
	`, scopeID, id).Scan(&row.ID, &row.Kind, &row.Title, &folder, &pinned, &publish,
		&tags, &content, &loaded, &hasChanges, &row.RemoteVersion, &row.BaseVersion,
		&dirty, &deleted, &remoteDeleted, &row.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return NoteRow{}, false, nil
	}
	if err != nil {
		return NoteRow{}, false, err
	}
	row.FolderID = folder.String
	row.Content = content.String
	row.PublishStatus = publish.String
	row.HasUnpublishedChanges = hasChanges.Valid && hasChanges.Int64 == 1
	row.Tags = parseTags(tags)
	row.ContentLoaded = loaded == 1
	row.Pinned = pinned == 1
	row.Dirty = dirty == 1
	row.Deleted = deleted == 1
	row.RemoteDeleted = remoteDeleted == 1
	return row, true, nil
}

// SavePostState 更新文章发布状态 / 是否有未发布更改（打开详情时写入）。
func (s *Store) SavePostState(scopeID, id, status string, hasChanges bool) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET publish_status = ?, has_unpublished_changes = ?
		 WHERE scope_id = ? AND id = ?
	`, nullable(status), boolInt(hasChanges), scopeID, id)
	return err
}

// SaveNoteDetail 缓存正文并记录同步基线（M1 起由推送流程复用）。
func (s *Store) SaveNoteDetail(scopeID string, row NoteRow, tagsJSON, hash string) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET
			title          = ?,
			content        = ?,
			content_loaded = 1,
			folder_id      = ?,
			pinned         = ?,
			publish_status = ?,
			tags_json      = ?,
			has_unpublished_changes = ?,
			remote_version = ?,
			base_version   = ?,
			local_hash     = ?,
			base_hash      = ?,
			deleted        = 0,
			remote_deleted = 0,
			synced_at      = ?
		WHERE scope_id = ? AND id = ?
	`, row.Title, row.Content, nullable(row.FolderID), boolInt(row.Pinned),
		nullable(row.PublishStatus), tagsJSON, boolInt(row.HasUnpublishedChanges),
		row.RemoteVersion, row.RemoteVersion, hash, hash, time.Now().UnixMilli(), scopeID, row.ID)
	return err
}

// UpsertNoteFromServer 用服务端创建 / 详情响应写入一条已同步行（云端新建纯在线）。
// 行在本地不存在时插入，存在时（例如 409 对齐）覆盖为服务端状态。
func (s *Store) UpsertNoteFromServer(scopeID string, row NoteRow, tagsJSON, hash string) error {
	updatedAt := row.UpdatedAt
	if updatedAt == 0 {
		updatedAt = time.Now().UnixMilli()
	}
	_, err := s.db.Exec(`
		INSERT INTO note_local
			(scope_id, id, kind, title, content, content_loaded, folder_id, pinned,
			 publish_status, tags_json, has_unpublished_changes,
			 remote_version, base_version, local_hash, base_hash,
			 dirty, deleted, remote_deleted, updated_at, synced_at)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0, ?, ?)
		ON CONFLICT(scope_id, id) DO UPDATE SET
			kind                    = excluded.kind,
			title                   = excluded.title,
			content                 = excluded.content,
			content_loaded          = 1,
			folder_id               = excluded.folder_id,
			pinned                  = excluded.pinned,
			publish_status          = excluded.publish_status,
			tags_json               = excluded.tags_json,
			has_unpublished_changes = excluded.has_unpublished_changes,
			remote_version          = excluded.remote_version,
			base_version            = excluded.base_version,
			local_hash              = excluded.local_hash,
			base_hash               = excluded.base_hash,
			dirty                   = 0,
			deleted                 = 0,
			remote_deleted          = 0,
			updated_at              = excluded.updated_at,
			synced_at               = excluded.synced_at
	`, scopeID, row.ID, row.Kind, row.Title, row.Content, nullable(row.FolderID),
		boolInt(row.Pinned), nullable(row.PublishStatus), tagsJSON, boolInt(row.HasUnpublishedChanges),
		row.RemoteVersion, row.BaseVersion, hash, hash, updatedAt, time.Now().UnixMilli())
	return err
}

// InsertNoteLocal 离线新建：正文、hash、dirty 一次写入，版本从 0 开始。
func (s *Store) InsertNoteLocal(scopeID string, row NoteRow, tagsJSON, hash string) error {
	_, err := s.db.Exec(`
		INSERT INTO note_local
			(scope_id, id, kind, title, content, content_loaded, folder_id, pinned, tags_json,
			 remote_version, base_version, local_hash, dirty, deleted, remote_deleted, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, 0, 0, ?, 1, 0, 0, ?)
	`, scopeID, row.ID, row.Kind, row.Title, row.Content, nullable(row.FolderID),
		boolInt(row.Pinned), tagsJSON, hash, time.Now().UnixMilli())
	return err
}

// GetNoteAny 跨 scope 查找（纯本地副本 / 冲突副本的 id 只存在于 local scope）。
func (s *Store) GetNoteAny(id string) (string, NoteRow, bool, error) {
	row, found, err := s.GetNote("local", id)
	if err != nil {
		return "", NoteRow{}, false, err
	}
	if found {
		return "local", row, true, nil
	}
	scope, ok, err := s.ActiveScope()
	if err != nil || !ok {
		return "", NoteRow{}, false, err
	}
	row, found, err = s.GetNote(scope.ScopeID, id)
	if err != nil || !found {
		return scope.ScopeID, NoteRow{}, false, err
	}
	return scope.ScopeID, row, true, nil
}

// SaveNoteLocal 写入本地编辑（M1）：标记 dirty，但不改同步基线。
func (s *Store) SaveNoteLocal(scopeID string, row NoteRow, tagsJSON, hash string) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET
			title          = ?,
			content        = ?,
			content_loaded = 1,
			folder_id      = ?,
			pinned         = ?,
			tags_json      = ?,
			local_hash     = ?,
			dirty          = 1,
			updated_at     = ?
		WHERE scope_id = ? AND id = ?
	`, row.Title, row.Content, nullable(row.FolderID), boolInt(row.Pinned), tagsJSON,
		hash, time.Now().UnixMilli(), scopeID, row.ID)
	return err
}

// MarkNoteSynced 把一次成功推送的版本写回本地，清除 dirty。
func (s *Store) MarkNoteSynced(scopeID, id string, version int64, hash string) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET
			remote_version = ?,
			base_version   = ?,
			base_hash      = ?,
			local_hash     = ?,
			dirty          = 0,
			deleted        = 0,
			remote_deleted = 0,
			synced_at      = ?
		WHERE scope_id = ? AND id = ?
	`, version, version, hash, hash, time.Now().UnixMilli(), scopeID, id)
	return err
}

// UpsertRemoteFolders 用服务端列表同步本地镜像：保留本地 dirty 文件夹（未推送的改名）。
func (s *Store) UpsertRemoteFolders(scopeID string, folders []FolderRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if len(folders) == 0 {
		if _, err := tx.Exec(`DELETE FROM folder_local WHERE scope_id = ? AND dirty = 0`, scopeID); err != nil {
			return err
		}
	} else {
		args := []any{scopeID}
		placeholders := make([]string, 0, len(folders))
		for _, folder := range folders {
			placeholder := "?"
			placeholders = append(placeholders, placeholder)
			args = append(args, folder.ID)
		}
		if _, err := tx.Exec(`
			DELETE FROM folder_local
			 WHERE scope_id = ? AND dirty = 0
			   AND id NOT IN (`+strings.Join(placeholders, ",")+`)`, args...); err != nil {
			return err
		}
	}

	for _, folder := range folders {
		if err := upsertRemoteFolder(tx, scopeID, folder); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertRemoteFolder 写入 / 更新单个云端文件夹镜像（dirty=0），不删除其他文件夹。
// 新建文件夹只能走这里：用全量 UpsertRemoteFolders 传单条会把其他云端文件夹当成「服务端已删除」删掉。
func (s *Store) UpsertRemoteFolder(scopeID string, folder FolderRow) error {
	return upsertRemoteFolder(s.db, scopeID, folder)
}

type folderExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func upsertRemoteFolder(exec folderExecer, scopeID string, folder FolderRow) error {
	_, err := exec.Exec(`
		INSERT INTO folder_local (scope_id, id, parent_id, name, sort, create_time, dirty, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(scope_id, id) DO UPDATE SET
			parent_id  = excluded.parent_id,
			name       = excluded.name,
			sort       = excluded.sort,
			create_time = CASE WHEN folder_local.create_time = 0 THEN excluded.create_time
			                   ELSE folder_local.create_time END,
			updated_at = excluded.updated_at
		WHERE folder_local.dirty = 0
	`, scopeID, folder.ID, folder.ParentID, folder.Name, folder.Sort, folder.CreateTime, folder.UpdatedAt)
	return err
}

// SaveFolderLocal 写入云端文件夹的本地镜像改名（dirty=1）；create_time 只在首次写入时设置。
func (s *Store) SaveFolderLocal(scopeID, id, name string, sort int, parentID string) error {
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`
		INSERT INTO folder_local (scope_id, id, parent_id, name, sort, create_time, dirty, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(scope_id, id) DO UPDATE SET
			name = excluded.name, sort = excluded.sort, dirty = 1, updated_at = excluded.updated_at
	`, scopeID, id, parentID, name, sort, now, now)
	return err
}

// DeleteFolderLocal 删除云端文件夹的本地镜像（推送失败时由 outbox 重试服务端删除）。
func (s *Store) DeleteFolderLocal(scopeID, id string) error {
	_, err := s.db.Exec(`DELETE FROM folder_local WHERE scope_id = ? AND id = ?`, scopeID, id)
	return err
}

// GetFolder 按 scope 读取单个文件夹（本地 / 云端镜像通用）。
func (s *Store) GetFolder(scopeID, id string) (FolderRow, bool, error) {
	var folder FolderRow
	var parentID sql.NullString
	err := s.db.QueryRow(`
		SELECT id, parent_id, name, sort, create_time, updated_at FROM folder_local
		 WHERE scope_id = ? AND id = ?
	`, scopeID, id).Scan(&folder.ID, &parentID, &folder.Name, &folder.Sort,
		&folder.CreateTime, &folder.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return FolderRow{}, false, nil
	}
	if err != nil {
		return FolderRow{}, false, err
	}
	folder.ParentID = parentID.String
	return folder, true, nil
}

// SaveLocalFolder 写入本地文件夹：dirty 恒 0，永不进入 outbox / 同步。
func (s *Store) SaveLocalFolder(id, name string, sort int, parentID string) error {
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`
		INSERT INTO folder_local (scope_id, id, parent_id, name, sort, create_time, dirty, updated_at)
		VALUES ('local', ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(scope_id, id) DO UPDATE SET
			parent_id = excluded.parent_id, name = excluded.name, sort = excluded.sort,
			dirty = 0, updated_at = excluded.updated_at
	`, id, parentID, name, sort, now, now)
	return err
}

// FolderExists 判断 id 是否为指定 scope 中已存在的文件夹；空 id 与「未分类」返回 false。
func (s *Store) FolderExists(scopeID, id string) (bool, error) {
	if id == "" || id == UncategorizedFolderID {
		return false, nil
	}
	var count int
	err := s.db.QueryRow(`
		SELECT COUNT(*) FROM folder_local WHERE scope_id = ? AND id = ?
	`, scopeID, id).Scan(&count)
	return count > 0, err
}

// LocalFolderNameTaken 判断本地 scope 的同一父级下是否已有同名文件夹（trim、大小写不敏感）；
// excludeID 用于改名时排除自身。
func (s *Store) LocalFolderNameTaken(name, parentID, excludeID string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return false, nil
	}
	var count int
	err := s.db.QueryRow(`
		SELECT COUNT(*) FROM folder_local
		 WHERE scope_id = 'local'
		   AND COALESCE(parent_id, '') = ?
		   AND lower(name) = lower(?)
		   AND id <> ?
	`, parentID, name, excludeID).Scan(&count)
	return count > 0, err
}

// FolderHasChildren 判断指定 scope 的文件夹是否有子文件夹。
func (s *Store) FolderHasChildren(scopeID, id string) (bool, error) {
	var count int
	err := s.db.QueryRow(`
		SELECT COUNT(*) FROM folder_local
		 WHERE scope_id = ? AND COALESCE(parent_id, '') = ?
	`, scopeID, id).Scan(&count)
	return count > 0, err
}

// DeleteLocalFolder 删除本地自建文件夹，并把其中的笔记移回「未分类」。
func (s *Store) DeleteLocalFolder(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`
		UPDATE note_local SET folder_id = ''
		 WHERE scope_id = 'local' AND COALESCE(folder_id, '') = ?
	`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM folder_local WHERE scope_id = 'local' AND id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkFolderSynced 清除文件夹 dirty（重放成功后）。
func (s *Store) MarkFolderSynced(scopeID, id string) error {
	_, err := s.db.Exec(`UPDATE folder_local SET dirty = 0 WHERE scope_id = ? AND id = ?`, scopeID, id)
	return err
}

// MarkNoteDeletedLocal 本地删除：先墓碑 + dirty，等待推送。
func (s *Store) MarkNoteDeletedLocal(scopeID, id string) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET deleted = 1, dirty = 1, updated_at = ?
		 WHERE scope_id = ? AND id = ?
	`, time.Now().UnixMilli(), scopeID, id)
	return err
}

// MarkLocalOnlySaved 纯本地笔记保存后清除 dirty（不参与推送）。
func (s *Store) MarkLocalOnlySaved(scopeID, id string) error {
	_, err := s.db.Exec(`UPDATE note_local SET dirty = 0 WHERE scope_id = ? AND id = ?`, scopeID, id)
	return err
}

// MarkNoteCreateSynced 离线新建推送成功：只更新版本，不动正文 hash。
func (s *Store) MarkNoteCreateSynced(scopeID, id string, version int64) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET remote_version = ?, base_version = ?, dirty = 0, synced_at = ?
		 WHERE scope_id = ? AND id = ?
	`, version, version, time.Now().UnixMilli(), scopeID, id)
	return err
}

// MarkNoteDeleteSynced 服务端删除成功：保留墓碑，清除 dirty。
func (s *Store) MarkNoteDeleteSynced(scopeID, id string) error {
	_, err := s.db.Exec(`
		UPDATE note_local SET deleted = 1, dirty = 0, remote_deleted = 1, synced_at = ?
		 WHERE scope_id = ? AND id = ?
	`, time.Now().UnixMilli(), scopeID, id)
	return err
}

// DeleteNoteLocal 直接移除本地行（远端删除且本地无改动 / 或用户放弃本地副本）。
func (s *Store) DeleteNoteLocal(scopeID, id string) error {
	_, err := s.db.Exec(`DELETE FROM note_local WHERE scope_id = ? AND id = ?`, scopeID, id)
	return err
}

// MoveNoteScope 把一条纯本地笔记迁移到服务端 scope（保留 id，替换文件夹）。
func (s *Store) MoveNoteScope(fromScope, toScope, id, folderID string) error {
	result, err := s.db.Exec(`
		UPDATE note_local
		   SET scope_id = ?, folder_id = ?, dirty = 1, updated_at = ?
		 WHERE scope_id = ? AND id = ?
	`, toScope, nullable(folderID), time.Now().UnixMilli(), fromScope, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// MoveNoteScopeFromServer 把本地笔记迁移到服务端 scope，并写入服务端返回的字段与同步基线
// （纯在线「同步到云端」：POST 成功后再迁移，失败保持本地不动）。
func (s *Store) MoveNoteScopeFromServer(fromScope, toScope, id string, row NoteRow, tagsJSON, hash string) error {
	updatedAt := row.UpdatedAt
	if updatedAt == 0 {
		updatedAt = time.Now().UnixMilli()
	}
	result, err := s.db.Exec(`
		UPDATE note_local SET
			scope_id               = ?,
			kind                   = ?,
			title                  = ?,
			content                = ?,
			content_loaded         = 1,
			folder_id              = ?,
			pinned                 = ?,
			publish_status         = ?,
			tags_json              = ?,
			has_unpublished_changes = ?,
			remote_version         = ?,
			base_version           = ?,
			local_hash             = ?,
			base_hash              = ?,
			dirty                  = 0,
			deleted                = 0,
			remote_deleted         = 0,
			updated_at             = ?,
			synced_at              = ?
		 WHERE scope_id = ? AND id = ?
	`, toScope, row.Kind, row.Title, row.Content, nullable(row.FolderID), boolInt(row.Pinned),
		nullable(row.PublishStatus), tagsJSON, boolInt(row.HasUnpublishedChanges),
		row.RemoteVersion, row.BaseVersion, hash, hash, updatedAt, time.Now().UnixMilli(),
		fromScope, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// HasNoteInFolder 判断某个 scope 下是否存在指定文件夹的笔记（用于内置「本地文件」分组）。
func (s *Store) HasNoteInFolder(scopeID, folderID string) (bool, error) {
	var one int
	err := s.db.QueryRow(`
		SELECT 1 FROM note_local
		 WHERE scope_id = ? AND folder_id = ? AND deleted = 0 LIMIT 1
	`, scopeID, folderID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// CopyNoteLocal 把一行复制到指定 scope（删除冲突时「保留为本地副本」用）。
func (s *Store) CopyNoteLocal(fromScope string, row NoteRow, toScope string) (string, error) {
	newID := NewUUID()
	_, err := s.db.Exec(`
		INSERT INTO note_local
			(scope_id, id, kind, title, content, content_loaded, folder_id, pinned, tags_json,
			 publish_status, remote_version, base_version, local_hash, base_hash, dirty, deleted,
			 remote_deleted, updated_at, synced_at)
		VALUES (?, ?, ?, ?, ?, 1, NULL, ?, ?, NULL, 0, 0, ?, NULL, 0, 0, 0, ?, NULL)
	`, toScope, newID, row.Kind, row.Title+"（冲突副本）", row.Content, boolInt(row.Pinned),
		tagsJSON(row.Tags), row.LocalHash, time.Now().UnixMilli())
	if err != nil {
		return "", err
	}
	return newID, nil
}

// Enqueue 写入 outbox（同一实体合并为最新一条）。
func (s *Store) Enqueue(scopeID, entity, id, op, payload string) error {
	_, err := s.db.Exec(`
		INSERT INTO outbox (scope_id, entity, id, op, payload, retry_count, next_retry_at, created_at)
		VALUES (?, ?, ?, ?, ?, 0, 0, ?)
		ON CONFLICT(scope_id, entity, id) DO UPDATE SET
			op = excluded.op, payload = excluded.payload, retry_count = 0, next_retry_at = 0
	`, scopeID, entity, id, op, payload, time.Now().UnixMilli())
	return err
}

// PendingOutbox 返回待重试项。
func (s *Store) PendingOutbox(scopeID string) ([]OutboxItem, error) {
	rows, err := s.db.Query(`
		SELECT scope_id, entity, id, op, payload, retry_count, next_retry_at
		  FROM outbox WHERE scope_id = ? ORDER BY created_at ASC
	`, scopeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OutboxItem, 0, 8)
	for rows.Next() {
		var item OutboxItem
		if err := rows.Scan(&item.ScopeID, &item.Entity, &item.ID, &item.Op,
			&item.Payload, &item.RetryCount, &item.NextRetryAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// RemoveOutbox 删除已被成功重放的项；op 条件避免把同 id 新入队的后续操作一起删掉。
func (s *Store) RemoveOutbox(scopeID, entity, id, op string) error {
	_, err := s.db.Exec(`DELETE FROM outbox WHERE scope_id = ? AND entity = ? AND id = ? AND op = ?`,
		scopeID, entity, id, op)
	return err
}

// BumpOutbox 记录失败次数并安排下次重试（指数退避，上限 5 分钟）。
func (s *Store) BumpOutbox(scopeID, entity, id string) error {
	var retry int
	if err := s.db.QueryRow(`SELECT retry_count FROM outbox WHERE scope_id = ? AND entity = ? AND id = ?`,
		scopeID, entity, id).Scan(&retry); err != nil {
		return err
	}
	delay := time.Duration(1<<min(retry, 8)) * 2 * time.Second
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	_, err := s.db.Exec(`
		UPDATE outbox SET retry_count = retry_count + 1, next_retry_at = ?
		 WHERE scope_id = ? AND entity = ? AND id = ?
	`, time.Now().Add(delay).UnixMilli(), scopeID, entity, id)
	return err
}

// NewUUID 生成 v4 UUID（离线新建 / 冲突副本使用）。
// ListLocalNoteContents 返回纯本地笔记正文，供本地图片引用清理使用。
func (s *Store) ListLocalNoteContents() ([]string, error) {
	rows, err := s.db.Query(`SELECT content FROM note_local WHERE scope_id = 'local' AND content IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, 16)
	for rows.Next() {
		var content string
		if err := rows.Scan(&content); err != nil {
			return nil, err
		}
		out = append(out, content)
	}
	return out, rows.Err()
}

func NewUUID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("生成 UUID 失败: " + err.Error())
	}
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	return hex.EncodeToString(buf[0:4]) + "-" + hex.EncodeToString(buf[4:6]) + "-" +
		hex.EncodeToString(buf[6:8]) + "-" + hex.EncodeToString(buf[8:10]) + "-" +
		hex.EncodeToString(buf[10:16])
}

// ListFolders 返回本地文件夹镜像；排序与服务端一致（sort ASC, create_time DESC）。
func (s *Store) ListFolders(scopeID string) ([]FolderRow, error) {
	rows, err := s.db.Query(`
		SELECT id, parent_id, name, sort, create_time, updated_at FROM folder_local
		 WHERE scope_id = ? ORDER BY sort ASC, create_time DESC, name ASC
	`, scopeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]FolderRow, 0, 16)
	for rows.Next() {
		var folder FolderRow
		var parentID sql.NullString
		if err := rows.Scan(&folder.ID, &parentID, &folder.Name, &folder.Sort, &folder.CreateTime,
			&folder.UpdatedAt); err != nil {
			return nil, err
		}
		folder.ParentID = parentID.String
		out = append(out, folder)
	}
	return out, rows.Err()
}

// CountNotesByFolder 按 folder_id 聚合未删除的随手记数量。
//
// 返回的 map 用空字符串表示「未分类」；只统计 NOTE，POST 没有文件夹语义。
func (s *Store) CountNotesByFolder(scopeID string) (map[string]int, error) {
	rows, err := s.db.Query(`
		SELECT COALESCE(folder_id, ''), COUNT(*)
		  FROM note_local
		 WHERE scope_id = ? AND kind = 'NOTE' AND deleted = 0
		 GROUP BY COALESCE(folder_id, '')
	`, scopeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var folderID string
		var count int
		if err := rows.Scan(&folderID, &count); err != nil {
			return nil, err
		}
		counts[folderID] = count
	}
	return counts, rows.Err()
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func parseTags(raw string) []string {
	if raw == "" || raw == "[]" {
		return []string{}
	}
	// tags_json 由本端写入，格式固定为 JSON 字符串数组；解析失败按空处理，避免索引页崩溃。
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return []string{}
	}
	return tags
}
