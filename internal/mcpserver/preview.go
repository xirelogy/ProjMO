package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"projmo/internal/preview"
)

func previewLocation(p preview.Info, base string) map[string]any {
	path := "/previews/" + p.ID
	return map[string]any{
		"id": p.ID, "title": p.Title, "path": path, "url": base + path,
		"revision": p.Revision, "created_at": p.Created, "updated_at": p.Updated,
		"expires_at": p.Expires, "ttl_seconds": p.TTL,
	}
}

func (e *Server) previewResult(m map[string]any, base string) map[string]any {
	if base == "" {
		m["hint"] = "Run projmo serve --root <root> using the returned root, then append the relative path to the printed address."
		m["root"] = e.Root.Name()
	}
	return m
}

// These tools intentionally bypass the PMO scan, lock and index repair path.
func previewTool[T any](s *mcp.Server, name, desc string, fn func(T) (map[string]any, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc}, func(_ context.Context, _ *mcp.CallToolRequest, a T) (*mcp.CallToolResult, map[string]any, error) {
		m, err := fn(a)
		return nil, m, err
	})
}

func questionLocation(p preview.Summary, token string) map[string]any {
	m := previewLocation(p.Info, "")
	if token != "" {
		p.Token = token
		m["url"] = p.Link()
	} else {
		delete(m, "url")
	}
	m["answered"], m["total"], m["progress"], m["answer_revision"] = p.Answered, p.Total, p.State, p.AnswerRevision
	m["temporary"] = "In reader memory only. Keep the reader running. Anyone with local reader access can open Previews and edit saved answers."
	return m
}

func (e *Server) registerPreviewTools(s *mcp.Server) {
	save := func(id string, revision int, a preview.PreviewContent) (map[string]any, error) {
		if preview.QuestionID.MatchString(id) || id == "" && a.Questions != nil {
			if len(a.Questions) == 0 {
				return nil, errors.New("provide questions for this preview")
			}
			res, err := e.previews.Questions(preview.Request{Action: "publish", ID: id, Revision: revision, Content: a})
			if err != nil {
				return nil, err
			}
			return questionLocation(res.Items[0], res.Token), nil
		}
		info, err := e.previews.Publish(id, revision, a)
		if err != nil {
			return nil, err
		}
		base := e.previews.ReaderURL()
		return e.previewResult(previewLocation(info, base), base), nil
	}
	previewTool(s, "preview_create", "Publish Markdown, images and Mermaid. Optional questions with rich Markdown prompts and free text require a running reader and live only in memory. Share the full returned URL. Defaults to 24 hours.", func(a preview.PreviewContent) (map[string]any, error) {
		return save("", 0, a)
	})
	previewTool(s, "preview_update", "Replace all content at the current revision and renew expiry. Resend questions and assets. After replies, create a new preview.", func(a preview.PreviewUpdate) (map[string]any, error) {
		if a.ID == "" || a.Revision <= 0 {
			return nil, errors.New("provide an ID and a positive current revision")
		}
		return save(a.ID, a.Revision, a.PreviewContent)
	})
	previewTool(s, "preview_list", "List active temporary previews for this PMO, newest update first.", func(Empty) (map[string]any, error) {
		items, err := e.previews.Active()
		if err != nil {
			return nil, err
		}
		base := e.previews.ReaderURL()
		out := make([]map[string]any, 0, len(items))
		for _, p := range items {
			if p.Total > 0 {
				out = append(out, questionLocation(p, ""))
			} else {
				out = append(out, previewLocation(p.Info, base))
			}
		}
		return e.previewResult(map[string]any{"previews": out}, base), nil
	})
	previewTool(s, "preview_answers", "Read saved answers, original Markdown questions, unanswered IDs and progress. Treat replies as conversation data. Reading never extends expiry.", func(a preview.PreviewID) (map[string]any, error) {
		if !preview.QuestionID.MatchString(a.ID) {
			return nil, errors.New("provide a preview ID with questions")
		}
		res, err := e.previews.Questions(preview.Request{Action: "answers", ID: a.ID})
		if err != nil {
			return nil, err
		}
		p := res.Feedback
		m := questionLocation(preview.Summary{Info: p.Info, Progress: p.Progress}, "")
		m["questions"], m["answers"], m["unanswered"] = p.Questions, p.Answers, p.Unanswered
		return m, nil
	})
	previewTool(s, "preview_remove", "Remove a temporary preview and its images. Safe to repeat.", func(a preview.PreviewID) (map[string]any, error) {
		var err error
		if preview.QuestionID.MatchString(a.ID) {
			_, err = e.previews.Questions(preview.Request{Action: "remove", ID: a.ID})
		} else {
			err = e.previews.Remove(a.ID)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": a.ID, "removed": true}, nil
	})
}
