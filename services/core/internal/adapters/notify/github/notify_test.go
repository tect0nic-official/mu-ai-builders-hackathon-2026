package notifygithub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type rec struct {
	mu       sync.Mutex
	posts    []map[string]any
	gets     int
	items    string
	failPost int
	hdr      http.Header
}

func (r *rec) srv() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if q.Method == http.MethodGet && q.URL.Path == "/search/issues" {
			r.gets++
			_, _ = io.WriteString(w, `{"items":`+r.items+`}`)
			return
		}
		if q.Method == http.MethodPost && q.URL.Path == "/repos/o/r/issues" {
			r.hdr = q.Header.Clone()
			var m map[string]any
			_ = json.NewDecoder(q.Body).Decode(&m)
			r.posts = append(r.posts, m)
			if r.failPost != 0 {
				w.WriteHeader(r.failPost)
				return
			}
			w.WriteHeader(201)
			return
		}
		w.WriteHeader(404)
	}))
}

func newA(s *httptest.Server, tok, repo string) *Adapter {
	return New(Options{Repo: repo, Token: tok, BaseURL: s.URL})
}

func TestEscalatedCreates(t *testing.T) {
	r := &rec{items: "[]"}
	s := r.srv()
	defer s.Close()
	if err := newA(s, "t", "o/r").Notify(context.Background(), "INC-1 ESCALATED", "boom"); err != nil {
		t.Fatal(err)
	}
	if len(r.posts) != 1 {
		t.Fatalf("posts=%d", len(r.posts))
	}
	p := r.posts[0]
	if p["title"] != "INC-1 ESCALATED" || !strings.HasPrefix(p["body"].(string), "boom") {
		t.Fatalf("%v", p)
	}
	l := p["labels"].([]any)
	if l[0] != "incident" || l[1] != "escalated" {
		t.Fatalf("%v", l)
	}
	if r.hdr.Get("Authorization") != "Bearer t" || r.hdr.Get("X-GitHub-Api-Version") != "2022-11-28" {
		t.Fatalf("%v", r.hdr)
	}
}

func TestNeedsReviewLabel(t *testing.T) {
	r := &rec{items: "[]"}
	s := r.srv()
	defer s.Close()
	if err := newA(s, "t", "o/r").Notify(context.Background(), "INC-2 NEEDS_REVIEW", "b"); err != nil {
		t.Fatal(err)
	}
	if l := r.posts[0]["labels"].([]any); l[1] != "needs_review" {
		t.Fatalf("%v", l)
	}
}

func TestSkipOtherStates(t *testing.T) {
	r := &rec{items: "[]"}
	s := r.srv()
	defer s.Close()
	a := newA(s, "t", "o/r")
	for _, sub := range []string{"INC-1 RESOLVED", "INC-1 AWAITING_APPROVAL"} {
		if err := a.Notify(context.Background(), sub, "b"); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.posts)+r.gets != 0 {
		t.Fatal("api called")
	}
}

func TestNoopWithoutConfig(t *testing.T) {
	r := &rec{items: "[]"}
	s := r.srv()
	defer s.Close()
	for _, a := range []*Adapter{newA(s, "", "o/r"), newA(s, "t", "")} {
		if err := a.Notify(context.Background(), "INC-1 ESCALATED", "b"); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.posts)+r.gets != 0 {
		t.Fatal("api called")
	}
}

func TestDedup(t *testing.T) {
	r := &rec{items: `[{"title":"INC-1 ESCALATED"}]`}
	s := r.srv()
	defer s.Close()
	if err := newA(s, "t", "o/r").Notify(context.Background(), "INC-1 ESCALATED", "b"); err != nil {
		t.Fatal(err)
	}
	if len(r.posts) != 0 || r.gets != 1 {
		t.Fatalf("posts=%d gets=%d", len(r.posts), r.gets)
	}
}

func TestCreateErrors(t *testing.T) {
	for _, code := range []int{422, 500} {
		r := &rec{items: "[]", failPost: code}
		s := r.srv()
		err := newA(s, "t", "o/r").Notify(context.Background(), "INC-1 ESCALATED", "b")
		s.Close()
		if err == nil || !strings.Contains(err.Error(), http.StatusText(code)[:0]+string(rune('0'+code/100))) {
			t.Fatalf("code %d err=%v", code, err)
		}
	}
}

func TestCleanAndCap(t *testing.T) {
	r := &rec{items: "[]"}
	s := r.srv()
	defer s.Close()
	sub := "INC-9\x00\x07 ESCALATED"
	body := "a\x00b\n\n\tc" + strings.Repeat("x", 5000)
	if err := newA(s, "t", "o/r").Notify(context.Background(), sub, body); err != nil {
		t.Fatal(err)
	}
	p := r.posts[0]
	if p["title"] != "INC-9 ESCALATED" {
		t.Fatalf("%q", p["title"])
	}
	b := p["body"].(string)
	if !strings.HasPrefix(b, "a b c") || strings.ContainsAny(b[:100], "\x00\x07") || len([]rune(b)) > 4000+80 {
		t.Fatalf("bad body len=%d", len(b))
	}
}
