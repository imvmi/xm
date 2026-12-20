package archive

import (
	"context"
	"strings"
	"testing"
)

func TestExcerptSchemaUpgradeAndMediaJobs(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SavePosts("alice", []Post{{ID: "100", Text: "existing archive"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec("DROP TABLE post_excerpts"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = OpenStore(dir); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	quote := Post{ID: "50", Assets: []Asset{{ID: "q", Kind: "photo", URL: "https://pbs.twimg.com/media/q.jpg"}}}
	post := Post{ID: "200", Quote: &quote, Assets: []Asset{{ID: "a", Kind: "photo", URL: "https://pbs.twimg.com/media/a.jpg"}, {ID: "b", Kind: "photo", URL: "https://pbs.twimg.com/media/b.jpg"}, {ID: "c", Kind: "photo", URL: "https://pbs.twimg.com/media/c.jpg"}}}
	at, err := s.SaveExcerpt(context.Background(), post)
	if err != nil || at <= 0 {
		t.Fatal("excerpt not saved after upgrade", err)
	}
	if ids := strings.Join(PostTreeIDs(post), ","); ids != "200,50" {
		t.Fatal("post tree", ids)
	}
	// A failed item is retried at once; ignored and finished items are not.
	if _, err = s.DB.Exec("UPDATE media SET status='failed',next_attempt=9999999999 WHERE media_id='a'"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec("UPDATE media SET status='ignored' WHERE media_id='b'"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec("UPDATE media SET status='done' WHERE media_id='c'"); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.PostMediaJobs(PostTreeIDs(post))
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, j := range jobs {
		got = append(got, j.PostID+"/"+j.ID)
	}
	if strings.Join(got, ",") != "200/a,50/q" {
		t.Fatal("post media jobs", got)
	}
	if jobs, err = s.PostMediaJobs(nil); err != nil || len(jobs) != 0 {
		t.Fatal("empty post list", err, jobs)
	}
}

func TestParseDetailPostKeepsRawAndAssets(t *testing.T) {
	data := fixture(t, "timeline.json")
	p, err := ParseDetailPost(data, "1900000000000000001")
	if err != nil || p.ID != "1900000000000000001" || len(p.Raw) == 0 || len(p.Assets) != 2 {
		t.Fatal("detail post", err, p.ID)
	}
	r, err := ParseResolvedPost(data, "1900000000000000001")
	if err != nil || r.ID != p.ID || len(r.Media) != len(resolvedPost(p).Media) {
		t.Fatal("resolved view diverged", err)
	}
}
