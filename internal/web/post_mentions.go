package web

import (
	"context"
	"regexp"
	"strings"

	"xm/internal/database"
)

var mentionPattern = regexp.MustCompile(`[@＠]([A-Za-z0-9_]{1,15})`)

// attachMentions resolves handles in the page's texts, and reposted authors, to
// archived accounts. Anyone else is linked to X by the frontend.
func attachMentions(ctx context.Context, db *database.DB, items []PostView) error {
	ids, seen := []string{}, map[string]bool{}
	add := func(name string) {
		if name = strings.ToLower(name); name != "" && !seen[name] {
			seen[name] = true
			ids = append(ids, name)
		}
	}
	names := func(text string) []string {
		found := []string{}
		for _, m := range mentionPattern.FindAllStringSubmatch(text, -1) {
			found = append(found, strings.ToLower(m[1]))
		}
		return found
	}
	var visit func(*PostView, func(*PostView))
	visit = func(p *PostView, fn func(*PostView)) {
		fn(p)
		if p.Quote != nil {
			visit(p.Quote, fn)
		}
	}
	for i := range items {
		visit(&items[i], func(p *PostView) {
			for _, name := range names(p.Text) {
				add(name)
			}
			if p.Repost != nil {
				add(p.Repost.Username)
			}
		})
	}
	targets := map[string]string{}
	for start := 0; start < len(ids); start += 500 {
		args, marks := postBatchArgs(ids[start:min(start+500, len(ids))])
		// A current handle wins over an archive key that kept a former handle.
		for _, query := range []string{
			"SELECT target,target FROM archive_accounts WHERE target IN (" + marks + ")",
			"SELECT i.current_username,i.target FROM target_identities i JOIN archive_accounts a ON a.target=i.target WHERE i.current_username IN (" + marks + ")",
		} {
			rows, err := db.QueryContext(ctx, query, args...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var name, target string
				if err = rows.Scan(&name, &target); err != nil {
					rows.Close()
					return err
				}
				targets[name] = target
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return err
			}
		}
	}
	if len(targets) == 0 {
		return nil
	}
	for i := range items {
		visit(&items[i], func(p *PostView) {
			for _, name := range names(p.Text) {
				if target := targets[name]; target != "" {
					if p.Mentions == nil {
						p.Mentions = map[string]string{}
					}
					p.Mentions[name] = target
				}
			}
			if p.Repost != nil {
				p.Repost.ArchiveTarget = targets[strings.ToLower(p.Repost.Username)]
			}
		})
	}
	return nil
}
