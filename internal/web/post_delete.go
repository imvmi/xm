package web

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"xm/internal/archive"
)

// deletePost hides an archived post and removes its own media files. The
// text stays in the database with hidden_at set, so it disappears from every
// list but later collection cannot bring it back. Repeating the request
// retries any media file that could not be removed the first time.
func (a *App) deletePost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validPostID(id) {
		problem(w, 400, "无效的推文 ID")
		return
	}
	// A storage migration moves media files; marking the rows deleted while it
	// runs could leave a copied object behind. Hold the lock only for the mark.
	m := a.migrations
	if m == nil {
		m = &migrationManager{}
	}
	m.mu.Lock()
	if m.running || m.closing || a.maintenance.Load() {
		m.mu.Unlock()
		problem(w, 409, "数据迁移进行中，请完成后再删除推文")
		return
	}
	_, err := a.store.HidePost(r.Context(), id)
	m.mu.Unlock()
	if errors.Is(err, archive.ErrPostNotFound) {
		problem(w, 404, "推文尚未归档")
		return
	}
	if err != nil {
		problem(w, 500, "删除推文失败，请重试")
		return
	}
	a.invalidateCollectionStats("", map[string]bool{id: true})
	cfg := a.Config()
	removed, failed, err := a.store.PurgeDeletedMedia(r.Context(), cfg, id)
	for _, item := range removed {
		if item.StorageID == "" || item.StorageID == "local" || item.ObjectKey == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(item.ObjectKey))
		_ = os.Remove(remoteMediaCachePath(cfg.DataDir, item.StorageID, item.ObjectKey, item.SHA256, ext, item.Bytes))
	}
	result := map[string]any{"id": id, "deleted": true, "media_removed": len(removed), "media_failed": failed}
	switch {
	case err != nil:
		result["message"] = "推文已删除，但媒体文件清理中断；再次删除可重试"
	case failed > 0:
		result["message"] = "推文已删除，有媒体文件暂时无法删除；再次删除可重试"
	default:
		result["message"] = "推文已删除"
	}
	respond(w, 200, result)
}
