package preview

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func exampleQuestions() PreviewContent {
	return PreviewContent{Title: "Sample", Questions: []Question{
		{ID: "audience", Prompt: "**Audience?**", Options: []Option{{"ops", "Operators"}, {"dev", "Developers"}}},
		{ID: "notes", Prompt: "Any feedback?"},
	}}
}

func TestQuestionListLinks(t *testing.T) {
	s := NewSessions(8787)
	p, err := s.publish("", 0, exampleQuestions())
	if err != nil {
		t.Fatal(err)
	}
	items := s.list()
	if len(items) != 1 || items[0].Link() != "http://127.0.0.1:8787/previews/"+p.ID+"#"+p.Token {
		t.Fatal("missing link to the hosting reader")
	}
	// Older readers return the same metadata without the link fragment.
	items[0].Token = ""
	if items[0].Link() != "" {
		t.Fatal("incomplete link would open an unusable form")
	}
}

func TestQuestionLifecycle(t *testing.T) {
	s := NewSessions(8787)
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	input := exampleQuestions()
	p, err := s.publish("", 0, input)
	if err != nil || p.State != "empty" || len(p.Unanswered) != 2 || p.Expires.Sub(now) != 24*time.Hour {
		t.Fatal(p, err)
	}
	if _, err = s.View(p.ID, "wrong"); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	if _, err = s.Share(p.ID, "wrong", Submission{}); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	updated, err := s.publish(p.ID, 1, input)
	if err != nil || updated.Token != p.Token || updated.Revision != 2 {
		t.Fatal(updated, err)
	}
	sub := Submission{Revision: 1, Answers: map[string]Answer{"audience": {OptionID: "ops"}, "notes": {Text: "   "}}}
	share := func() (Session, error) { return s.Share(p.ID, p.Token, sub) }
	if _, err = share(); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	sub.Revision = 2
	for range 2 {
		got, err := share()
		if err != nil || got.AnswerRevision != 1 || got.State != "partial" || got.Unanswered[0] != "notes" || got.Expires != updated.Expires {
			t.Fatal(got, err)
		}
	}
	sub.AnswerRevision = 1
	sub.Answers["notes"] = Answer{Text: "\nHello\n"}
	got, err := share()
	if err != nil || got.AnswerRevision != 2 || got.State != "complete" || got.Answers["notes"].Text != "\nHello\n" {
		t.Fatal(got, err)
	}
	sub.AnswerRevision = 2
	sub.Answers = map[string]Answer{}
	got, err = share()
	if err != nil || got.State != "empty" || got.AnswerRevision != 3 {
		t.Fatal(got, err)
	}
	if _, err = s.publish(p.ID, 2, input); err == nil {
		t.Fatal("edited after replies")
	}
	now = updated.Expires
	if _, err = s.View(p.ID, p.Token); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	if _, err = share(); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	if len(s.list()) != 0 {
		t.Fatal("expired preview remains")
	}
}

func TestQuestionValidation(t *testing.T) {
	s := NewSessions(8787)
	for _, mutate := range []func(*PreviewContent){
		func(a *PreviewContent) { a.Questions = nil },
		func(a *PreviewContent) { a.Questions[0].Prompt = " " },
		func(a *PreviewContent) { a.Questions[1].ID = "audience" },
		func(a *PreviewContent) { a.Questions[1].ID = "../a" },
		func(a *PreviewContent) { a.Questions[0].Options[0].ID = "dev" },
		func(a *PreviewContent) { a.Questions[0].Options = a.Questions[0].Options[:1] },
		func(a *PreviewContent) { a.Markdown = strings.Repeat("a", maxPreviewText) },
		func(a *PreviewContent) { a.Assets = map[string]string{"a.png": "invalid"} },
	} {
		a := exampleQuestions()
		mutate(&a)
		if _, err := s.publish("", 0, a); err == nil {
			t.Fatal("invalid preview accepted")
		}
	}
	p, err := s.publish("", 0, exampleQuestions())
	if err != nil {
		t.Fatal(err)
	}
	for _, answers := range []map[string]Answer{
		nil, {"unknown": {Text: "irrelevant"}}, {"notes": {OptionID: "ops"}},
		{"audience": {OptionID: "unknown"}, "notes": {Text: "do not save"}},
		{"notes": {Text: strings.Repeat("x", maxPreviewText+1)}},
	} {
		if _, err := s.Share(p.ID, p.Token, Submission{Revision: 1, Answers: answers}); err == nil {
			t.Fatal("invalid submission accepted")
		}
	}
	if got, _ := s.load(p.ID); got.AnswerRevision != 0 || len(got.Answers) > 0 {
		t.Fatal("partial mutation")
	}
}

func TestConcurrentReplies(t *testing.T) {
	s := NewSessions(8787)
	p, err := s.publish("", 0, exampleQuestions())
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan error, 2)
	for _, choice := range []string{"ops", "dev"} {
		go func() {
			_, err := s.Share(p.ID, p.Token, Submission{Revision: 1, Answers: map[string]Answer{"audience": {OptionID: choice}}})
			ch <- err
		}()
	}
	a, b := <-ch, <-ch
	if !(a == nil && errors.Is(b, ErrConflict) || b == nil && errors.Is(a, ErrConflict)) {
		t.Fatal(a, b)
	}
}
