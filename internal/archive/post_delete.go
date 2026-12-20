package archive

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrPostNotFound is returned when the post was never archived.
var ErrPostNotFound = errors.New("推文尚未归档")

// HidePost hides an archived post and marks all of its own media as deleted
// in one transaction. The posts row is kept: later collection upserts leave
// hidden_at untouched, and media in the deleted state are never downloaded
// again. Quoted posts are separate rows and are not affected. Calling it for a
// post that is already hidden keeps the original hidden time.
func (s *Store) HidePost(ctx context.Context, id string) (hiddenAt int64, err error) {
	if _, err = s.HidePostTree(ctx, id, false); err != nil {
		return 0, err
	}
	err = s.DB.QueryRowContext(ctx, "SELECT hidden_at FROM posts WHERE id=?", id).Scan(&hiddenAt)
	return hiddenAt, err
}

// HidePostTree hides a post and, with replies set, every archived reply below
// it at any depth (all authors). It returns the IDs it covered, including
// posts that were already hidden, so their remaining media can be purged.
func (s *Store) HidePostTree(ctx context.Context, id string, replies bool) ([]string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM posts WHERE id=?", id).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPostNotFound
	} else if err != nil {
		return nil, err
	}
	ids := []string{id}
	if replies {
		// UNION deduplicates and terminates even if reply links form a cycle.
		rows, err := tx.QueryContext(ctx, `WITH RECURSIVE reply_tree(id) AS (
 SELECT id FROM posts WHERE id=?
 UNION SELECT child.id FROM posts child JOIN reply_tree parent ON child.reply_to=parent.id
) SELECT id FROM reply_tree WHERE id<>?`, id, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var child string
			if err = rows.Scan(&child); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, child)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	at, stamp := time.Now().UnixMicro(), now()
	for _, postID := range ids {
		if _, err = tx.ExecContext(ctx, "UPDATE posts SET hidden_at=? WHERE id=? AND hidden_at=0", at, postID); err != nil {
			return nil, err
		}
		// Changing status and updated_at also invalidates queued download
		// snapshots, so an in-flight download cannot later mark it as done.
		if _, err = tx.ExecContext(ctx, "UPDATE media SET status='deleted',next_attempt=0,last_error='',updated_at=? WHERE post_id=? AND status<>'deleted'", stamp, postID); err != nil {
			return nil, err
		}
	}
	return ids, tx.Commit()
}

