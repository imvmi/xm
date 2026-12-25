package web

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"xm/internal/database"
)

const maxSearchTerms = 10

// searchTerms splits a query at whitespace. Quotes keep a phrase together. A
// post must match every term, in any order and in any of its quoted posts.
func searchTerms(query string) []string {
	terms, seen := []string{}, map[string]bool{}
	add := func(term string) {
		term = strings.TrimSpace(term)
		if key := strings.ToLower(term); term != "" && !seen[key] {
			seen[key] = true
			terms = append(terms, term)
		}
	}
	isQuote := func(r rune) bool { return r == '"' || r == '“' || r == '”' }
	runes := []rune(query)
	for i := 0; i < len(runes); {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		if isQuote(runes[i]) {
			end := i + 1
			for end < len(runes) && !isQuote(runes[end]) {
				end++
			}
			if end < len(runes) {
				add(string(runes[i+1 : end]))
				i = end + 1
				continue
			}
		}
		// An unclosed quote is an ordinary character.
		end := i + 1
		for end < len(runes) && !unicode.IsSpace(runes[end]) {
			end++
		}
		add(string(runes[i:end]))
		i = end
	}
	return terms
}

func validateSearch(query string) error {
	if len(query) > 500 {
		return errors.New("搜索内容过长")
	}
	if len(searchTerms(query)) > maxSearchTerms {
		return errors.New("最多同时搜索 10 个关键词")
	}
	return nil
}

// jsonText reads one value of a saved response, or NULL when it is not JSON.
func jsonText(db *database.DB, column, path string) string {
	value := "json_extract(" + column + ",'" + path + "')"
	if db.Dialect == "mysql" {
		value = "JSON_UNQUOTE(" + value + ")"
	}
	return "CASE WHEN json_valid(" + column + ") THEN " + value + " END"
}

// searchTermSQL matches a post's text or author. The response itself is only
// opened for reposts, whose original author is stored nowhere else, and for
// posts with short links when the term looks like an address.
func searchTermSQL(db *database.DB, alias, term string) (string, []any) {
	name := term
	if trimmed := strings.TrimLeft(term, "@＠"); trimmed != "" {
		name = trimmed
	}
	conditions := []string{"instr(lower(" + alias + ".text),lower(?))>0", "instr(lower(" + alias + ".username),lower(?))>0"}
	args := []any{term, name}
	raw := alias + ".raw_json"
	repost := "$.legacy.retweeted_status_result.result"
	inJSON := func(guard, value string, paths []string) {
		parts := []string{}
		for _, path := range paths {
			parts = append(parts, "instr(lower("+jsonText(db, raw, path)+"),lower(?))>0")
			args = append(args, value)
		}
		conditions = append(conditions, "("+guard+" AND ("+strings.Join(parts, " OR ")+"))")
	}
	authors := []string{}
	for _, source := range []string{repost, repost + ".tweet"} {
		for _, field := range []string{"core.screen_name", "core.name", "legacy.screen_name", "legacy.name"} {
			authors = append(authors, source+".core.user_results.result."+field)
		}
	}
	inJSON("length("+alias+".repost_id)>0", name, authors)
	if strings.ContainsAny(term, "./") {
		value := term
		if db.Dialect != "mysql" {
			// Saved by Go's encoder, which escapes ampersands; SQLite returns
			// the array as it was stored.
			value = strings.ReplaceAll(value, "&", `\u0026`)
		}
		links := []string{}
		for _, source := range []string{"$", repost, repost + ".tweet"} {
			links = append(links, source+".legacy.entities.urls", source+".note_tweet.note_tweet_results.result.entity_set.urls")
		}
		inJSON("instr("+alias+".text,'t.co/')>0", value, links)
	}
	return "(" + strings.Join(conditions, " OR ") + ")", args
}

// X's post IDs since November 2010 start with their time of creation, so a date
// range is a range of the ID index that already orders the timeline.
const (
	snowflakeEpochMS = 1288834974657
	firstSnowflakeID = "30000000000"
)

func postIDAt(ms int64) string {
	if ms <= snowflakeEpochMS {
		return ""
	}
	id := strconv.FormatInt((ms-snowflakeEpochMS)<<22, 10)
	if len(id) < len(firstSnowflakeID) {
		return firstSnowflakeID
	}
	return id
}

// postDateBounds returns the first post ID inside the range and the first one
// after it. Empty means unbounded.
func postDateBounds(since, until int64) (from, before string) {
	from = postIDAt(since)
	if until > 0 {
		if before = postIDAt(until); before == "" {
			before = firstSnowflakeID
		}
	}
	return from, before
}

func parseDateRange(sinceText, untilText string) (since, until int64, err error) {
	invalid := errors.New("日期范围无效")
	parse := func(text string) int64 {
		if text == "" {
			return 0
		}
		// Later times would not fit into an ID's 41 time bits (year 2080).
		ms, e := strconv.ParseInt(text, 10, 64)
		if e != nil || ms <= 0 || ms > 3486000000000 {
			err = invalid
		}
		return ms
	}
	since, until = parse(sinceText), parse(untilText)
	if err == nil && until > 0 && since >= until {
		err = invalid
	}
	return since, until, err
}

// postIDClause limits a query to an ID range without choosing its index.
func postIDClause(db *database.DB, id, from, before string) (string, []any) {
	length := timelineIDLength(db, id)
	where, args := "", []any{}
	if from != "" {
		where += " AND (" + length + ">? OR (" + length + "=? AND " + id + ">=?))"
		args = append(args, len(from), len(from), from)
	}
	if before != "" {
		where += " AND (" + length + "<? OR (" + length + "=? AND " + id + "<?))"
		args = append(args, len(before), len(before), before)
	}
	return where, args
}
