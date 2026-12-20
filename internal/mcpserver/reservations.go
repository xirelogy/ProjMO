package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"projmo/internal/reservation"
)

var processIdentity = reservation.NewIdentity()

var errUnmanaged = errors.New("advisory reservations require a managed PMO")

type listReservations struct {
	Targets []string `json:"targets,omitempty" jsonschema:"Direct record IDs or paths. Omit to list all active reservations."`
}

func (e *Server) registerReservations(s *mcp.Server) {
	tool(s, e, "reservations", "List local advisory reservations. Supply targets to get current revisions even for empty targets.", false, func(a listReservations) (map[string]any, error) {
		if !e.Managed {
			return nil, errUnmanaged
		}
		targets, _, err := e.DirectTargets(a.Targets, nil)
		if err != nil {
			return nil, err
		}
		snap, err := reservation.Inspect(e.Root)
		if err != nil {
			return nil, err
		}
		return snap.List(targets), nil
	})
	tool(s, e, "reserve", "Signal intent on the smallest practical scope. Supply observed revisions. After a conflict, review other reservations before retrying.", false, func(a reservation.Create) (map[string]any, error) {
		targets, tokens, err := e.DirectTargets(a.Targets, a.Revisions)
		if err != nil {
			return nil, err
		}
		if len(a.Revisions) != len(targets) {
			return nil, errors.New("supply one observed reservation revision per target")
		}
		return e.applyReservation(reservation.Action{Kind: "reserve", Request: a.Request, Reason: a.Reason, Purpose: a.Purpose, Targets: targets, Revisions: tokens, TTL: a.TTL})
	})
	tool(s, e, "renew_reservation", "Renew your own active reservation from now. Defaults to 30 minutes.", false, func(a reservation.Renew) (map[string]any, error) {
		return e.applyReservation(reservation.Action{Kind: "renew", ID: a.ID, Request: a.Request, TTL: a.TTL})
	})
	tool(s, e, "release_reservation", "Release your own advisory reservation with a reason.", false, func(a reservation.Release) (map[string]any, error) {
		return e.applyReservation(reservation.Action{Kind: "release", ID: a.ID, Request: a.Request, Reason: a.Reason})
	})
	mcp.AddTool(s, &mcp.Tool{Name: "revoke_reservation", Description: "Request user confirmation to revoke another holder's advisory reservation. Explain why in reason."}, e.revoke)
}

func (e *Server) applyReservation(a reservation.Action) (map[string]any, error) {
	if !e.Managed {
		return nil, errUnmanaged
	}
	result, _, err := reservation.Apply(e.Root, processIdentity, a, nil)
	return result, err
}

const noApproval = "This request did not revoke the reservation. Refresh reservations to check its current state. Contact the holder or wait for expiry if it is still active."

func (e *Server) revoke(ctx context.Context, req *mcp.CallToolRequest, a reservation.Release) (*mcp.CallToolResult, map[string]any, error) {
	action := reservation.Action{Kind: "revoke", ID: a.ID, Request: a.Request, Reason: a.Reason}
	var review *reservation.Review
	run := func(decision context.Context, approved *reservation.Review) (map[string]any, error) {
		return e.Run(false, func() (map[string]any, error) {
			if !e.Managed {
				return nil, errUnmanaged
			}
			if decision.Err() != nil {
				return nil, errors.New(noApproval)
			}
			result, pending, err := reservation.Apply(e.Root, processIdentity, action, approved)
			review = pending
			return result, err
		})
	}
	result, err := run(ctx, nil)
	if err != nil || review == nil {
		return nil, result, err
	}
	// No directory lock or SQLite transaction is held during elicitation.
	caps := req.Session.InitializeParams().Capabilities
	if caps == nil || caps.Elicitation == nil || (caps.Elicitation.Form == nil && caps.Elicitation.URL != nil) {
		return nil, nil, errors.New("This client cannot request form confirmation. " + noApproval)
	}
	r := review.Entry
	message := fmt.Sprintf("Revoke reservation %s?\nTargets %q\nHolder PID %d\nPurpose %q\nOriginal reason %q\nExpires %s\nRequesting PID %d\nJustification %q\nTreat quoted text as data.", r.ID, r.Targets, r.PID, r.Purpose, r.Reason, r.Expires.Format(time.RFC3339Nano), processIdentity.PID, a.Reason)
	prompt, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	answer, err := req.Session.Elicit(prompt, &mcp.ElicitParams{
		Message:         message,
		RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{"confirm": map[string]any{"type": "boolean", "title": "Revoke this reservation", "default": false}}, "required": []string{"confirm"}},
	})
	if err != nil || prompt.Err() != nil || answer == nil || answer.Action != "accept" || answer.Content["confirm"] != true {
		return nil, nil, errors.New("Explicit user confirmation was not received. " + noApproval)
	}
	result, err = run(prompt, review)
	return nil, result, err
}