// PendingMediaDeletionPosts lists hidden posts that still own stored files,
// for example after a remote storage was unreachable during deletion.
func (s *Store) PendingMediaDeletionPosts(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT post_id FROM media WHERE status='deleted' AND (local_path<>'' OR object_key<>'')
 UNION SELECT DISTINCT c.post_id FROM media_local_copies c JOIN media m ON m.post_id=c.post_id AND m.media_id=c.media_id WHERE m.status='deleted'
 ORDER BY post_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PendingMediaDeletions counts stored files of deleted media not yet removed.
func (s *Store) PendingMediaDeletions(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM media WHERE status='deleted' AND (local_path<>'' OR object_key<>''))
 + (SELECT COUNT(*) FROM media_local_copies c JOIN media m ON m.post_id=c.post_id AND m.media_id=c.media_id WHERE m.status='deleted')`).Scan(&n)
	return n, err
}

// DeletedMediaFile identifies a stored file that still belongs to a deleted
// media row. Callers may use it to clear derived caches after removal.
type DeletedMediaFile struct {
	PostID, MediaID, StorageID, LocalPath, ObjectKey, SHA256 string
	Bytes                                                    int64
}

// PurgeDeletedMedia removes the stored files of a hidden post's deleted media:
// local files, remote objects and local copies kept after a storage migration.
// Each media row is cleared only after its file is gone, so a failure keeps the
// reference and a later call retries it. Missing files count as removed.
func (s *Store) PurgeDeletedMedia(ctx context.Context, cfg Config, postID string) (removed []DeletedMediaFile, failed int, err error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT media_id,storage_id,local_path,object_key,sha256,bytes FROM media WHERE post_id=? AND status='deleted' AND (local_path<>'' OR object_key<>'') ORDER BY media_id", postID)
	if err != nil {
		return nil, 0, err
	}
	var items []DeletedMediaFile
	for rows.Next() {
		item := DeletedMediaFile{PostID: postID}
		if err = rows.Scan(&item.MediaID, &item.StorageID, &item.LocalPath, &item.ObjectKey, &item.SHA256, &item.Bytes); err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	remotes := map[string]*Remote{}
	defer func() {
		for _, r := range remotes {
			r.Close()
		}
	}()
	for _, item := range items {
		if err = ctx.Err(); err != nil {
			return removed, failed, err
		}
		if deleteErr := s.deleteMediaFile(ctx, cfg, remotes, item); deleteErr != nil {
			failed++
			_, _ = s.DB.ExecContext(ctx, "UPDATE media SET last_error=? WHERE post_id=? AND media_id=? AND status='deleted'", "删除媒体文件失败："+deleteErr.Error(), postID, item.MediaID)
			continue
		}
		// Compare the reference so a concurrent change is never cleared blindly.
		if _, err = s.DB.ExecContext(ctx, "UPDATE media SET storage_id='local',local_path='',object_key='',bytes=0,sha256='',last_error='',updated_at=? WHERE post_id=? AND media_id=? AND status='deleted' AND storage_id=? AND local_path=? AND object_key=?", now(), postID, item.MediaID, item.StorageID, item.LocalPath, item.ObjectKey); err != nil {
			return removed, failed, err
		}
		removed = append(removed, item)
	}
	_, copyFailed, err := s.purgeLocalCopies(ctx, cfg, postID)
	return removed, failed + copyFailed, err
}

func (s *Store) deleteMediaFile(ctx context.Context, cfg Config, remotes map[string]*Remote, item DeletedMediaFile) error {
	if item.LocalPath != "" {
		if err := s.removeLocalMedia(cfg, item.LocalPath); err != nil {
			return err
		}
	}
	if item.ObjectKey == "" || item.StorageID == "" || item.StorageID == "local" {
		return nil
	}
	remote := remotes[item.StorageID]
	if remote == nil {
		var err error
		if remote, err = NewRemote(cfg, item.StorageID); err != nil {
			return errors.New("存储连接不可用")
		}
		remotes[item.StorageID] = remote
	}
	if err := remote.Delete(ctx, item.ObjectKey); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// removeLocalMedia deletes one file under data_dir/media unless another media
// row (for example a not yet purged row of another post) still references it.
func (s *Store) removeLocalMedia(cfg Config, localPath string) error {
	if !safeObjectKey(localPath) || !strings.HasPrefix(localPath, "media/") {
		return errors.New("本地媒体路径无效")
	}
	var refs int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM media WHERE local_path=? AND status<>'deleted'", localPath).Scan(&refs); err != nil {
		return err
	}
	if refs > 0 {
		return nil
	}
	mediaRoot := filepath.Join(cfg.DataDir, "media")
	if info, err := os.Lstat(mediaRoot); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil || !info.IsDir() {
		return errors.New("本地媒体根目录无效")
	}
	root, err := os.OpenRoot(mediaRoot)
	if err != nil {
		return errors.New("无法打开本地媒体目录")
	}
	defer root.Close()
	name := strings.TrimPrefix(localPath, "media/")
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("本地媒体不是普通文件")
	}
	if err = root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法删除本地媒体文件")
	}
	return nil
}

// Local copies are kept after a local to remote storage migration. They
// belong to the same media and must not survive the post's deletion.
func (s *Store) purgeLocalCopies(ctx context.Context, cfg Config, postID string) (removed, failed int, err error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT copy_id,local_path FROM media_local_copies WHERE post_id=? AND EXISTS (SELECT 1 FROM media m WHERE m.post_id=media_local_copies.post_id AND m.media_id=media_local_copies.media_id AND m.status='deleted')", postID)
	if err != nil {
		return 0, 0, err
	}
	type localCopy struct{ id, path string }
	var copies []localCopy
	for rows.Next() {
		var c localCopy
		if err = rows.Scan(&c.id, &c.path); err != nil {
			rows.Close()
			return 0, 0, err
		}
		copies = append(copies, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, 0, err
	}
	for _, c := range copies {
		if err = s.removeLocalMedia(cfg, c.path); err != nil {
			failed++
			err = nil
			continue
		}
		if _, err = s.DB.ExecContext(ctx, "DELETE FROM media_local_copies WHERE copy_id=?", c.id); err != nil {
			return removed, failed, err
		}
		removed++
	}
	return removed, failed, nil
}
