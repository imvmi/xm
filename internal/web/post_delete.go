package web

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xm/internal/archive"
)

// mediaDeletionRetryInterval paces the background retry of media files that
// could not be removed when their post was deleted.
const mediaDeletionRetryInterval = 10 * time.Minute

// lockForMediaDeletion holds off storage and database migrations while media
// rows or files change; a migration moving the same files could otherwise
// leave a copied object behind. It returns nil when a migration is active.
func (a *App) lockForMediaDeletion() func() {
	m := a.migrations
	if m == nil {
		return func() {}
	}
	m.mu.Lock()
	if m.running || m.closing || a.maintenance.Load() {
		m.mu.Unlock()
		return nil
	}
	return m.mu.Unlock
}

// deletePost hides an archived post and removes its own media files. With
// ?replies=1 every archived reply below it, at any depth, is deleted too. The
// text stays in the database with hidden_at set, so it disappears from every
// list but later collection cannot bring it back. Files that cannot be removed
// now are retried in the background.
func (a *App) deletePost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validPostID(id) {
		problem(w, 400, "无效的推文 ID")
		return
	}
	withReplies := r.URL.Query().Get("replies") == "1"
	unlock := a.lockForMediaDeletion()
	if unlock == nil {
		problem(w, 409, "数据迁移进行中，请完成后再删除推文")
		return
	}
	ids, err := a.store.HidePostTree(r.Context(), id, withReplies)
	unlock()
	if errors.Is(err, archive.ErrPostNotFound) {
		problem(w, 404, "推文尚未归档")
		return
	}
	if err != nil {
		problem(w, 500, "删除推文失败，请重试")
		return
	}
	changed := make(map[string]bool, len(ids))
	for _, postID := range ids {
		changed[postID] = true
	}
	a.invalidateCollectionStats("", changed)
	removed, failed := 0, 0
	for _, postID := range ids {
		n, f, purgeErr := a.purgePostMedia(r.Context(), postID)
		removed, failed = removed+n, failed+f
		if purgeErr != nil {
			failed++
			break
		}
	}
	label := "推文已删除"
	if withReplies {
		label = "推文及 " + strconv.Itoa(len(ids)-1) + " 条回复已删除"
	}
	if failed > 0 {
		label += "，部分媒体文件暂时无法删除，稍后会自动重试"
	}
	respond(w, 200, map[string]any{"id": id, "deleted": true, "posts": len(ids), "media_removed": removed, "media_failed": failed, "message": label})
}

// purgePostMedia removes one hidden post's remaining media files and clears
// the remote media cache entries derived from them.
func (a *App) purgePostMedia(ctx context.Context, postID string) (removed, failed int, err error) {
	cfg := a.Config()
	items, failed, err := a.store.PurgeDeletedMedia(ctx, cfg, postID)
	for _, item := range items {
		if item.StorageID == "" || item.StorageID == "local" || item.ObjectKey == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(item.ObjectKey))
		_ = os.Remove(remoteMediaCachePath(cfg.DataDir, item.StorageID, item.ObjectKey, item.SHA256, ext, item.Bytes))
	}
	return len(items), failed, err
}

// retryMediaDeletions removes files left behind by earlier deletions, for
// example when remote storage was unreachable. It stops early while a
// migration runs and returns the number of files still pending.
func (a *App) retryMediaDeletions(ctx context.Context) (int, error) {
	ids, err := a.store.PendingMediaDeletionPosts(ctx, 200)
	if err != nil {
		return 0, err
	}
	for _, postID := range ids {
		if err = ctx.Err(); err != nil {
			return 0, err
		}
		unlock := a.lockForMediaDeletion()
		if unlock == nil {
			break
		}
		_, _, err = a.purgePostMedia(ctx, postID)
		unlock()
		if err != nil {
			return 0, err
		}
	}
	return a.store.PendingMediaDeletions(ctx)
}

func (a *App) runMediaDeletionRetry(ctx context.Context) {
	ticker := time.NewTicker(mediaDeletionRetryInterval)
	defer ticker.Stop()
	for {
		_, _ = a.retryMediaDeletions(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// mediaDeletions reports deleted media files still waiting for removal.
func (a *App) mediaDeletions(w http.ResponseWriter, r *http.Request) {
	n, err := a.store.PendingMediaDeletions(r.Context())
	if err != nil {
		problem(w, 500, "读取待删除媒体失败")
		return
	}
	respond(w, 200, map[string]int{"pending": n})
}

// retryMediaDeletionsNow runs one retry round immediately.
func (a *App) retryMediaDeletionsNow(w http.ResponseWriter, r *http.Request) {
	n, err := a.retryMediaDeletions(r.Context())
	if err != nil {
		problem(w, 500, "重试删除媒体文件失败")
		return
	}
	respond(w, 200, map[string]int{"pending": n})
}
