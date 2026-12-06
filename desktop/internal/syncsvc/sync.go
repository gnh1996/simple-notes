// Package syncsvc 拉取服务端索引（manifest）并写入本地。
//
// M0 只做索引同步：不拉正文（打开时由 notes.Open 按需拉取），也不推送本地修改。
package syncsvc

import (
	"errors"
	"net/url"
	"time"

	"cc.naihao/simplenotes/desktop/internal/api"
	"cc.naihao/simplenotes/desktop/internal/store"
)

// Service 通过 Wails binding 暴露同步能力。
type Service struct {
	db  *store.Store
	api *api.Service
}

// Result 是一次索引同步的统计。
type Result struct {
	Notes    int   `json:"notes"`
	Posts    int   `json:"posts"`
	Folders  int   `json:"folders"`
	SyncedAt int64 `json:"syncedAt"`
}

// New 创建同步服务。
func New(db *store.Store, apiService *api.Service) *Service {
	return &Service{db: db, api: apiService}
}

type syncItem struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	FolderID      string `json:"folderId"`
	Pinned        bool   `json:"pinned"`
	PublishStatus string `json:"publishStatus"`
	Version       int64  `json:"version"`
	UpdateTime    string `json:"updateTime"`
	Deleted       bool   `json:"deleted"`
}

type syncPage struct {
	Items      []syncItem `json:"items"`
	NextCursor string     `json:"nextCursor"`
	HasMore    bool       `json:"hasMore"`
}

type folderItem struct {
	ID         string `json:"id"`
	ParentID   string `json:"parentId"`
	Name       string `json:"name"`
	Sort       int    `json:"sort"`
	CreateTime string `json:"createTime"`
	UpdateTime string `json:"updateTime"`
}

// Refresh 拉取随手记 / 文章 / 文件夹索引，返回统计。
func (s *Service) Refresh() (*Result, error) {
	scope, ok, err := s.db.ActiveScope()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("请先登录")
	}

	notes, err := s.pull(scope.ScopeID, "notes")
	if err != nil {
		return nil, err
	}
	posts, err := s.pull(scope.ScopeID, "posts")
	if err != nil {
		return nil, err
	}

	var folders []folderItem
	if err := s.api.GetEndpoint("/desktop/note-folders", &folders); err != nil {
		return nil, err
	}
	rows := make([]store.FolderRow, 0, len(folders))
	for _, folder := range folders {
		rows = append(rows, store.FolderRow{
			ID:         folder.ID,
			ParentID:   folder.ParentID,
			Name:       folder.Name,
			Sort:       folder.Sort,
			CreateTime: parseTime(folder.CreateTime),
			UpdatedAt:  parseTime(folder.UpdateTime),
		})
	}
	if err := s.db.UpsertRemoteFolders(scope.ScopeID, rows); err != nil {
		return nil, err
	}

	return &Result{
		Notes:    notes,
		Posts:    posts,
		Folders:  len(rows),
		SyncedAt: time.Now().UnixMilli(),
	}, nil
}

func (s *Service) pull(scopeID, kind string) (int, error) {
	cursor := ""
	total := 0
	for page := 0; page < 200; page++ {
		path := "/desktop/" + kind + "/sync?limit=500"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var result syncPage
		if err := s.api.GetEndpoint(path, &result); err != nil {
			return total, err
		}

		rows := make([]store.RemoteNote, 0, len(result.Items))
		for _, item := range result.Items {
			rows = append(rows, store.RemoteNote{
				ID:            item.ID,
				Kind:          item.Kind,
				Title:         item.Title,
				FolderID:      item.FolderID,
				Pinned:        item.Pinned,
				PublishStatus: item.PublishStatus,
				Version:       item.Version,
				UpdatedAt:     parseTime(item.UpdateTime),
				Deleted:       item.Deleted,
			})
		}
		if err := s.db.ApplyRemoteNotes(scopeID, rows); err != nil {
			return total, err
		}
		total += len(rows)

		if !result.HasMore || result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	return total, nil
}

func parseTime(raw string) int64 {
	if raw == "" {
		return 0
	}
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed.UnixMilli()
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed.UnixMilli()
	}
	return 0
}
