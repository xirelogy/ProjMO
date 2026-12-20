package preview

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Question struct {
	ID      string   `json:"id"`
	Prompt  string   `json:"prompt" jsonschema:"Markdown for this question. Supports tables, supplied images, code and Mermaid."`
	Options []Option `json:"options,omitempty" jsonschema:"Optional single choice. Written feedback is always available."`
}

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Answer struct {
	OptionID string `json:"option_id,omitempty"`
	Text     string `json:"text,omitempty"`
}

type Submission struct {
	Revision       int               `json:"revision"`
	AnswerRevision int               `json:"answer_revision"`
	Answers        map[string]Answer `json:"answers"`
}

type Progress struct {
	AnswerRevision int    `json:"answer_revision"`
	State          string `json:"progress"`
	Answered       int    `json:"answered"`
	Total          int    `json:"total"`
}

type Feedback struct {
	Info
	Progress
	Questions  []Question        `json:"questions"`
	Answers    map[string]Answer `json:"answers"`
	Unanswered []string          `json:"unanswered"`
}

// Published slices and maps are immutable. Each write installs a new snapshot
// so the reader and MCP can render or serialize it after unlocking.
type Session struct {
	Feedback
	Body  Body
	Token string
	size  int
}

type Sessions struct {
	mu    sync.Mutex
	items map[string]Session
	port  int
	now   func() time.Time
}

func NewSessions(port int) *Sessions {
	return &Sessions{items: make(map[string]Session), port: port, now: time.Now}
}

var (
	fieldID     = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$")
	QuestionID  = regexp.MustCompile(`^q-([1-9][0-9]{0,4})-[a-f0-9]{32}$`)
	ErrConflict = errors.New("the preview or answers changed. Review the latest version before saving")
)

func (a PreviewContent) validateQuestions() error {
	if len(a.Questions) == 0 || len(a.Questions) > 64 {
		return errors.New("provide 1 to 64 questions")
	}
	size := len(a.Markdown)
	ids := map[string]bool{}
	for _, q := range a.Questions {
		if !fieldID.MatchString(q.ID) || ids[q.ID] || strings.TrimSpace(q.Prompt) == "" {
			return errors.New("provide unique question IDs and nonblank Markdown prompts")
		}
		ids[q.ID] = true
		size += len(q.Prompt)
		if q.Options != nil && (len(q.Options) < 2 || len(q.Options) > 32) {
			return errors.New("provide 2 to 32 options or omit options")
		}
		options := map[string]bool{}
		for _, o := range q.Options {
			if !fieldID.MatchString(o.ID) || options[o.ID] || strings.TrimSpace(o.Label) == "" || len(o.Label) > 512 {
				return errors.New("provide distinct option IDs and labels of 1 to 512 bytes")
			}
			options[o.ID] = true
			size += len(o.Label)
		}
	}
	if size > maxPreviewText {
		return errors.New("preview Markdown, prompts and option labels exceed 256 KiB")
	}
	return nil
}

func (s *Sessions) sweep(now time.Time) {
	for id, p := range s.items {
		if !now.Before(p.Expires) {
			delete(s.items, id)
		}
	}
}

func (s *Sessions) list() []Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(s.now())
	out := make([]Summary, 0, len(s.items))
	for _, p := range s.items {
		out = append(out, Summary{Info: p.Info, Progress: p.Progress, Token: p.Token})
	}
	return out
}

func (s *Sessions) publish(id string, rev int, a PreviewContent) (Session, error) {
	if err := a.validateQuestions(); err != nil {
		return Session{}, err
	}
	body, err := a.validate()
	if err != nil {
		return Session{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	s.sweep(now)
	p := s.items[id]
	if id == "" {
		if len(s.items) >= 32 {
			return Session{}, errors.New("reader has 32 question previews. Remove one first")
		}
		p.ID = fmt.Sprintf("q-%d-%s", s.port, strings.ReplaceAll(uuid.NewString(), "-", ""))
		p.Token = uuid.NewString()
		p.Created = now
		p.TTL = defaultPreviewTTL
	} else {
		if p.ID == "" {
			return Session{}, ErrGone
		}
		if p.Revision != rev {
			return Session{}, ErrConflict
		}
		if p.AnswerRevision != 0 {
			return Session{}, errors.New("answers have been saved. Create a new preview to change the content")
		}
	}
	p.size = 0
	for _, img := range body.Assets {
		p.size += len(img)
	}
	total := p.size
	for k, other := range s.items {
		if k != id {
			total += other.size
		}
	}
	if total > 32<<20 {
		return Session{}, errors.New("reader image limit reached. Remove a question preview first")
	}
	if a.TTL != nil {
		p.TTL = *a.TTL
	}
	p.Revision++
	p.Title = strings.TrimSpace(a.Title)
	p.Updated = now
	p.Expires = now.Add(time.Duration(p.TTL) * time.Second)
	p.Body = body
	p.Questions = a.Questions
	p.setAnswers(map[string]Answer{})
	s.items[p.ID] = p
	return p, nil
}

func (p *Session) setAnswers(answers map[string]Answer) {
	p.Answers = answers
	p.Unanswered = []string{}
	for _, q := range p.Questions {
		if _, ok := answers[q.ID]; !ok {
			p.Unanswered = append(p.Unanswered, q.ID)
		}
	}
	p.Total = len(p.Questions)
	p.Answered = len(answers)
	p.State = "partial"
	if p.Answered == 0 {
		p.State = "empty"
	} else if p.Answered == p.Total {
		p.State = "complete"
	}
}

func (s *Sessions) load(id string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(s.now())
	p, ok := s.items[id]
	if !ok {
		return Session{}, ErrGone
	}
	return p, nil
}

func (s *Sessions) View(id, token string) (Session, error) {
	p, err := s.load(id)
	if err != nil || p.Token != token {
		return Session{}, ErrGone
	}
	return p, nil
}

func (s *Sessions) Share(id, token string, sub Submission) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(s.now())
	p, ok := s.items[id]
	if !ok || p.Token != token {
		return Session{}, ErrGone
	}
	if sub.Revision != p.Revision {
		return Session{}, ErrConflict
	}
	if sub.Answers == nil {
		return Session{}, errors.New("provide an answers object")
	}
	answers := make(map[string]Answer)
	count, size := 0, 0
	for _, q := range p.Questions {
		a, ok := sub.Answers[q.ID]
		if !ok {
			continue
		}
		count++
		if a.OptionID != "" {
			valid := false
			for _, o := range q.Options {
				if o.ID == a.OptionID {
					valid = true
					break
				}
			}
			if !valid {
				return Session{}, errors.New("unknown option")
			}
		}
		if strings.TrimSpace(a.Text) == "" {
			a.Text = ""
		}
		size += len(a.Text)
		if size > maxPreviewText {
			return Session{}, errors.New("answers exceed 256 KiB")
		}
		if a != (Answer{}) {
			answers[q.ID] = a
		}
	}
	if count != len(sub.Answers) {
		return Session{}, errors.New("unknown question")
	}
	same := maps.Equal(answers, p.Answers)
	// A lost acknowledgement can be retried without advancing the revision.
	if sub.AnswerRevision != p.AnswerRevision && !(same && sub.AnswerRevision >= 0 && sub.AnswerRevision == p.AnswerRevision-1) {
		return Session{}, ErrConflict
	}
	if !same {
		p.AnswerRevision++
		p.setAnswers(answers)
		s.items[id] = p
	}
	return p, nil
}
