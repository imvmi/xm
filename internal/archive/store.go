package archive

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"xm/internal/database"

	_ "modernc.org/sqlite"
)

type Store struct {
	DB             *database.DB
	mediaStagingMu sync.Mutex
}

func OpenStore(dir string) (*Store, error) {
	return OpenStoreFile(dir, DefaultSQLiteFile)
}

func OpenStoreFile(dir, filename string) (*Store, error) {
	if err := (DatabaseConfig{Driver: "sqlite", SQLiteFile: filename}).Validate(); err != nil {
		return nil, err
	}
	if err := PrivateDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, filename)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	if err = os.Chmod(path, 0600); err != nil {
		return nil, err
	}
	dsn, err := sqliteDSN(path, false)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS x_cookies (id INTEGER PRIMARY KEY CHECK(id=1),auth_token TEXT NOT NULL,ct0 TEXT NOT NULL,updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS posts (
 id TEXT PRIMARY KEY, author_id TEXT NOT NULL, username TEXT NOT NULL, text TEXT NOT NULL,
 created_at TEXT NOT NULL, url TEXT NOT NULL, reply_to TEXT NOT NULL, quote_id TEXT NOT NULL,
 repost_id TEXT NOT NULL, raw_json TEXT NOT NULL, first_seen TEXT NOT NULL, last_seen TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS post_bookmarks (
 post_id TEXT PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
 created_at INTEGER NOT NULL CHECK(created_at>0)
);
CREATE INDEX IF NOT EXISTS post_bookmarks_recent ON post_bookmarks(created_at,post_id);
CREATE TABLE IF NOT EXISTS post_excerpts (
 post_id TEXT PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
 created_at INTEGER NOT NULL CHECK(created_at>0)
);
CREATE INDEX IF NOT EXISTS post_excerpts_recent ON post_excerpts(created_at,post_id);
CREATE TABLE IF NOT EXISTS target_posts (
 target TEXT NOT NULL, post_id TEXT NOT NULL REFERENCES posts(id), PRIMARY KEY(target,post_id)
);
CREATE TABLE IF NOT EXISTS target_identities (target TEXT PRIMARY KEY,user_id TEXT NOT NULL,current_username TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS profiles (
 id TEXT PRIMARY KEY, username TEXT NOT NULL, protected INTEGER NOT NULL, checked_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS media (
 post_id TEXT NOT NULL REFERENCES posts(id), media_id TEXT NOT NULL, kind TEXT NOT NULL,
 source_url TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'pending', local_path TEXT NOT NULL DEFAULT '',
 bytes INTEGER NOT NULL DEFAULT 0, sha256 TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0,
 next_attempt INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL,
 storage_id TEXT NOT NULL DEFAULT 'local', object_key TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(post_id,media_id)
);
CREATE INDEX IF NOT EXISTS media_status ON media(status,next_attempt);
CREATE TABLE IF NOT EXISTS runs (
 id INTEGER PRIMARY KEY, target TEXT NOT NULL, started_at TEXT NOT NULL, finished_at TEXT,
 status TEXT NOT NULL, posts_seen INTEGER NOT NULL DEFAULT 0, message TEXT NOT NULL DEFAULT '', job_id INTEGER NOT NULL DEFAULT 0
);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	d := &database.DB{DB: db, Dialect: "sqlite"}
	if err = migrateSettings(d); err != nil {
		db.Close()
		return nil, err
	}
	if err = ensureRunJobColumn(d); err != nil {
		db.Close()
		return nil, err
	}
	if err = ensureArchiveIndexes(d); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{DB: d}
	if err = s.openSQLiteReaders(path); err != nil {
		d.Close()
		return nil, err
	}
	return s, nil
}

func now() string             { return time.Now().UTC().Format(time.RFC3339Nano) }
func (s *Store) Close() error { return s.DB.Close() }
func (s *Store) StartRun(target string) (int64, error) {
	return s.StartJobRun(target, 0)
}
func (s *Store) StartJobRun(target string, jobID int64) (int64, error) {
	r, err := s.DB.Exec("INSERT INTO runs(target,started_at,status,job_id) VALUES(?,?,'running',?)", target, now(), jobID)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}
func (s *Store) EndRun(id int64, status string, count int, message string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = EndRunTx(tx, id, status, count, message); err != nil {
		return err
	}
	return tx.Commit()
}

// EndRunTx allows the scheduler to commit the run result and checkpoint together.
func EndRunTx(tx *database.Tx, id int64, status string, count int, message string) error {
	if _, err := tx.Exec("UPDATE runs SET finished_at=?,status=?,posts_seen=?,message=? WHERE id=?", now(), status, count, message, id); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM runs WHERE status<>'running' AND id < (SELECT COALESCE(MIN(id),0) FROM (SELECT id FROM runs ORDER BY id DESC LIMIT 1000) recent)")
	if err == nil {
		_, err = tx.Exec("DELETE FROM run_metrics WHERE run_id NOT IN (SELECT id FROM runs)")
	}
	return err
}
func (s *Store) SaveProfile(p Profile) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(database.Upsert(tx.Dialect, `INSERT INTO profiles VALUES(?,?,?,?)`, []string{"id"}, []string{"username", "protected", "checked_at"}), p.ID, p.Username, p.Protected, now()); err != nil {
		return err
	}
	if err = saveAvatarSource(tx, p); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) SavePosts(target string, posts []Post) error {
	return s.SaveCollectionPage(target, 0, Page{Posts: posts})
}

// Commit the entire page, its next cursor and its run counters together. A
// failed save can only replay the current page; it cannot skip unsaved posts.
func (s *Store) SaveCollectionPage(target string, runID int64, page Page) error {
	posts := page.Posts
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type storedPost struct{ authorID, username, text, createdAt, postURL, replyTo, quoteID, repostID, raw, replyAuthor string }
	existing := map[string]storedPost{}
	ids := []string{}
	indexed := map[string]bool{}
	var index func(Post, int)
	index = func(p Post, depth int) {
		if p.ID == "" || indexed[p.ID] || depth > MaxQuoteDepth {
			return
		}
		indexed[p.ID] = true
		ids = append(ids, p.ID)
		if p.Quote != nil {
			index(*p.Quote, depth+1)
		}
	}
	for _, p := range posts {
		index(p, 0)
	}
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		args := make([]any, end-start)
		for i, id := range ids[start:end] {
			args[i] = id
		}
		rows, queryErr := tx.Query(`SELECT id,author_id,username,text,created_at,url,reply_to,quote_id,repost_id,raw_json,COALESCE(reply_to_author_id,'') FROM posts WHERE id IN (`+strings.TrimRight(strings.Repeat("?,", len(args)), ",")+`)`, args...)
		if queryErr != nil {
			return queryErr
		}
		for rows.Next() {
			var id string
			var old storedPost
			if queryErr = rows.Scan(&id, &old.authorID, &old.username, &old.text, &old.createdAt, &old.postURL, &old.replyTo, &old.quoteID, &old.repostID, &old.raw, &old.replyAuthor); queryErr != nil {
				break
			}
			existing[id] = old
		}
		if queryErr == nil {
			queryErr = rows.Err()
		}
		rows.Close()
		if queryErr != nil {
			return queryErr
		}
	}
	seen := map[string]bool{}
	var save func(Post, int) error
	save = func(p Post, depth int) error {
		if seen[p.ID] || depth > MaxQuoteDepth {
			return nil
		}
		seen[p.ID] = true
		if p.Quote != nil && p.Quote.ID != p.ID {
			p.QuoteID = p.Quote.ID
		}
		t := now()
		raw := string(p.Raw)
		old, exists := existing[p.ID]
		if p.ReplyTo != "" && p.ReplyToAuthorID == "" {
			p.ReplyToAuthorID = ReplyAuthorID(p.Raw)
		}
		if p.ReplyTo != "" && p.ReplyToAuthorID == "" && old.replyTo == p.ReplyTo {
			p.ReplyToAuthorID = old.replyAuthor
		}
		if p.ReplyTo == "" {
			p.ReplyToAuthorID = ""
		}
		unchanged := exists && old.authorID == p.AuthorID && old.username == p.Username && old.text == p.Text && old.createdAt == p.CreatedAt && old.postURL == p.URL && old.replyTo == p.ReplyTo && old.quoteID == p.QuoteID && old.repostID == p.RepostID && old.raw == raw && old.replyAuthor == p.ReplyToAuthorID
		if unchanged {
			// Preserve last_seen semantics without rewriting the large raw payload or
			// touching already indexed media rows.
			_, err = tx.Exec("UPDATE posts SET last_seen=? WHERE id=?", t, p.ID)
		} else {
			_, err = tx.Exec(database.Upsert(s.DB.Dialect, `INSERT INTO posts(id,author_id,username,text,created_at,url,reply_to,quote_id,repost_id,raw_json,first_seen,last_seen,reply_to_author_id) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, []string{"id"}, []string{"author_id", "username", "text", "created_at", "url", "reply_to", "quote_id", "repost_id", "raw_json", "last_seen", "reply_to_author_id"}), p.ID, p.AuthorID, p.Username, p.Text, p.CreatedAt, p.URL, p.ReplyTo, p.QuoteID, p.RepostID, raw, t, t, p.ReplyToAuthorID)
		}
		if err != nil {
			return err
		}
		if !unchanged {
			for _, a := range p.Assets {
				result, updateErr := tx.Exec(`UPDATE media SET local_path=CASE WHEN status NOT IN ('done','deleted') AND source_url<>? THEN '' ELSE local_path END,bytes=CASE WHEN status NOT IN ('done','deleted') AND source_url<>? THEN 0 ELSE bytes END,sha256=CASE WHEN status NOT IN ('done','deleted') AND source_url<>? THEN '' ELSE sha256 END,updated_at=CASE WHEN source_url<>? OR kind<>? THEN ? ELSE updated_at END,kind=?,status=CASE WHEN status NOT IN ('ignored','deleted') AND source_url<>? THEN 'pending' ELSE status END,attempts=CASE WHEN status NOT IN ('ignored','deleted') AND source_url<>? THEN 0 ELSE attempts END,next_attempt=CASE WHEN status NOT IN ('ignored','deleted') AND source_url<>? THEN 0 ELSE next_attempt END,last_error=CASE WHEN status NOT IN ('ignored','deleted') AND source_url<>? THEN '' ELSE last_error END,source_url=? WHERE post_id=? AND media_id=?`, a.URL, a.URL, a.URL, a.URL, a.Kind, t, a.Kind, a.URL, a.URL, a.URL, a.URL, a.URL, p.ID, a.ID)
				if updateErr != nil {
					return updateErr
				}
				changed, updateErr := result.RowsAffected()
				if updateErr != nil {
					return updateErr
				}
				if changed == 0 {
					_, err = tx.InsertIgnore("INSERT INTO media(post_id,media_id,kind,source_url,updated_at) VALUES(?,?,?,?,?)", "post_id", p.ID, a.ID, a.Kind, a.URL, t)
				}
				if err != nil {
					return err
				}
			}
		}
		if p.Quote != nil {
			return save(*p.Quote, depth+1)
		}
		return nil
	}
	added := 0
	if target != "" && len(posts) > 0 {
		// The directory is committed with the first archive page, including CLI
		// writes. Empty monitors remain represented by the monitors table.
		if _, err := tx.InsertIgnore("INSERT INTO archive_accounts(target) VALUES(?)", "target", target); err != nil {
			return err
		}
	}
	for _, p := range posts {
		if err := save(p, 0); err != nil {
			return err
		}
		if target != "" {
			r, err := tx.InsertIgnore("INSERT INTO target_posts VALUES(?,?)", "target", target, p.ID)
			if err != nil {
				return err
			}
			n, err := r.RowsAffected()
			if err != nil {
				return err
			}
			added += int(n)
			if n > 0 {
				// Commit notification work with the archive page. A crash before
				// outbox creation must not lose a newly archived post.
				if _, err = tx.InsertIgnore("INSERT INTO notification_pending(target,post_id) VALUES(?,?)", "target", target, p.ID); err != nil {
					return err
				}
			}
		}
	}
	if page.Progress != nil {
		if !userIDPattern.MatchString(page.Progress.UserID) {
			return errors.New("无效的分页断点身份")
		}
		progress := *page.Progress
		progress.SavedAt = time.Now().Unix()
		raw, err := json.Marshal(&progress)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(database.Upsert(tx.Dialect, "INSERT INTO collection_progress(target,state) VALUES(?,?)", []string{"target"}, []string{"state"}), target, string(raw)); err != nil {
			return err
		}
	}
	if runID > 0 {
		if _, err = tx.Exec("UPDATE run_metrics SET new_posts=new_posts+?,posts_read=posts_read+? WHERE run_id=?", added, len(posts), runID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type MediaJob struct {
	AuthorID, Username, Directory        string
	PostID, ID, Kind, URL, Path, Status  string
	StorageID, ObjectKey                 string
	Bytes                                int64
	SHA256                               string
	UpdatedAt                            string
	Attempts                             int
	NextAttempt                          int64
	RetryInitialSeconds, RetryMaxSeconds int
}

const targetMediaFilter = ` AND post_id IN (WITH RECURSIVE wanted(id) AS (
 SELECT post_id FROM target_posts WHERE target=?
 UNION SELECT p.quote_id FROM posts p JOIN wanted w ON p.id=w.id WHERE p.quote_id<>''
 ) SELECT id FROM wanted)`

// OutstandingMedia includes deferred retries and permanent failures, including
// quoted media, but excludes media explicitly ignored by the administrator. An empty runnable download queue does not imply a full archive.
func (s *Store) OutstandingMedia(target string) (int, error) {
	query := "SELECT COUNT(*) FROM media WHERE status NOT IN ('done','ignored','deleted')"
	var args []any
	if target != "" {
		query += targetMediaFilter
		args = append(args, target)
	}
	var count int
	err := s.DB.QueryRow(query, args...).Scan(&count)
	return count, err
}

type MediaIssue struct {
	PostID, Kind, Status, Error string
	NextAttempt                 int64
}

// OutstandingMediaExample uses the same account and quote scope as the count.
// Prefer failures that require intervention over media still awaiting download.
func (s *Store) OutstandingMediaExample(target string) (*MediaIssue, error) {
	query := "SELECT post_id,kind,status,last_error,next_attempt FROM media WHERE status NOT IN ('done','ignored','deleted')"
	var args []any
	if target != "" {
		query += targetMediaFilter
		args = append(args, target)
	}
	query += " ORDER BY CASE status WHEN 'permanent' THEN 0 WHEN 'failed' THEN 1 ELSE 2 END,post_id,media_id LIMIT 1"
	var issue MediaIssue
	err := s.DB.QueryRow(query, args...).Scan(&issue.PostID, &issue.Kind, &issue.Status, &issue.Error, &issue.NextAttempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &issue, err
}

// TargetMediaCounts includes quoted assets and deferred or permanently failed media.
func (s *Store) TargetMediaCounts(target string) (done, total int, err error) {
	err = s.DB.QueryRow("SELECT COALESCE(SUM(CASE WHEN status='done' THEN 1 ELSE 0 END),0),COUNT(*) FROM media WHERE status<>'deleted'"+targetMediaFilter, target).Scan(&done, &total)
	return
}

const mediaJobColumns = `SELECT post_id,media_id,kind,source_url,local_path,status,bytes,sha256,storage_id,object_key,posts.author_id,posts.username,attempts,next_attempt,media.updated_at FROM media JOIN posts ON posts.id=media.post_id WHERE status NOT IN ('ignored','deleted')`

func (s *Store) MediaJobs(target string, includeDone bool) ([]MediaJob, error) {
	query := mediaJobColumns
	var args []any
	if !includeDone {
		query += " AND (status='pending' OR (status='failed' AND next_attempt<=?))"
		args = append(args, time.Now().Unix())
	}
	if target != "" {
		query += targetMediaFilter
		args = append(args, target)
	}
	return s.queryMediaJobs(query+" ORDER BY post_id,media_id", args...)
}

// PostMediaJobs lists undownloaded media of the given posts. Unlike scheduled
// runs it does not wait for a failed item's backoff: the administrator asked
// for these posts now.
func (s *Store) PostMediaJobs(postIDs []string) ([]MediaJob, error) {
	if len(postIDs) == 0 {
		return nil, nil
	}
	args := make([]any, len(postIDs))
	for i, id := range postIDs {
		args[i] = id
	}
	query := mediaJobColumns + " AND status IN ('pending','failed') AND post_id IN (" + strings.TrimRight(strings.Repeat("?,", len(args)), ",") + ") ORDER BY post_id,media_id"
	return s.queryMediaJobs(query, args...)
}

func (s *Store) queryMediaJobs(query string, args ...any) ([]MediaJob, error) {
	r, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var jobs []MediaJob
	for r.Next() {
		var j MediaJob
		if err = r.Scan(&j.PostID, &j.ID, &j.Kind, &j.URL, &j.Path, &j.Status, &j.Bytes, &j.SHA256, &j.StorageID, &j.ObjectKey, &j.AuthorID, &j.Username, &j.Attempts, &j.NextAttempt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, r.Err()
}

var ErrMediaChanged = errors.New("媒体状态或链接已更新，忽略旧下载结果")

// StageMedia commits a complete local download without counting an attempt or
// changing retry timing. A pending row is not exposed as a finished archive.
func (s *Store) StageMedia(j *MediaJob, path string, size int64, hash string) error {
	stamp := now()
	result, err := s.DB.Exec(`UPDATE media SET local_path=?,bytes=?,sha256=?,status='pending',updated_at=? WHERE post_id=? AND media_id=? AND source_url=? AND status=? AND attempts=? AND next_attempt=? AND updated_at=? AND status NOT IN ('ignored','deleted')`, path, size, hash, stamp, j.PostID, j.ID, j.URL, j.Status, j.Attempts, j.NextAttempt, j.UpdatedAt)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrMediaChanged
	}
	j.Path, j.Bytes, j.SHA256, j.Status, j.UpdatedAt = path, size, hash, "pending", stamp
	return nil
}

// MediaJobCurrent avoids starting obsolete jobs from an earlier queue snapshot.
func (s *Store) MediaJobCurrent(j MediaJob) (bool, error) {
	var count int
	err := s.DB.QueryRow("SELECT COUNT(*) FROM media WHERE post_id=? AND media_id=? AND source_url=? AND status=? AND attempts=? AND next_attempt=? AND updated_at=?", j.PostID, j.ID, j.URL, j.Status, j.Attempts, j.NextAttempt, j.UpdatedAt).Scan(&count)
	return count == 1, err
}

func (s *Store) MediaResult(j MediaJob, path string, size int64, hash string, downloadErr error) error {
	if j.StorageID == "" {
		j.StorageID = "local"
	}
	status, message := "done", ""
	nextAttempt := int64(0)
	if downloadErr != nil {
		status = "failed"
		message = downloadErr.Error()
		if IsPermanentMediaError(downloadErr) {
			status = "permanent"
		} else {
			initial, maximum := time.Duration(j.RetryInitialSeconds)*time.Second, time.Duration(j.RetryMaxSeconds)*time.Second
			if initial <= 0 {
				initial = 5 * time.Minute
			}
			if maximum < initial {
				maximum = max(initial, 24*time.Hour)
			}
			delay := initial * time.Duration(1<<min(j.Attempts, 8))
			nextAttempt = time.Now().Add(min(delay, maximum)).Unix()
		}
	}
	query := `UPDATE media SET status=?,local_path=?,bytes=?,sha256=?,storage_id=?,object_key=?,attempts=attempts+1,next_attempt=?,last_error=?,updated_at=? WHERE post_id=? AND media_id=? AND status NOT IN ('ignored','deleted')`
	args := []any{status, path, size, hash, j.StorageID, j.ObjectKey, nextAttempt, message, now(), j.PostID, j.ID}
	// Queue snapshots carry a revision timestamp. Compare all scheduling fields as
	// well, so explicit retry/ignore operations cannot be undone by an old request.
	if j.UpdatedAt != "" {
		query += " AND source_url=? AND status=? AND attempts=? AND next_attempt=? AND updated_at=?"
		args = append(args, j.URL, j.Status, j.Attempts, j.NextAttempt, j.UpdatedAt)
	}
	result, err := s.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrMediaChanged
	}
	return err
}

func (s *Store) Status() (map[string]any, error) {
	result := map[string]any{}
	for _, table := range []string{"posts", "profiles", "media"} {
		var n int
		if err := s.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			return nil, err
		}
		result[table] = n
	}
	r, err := s.DB.Query("SELECT status,COUNT(*) FROM media GROUP BY status")
	if err != nil {
		return nil, err
	}
	m := map[string]int{}
	for r.Next() {
		var status string
		var n int
		if err = r.Scan(&status, &n); err != nil {
			r.Close()
			return nil, err
		}
		m[status] = n
	}
	err = r.Err()
	r.Close()
	if err != nil {
		return nil, err
	}
	result["media_status"] = m
	r, err = s.DB.Query("SELECT id,target,status,posts_seen,message FROM runs ORDER BY id DESC LIMIT 10")
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var runs []map[string]any
	for r.Next() {
		var id, count int
		var target, status, message string
		if err = r.Scan(&id, &target, &status, &count, &message); err != nil {
			return nil, err
		}
		runs = append(runs, map[string]any{"id": id, "target": target, "status": status, "posts_seen": count, "message": message})
	}
	result["recent_runs"] = runs
	return result, r.Err()
}

func (s *Store) Export(target string, limit int) ([]map[string]any, error) {
	q := `SELECT id,username,text,created_at,url FROM posts`
	var args []any
	if target != "" {
		q += ` WHERE id IN (SELECT post_id FROM target_posts WHERE target=?)`
		args = append(args, target)
	}
	q += ` ORDER BY length(id) DESC,id DESC LIMIT ?`
	args = append(args, limit)
	r, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	posts := []map[string]any{}
	for r.Next() {
		var id, user, text, date, url string
		if err = r.Scan(&id, &user, &text, &date, &url); err != nil {
			return nil, err
		}
		posts = append(posts, map[string]any{"id": id, "username": user, "text": text, "created_at": date, "url": url})
	}
	return posts, r.Err()
}

func JSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("JSON 编码失败: %v", err)
	}
	return string(b)
}
