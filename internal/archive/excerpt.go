package archive

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"xm/internal/database"
)

// ErrPostHidden reports a post the administrator deleted. Adding it to the
// excerpts would not show it again, so the request is refused instead.
var ErrPostHidden = errors.New("该推文已被删除，无法加入摘录")

// SaveExcerpt archives one hand-picked post without attaching it to any
// account: it is stored like a quoted post (posts and media only, no
// target_posts row), so account lists, account statistics, notifications and
// collection progress are unaffected. The excerpt mark is kept separately and
// survives later collection of the same post by a monitored account.
func (s *Store) SaveExcerpt(ctx context.Context, p Post) (int64, error) {
	if p.ID == "" {
		return 0, errors.New("推文数据不完整")
	}
	var hidden int64
	err := s.DB.QueryRowContext(ctx, "SELECT hidden_at FROM posts WHERE id=?", p.ID).Scan(&hidden)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if hidden > 0 {
		return 0, ErrPostHidden
	}
	if err = s.SavePosts("", []Post{p}); err != nil {
		return 0, err
	}
	at, _, err := s.SetExcerpt(ctx, p.ID, true)
	return at, err
}

// SetExcerpt marks or unmarks an archived post. Marking is idempotent and keeps
// the original time, so repeating it does not reorder the excerpt list.
func (s *Store) SetExcerpt(ctx context.Context, id string, excerpted bool) (int64, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	var hidden int64
	err = tx.QueryRowContext(ctx, "SELECT hidden_at FROM posts WHERE id=?", id).Scan(&hidden)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, ErrPostNotFound
	}
	if err != nil {
		return 0, false, err
	}
	if excerpted {
		if hidden > 0 {
			return 0, false, ErrPostHidden
		}
		_, err = tx.ExecContext(ctx, database.Ignore(s.DB.Dialect, "INSERT INTO post_excerpts(post_id,created_at) VALUES(?,?)", "post_id"), id, time.Now().UnixMicro())
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM post_excerpts WHERE post_id=?", id)
	}
	if err != nil {
		return 0, false, err
	}
	var at int64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT created_at FROM post_excerpts WHERE post_id=?),0)", id).Scan(&at); err != nil {
		return 0, false, err
	}
	return at, at > 0, tx.Commit()
}

// PostTreeIDs lists a post and the quotes saved with it.
func PostTreeIDs(p Post) []string {
	ids := []string{}
	seen := map[string]bool{}
	for depth, current := 0, &p; current != nil && depth <= MaxQuoteDepth; depth, current = depth+1, current.Quote {
		if current.ID == "" || seen[current.ID] {
			break
		}
		seen[current.ID] = true
		ids = append(ids, current.ID)
	}
	return ids
}
