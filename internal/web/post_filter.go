package web

import "xm/internal/database"

// Each EXISTS expands only the current candidate's quote chain. The outer
// timeline can seek its ordered index and stop after LIMIT matches instead of
// materializing the entire archive before every page. UNION terminates cycles.
// Search and media are independent: they may match different quoted posts.
const relatedPostSQL = `WITH RECURSIVE related(id) AS (
 SELECT p.id UNION SELECT q.quote_id FROM related r JOIN posts q ON q.id=r.id WHERE q.quote_id<>'') `

func postFilter(db *database.DB, query, kind string, mediaOnly bool) (string, []any) {
	where := ""
	args := []any{}
	for _, term := range searchTerms(query) {
		match, matchArgs := searchTermSQL(db, "q", term)
		where += " AND EXISTS (" + relatedPostSQL + `SELECT 1 FROM related r JOIN posts q ON q.id=r.id
 WHERE +q.hidden_at=0 AND ` + match + ")"
		args = append(args, matchArgs...)
	}
	// Keep media correlated to each related ID. A flattened join can make
	// SQLite build a temporary index over every asset of the requested kind.
	media := "EXISTS (" + relatedPostSQL + "SELECT 1 FROM related r WHERE EXISTS (SELECT 1 FROM media a WHERE a.post_id=r.id AND a.status<>'deleted'"
	if mediaOnly && kind != "photo" && kind != "video" && kind != "animated_gif" && kind != "media" {
		where += " AND " + media + "))"
	}
	switch kind {
	case "photo", "animated_gif":
		where += " AND " + media + " AND a.kind=?))"
		args = append(args, kind)
	case "video":
		where += " AND " + media + " AND a.kind IN ('video','animated_gif')))"
	case "media":
		where += " AND " + media + "))"
	case "text":
		where += " AND NOT " + media + "))"
	}
	return where, args
}

// MariaDB cannot reference an outer row from a recursive CTE's anchor.
// Start at matching posts/assets and follow reverse quote links instead; the
// final membership check can still correlate to the current timeline row.
func postFilterForDB(db *database.DB, query, kind string, mediaOnly bool) (string, []any) {
	if !db.MariaDB {
		return postFilter(db, query, kind, mediaOnly)
	}
	matches := func(seed string) string {
		return `EXISTS (WITH RECURSIVE matching(id) AS (` + seed + `
 UNION SELECT parent.id FROM matching r JOIN posts parent ON parent.quote_id=r.id)
 SELECT 1 FROM matching r WHERE r.id=p.id)`
	}
	where := ""
	args := []any{}
	for _, term := range searchTerms(query) {
		match, matchArgs := searchTermSQL(db, "s", term)
		where += " AND " + matches("SELECT s.id FROM posts s WHERE +s.hidden_at=0 AND "+match)
		args = append(args, matchArgs...)
	}
	seed := "SELECT post_id FROM media WHERE status<>'deleted'"
	if mediaOnly && kind != "photo" && kind != "video" && kind != "animated_gif" && kind != "media" {
		where += " AND " + matches(seed)
	}
	switch kind {
	case "photo", "animated_gif":
		where += " AND " + matches(seed+" AND kind=?")
		args = append(args, kind)
	case "video":
		where += " AND " + matches(seed+" AND kind IN ('video','animated_gif')")
	case "media":
		where += " AND " + matches(seed)
	case "text":
		where += " AND NOT " + matches(seed)
	}
	return where, args
}
