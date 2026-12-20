package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"projmo/internal/document"
	"projmo/internal/testutil"
)

type payload = map[string]any

const note = "inbox/one.md"
const second = "inbox/two.md"

func reservationRoot(t *testing.T) string {
	root := testutil.Fixture(t)
	testutil.Require(t, Run([]string{"init", "--root", root}))
	testutil.Put(t, root, note, "# One\n")
	testutil.Put(t, root, second, "# Two\n")
	return root
}

func useTool(ctx context.Context, c *mcp.ClientSession, name string, args payload) (payload, error) {
	res, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err
	}
	if res.IsError {
		return nil, fmt.Errorf("%s: %s", name, document.Encode(res.Content))
	}
	var out payload
	err = json.Unmarshal(document.Encode(res.StructuredContent), &out)
	return out, err
}

func caller(t *testing.T, ctx context.Context, c *mcp.ClientSession) func(string, payload) payload {
	return func(name string, args payload) payload {
		t.Helper()
		out, err := useTool(ctx, c, name, args)
		testutil.Require(t, err)
		return out
	}
}

func TestReservationRace(t *testing.T) {
	root := reservationRoot(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	a, b := connectStdio(t, ctx, root), connectStdio(t, ctx, root)
	defer a.Close()
	defer b.Close()
	call := caller(t, ctx, a)
	call("report_changes", payload{"request_id": "add", "reason": "add notes", "changes": []payload{{"path": note}, {"path": second}}})
	guide := call("guide", payload{"path": note})
	version := guide["record"].(payload)["version"]
	both := payload{"targets": []string{note, second}}
	initial := call("reservations", both)["revisions"].(payload)
	if initial[note] != guide["reservation_revision"] || initial[note] == nil {
		t.Fatal(guide)
	}
	clients := []*mcp.ClientSession{a, b}
	var requests [2]payload
	type outcome struct {
		index  int
		result payload
		err    error
	}
	done := make(chan outcome, 2)
	start := make(chan struct{})
	for i, c := range clients {
		requests[i] = payload{"targets": []string{note}, "revisions": payload{note: initial[note]}, "purpose": "edit", "reason": "private-intent", "request_id": fmt.Sprint("intent-", i)}
		go func() {
			<-start
			r, err := useTool(ctx, c, "reserve", requests[i])
			done <- outcome{i, r, err}
		}()
	}
	close(start)
	win, lose := <-done, <-done
	testutil.Require(t, win.err)
	testutil.Require(t, lose.err)
	if win.result["reserved"] != true {
		win, lose = lose, win
	}
	if win.result["reserved"] != true || lose.result["reserved"] != false || lose.result["reason"] != "reservation_state_changed" || len(lose.result["reservations"].([]any)) != 1 {
		t.Fatal(win, lose)
	}
	owner := caller(t, ctx, clients[win.index])
	other := caller(t, ctx, clients[lose.index])
	if retry := owner("reserve", requests[win.index]); !reflect.DeepEqual(retry, win.result) {
		t.Fatal(retry)
	}
	if status := other("project_status", payload{}); status["active_reservations"] != float64(1) || status["reservation_holder_pid"] == win.result["reservation"].(payload)["holder_pid"] {
		t.Fatal(status)
	}
	multi := payload{"targets": []string{second, note}, "purpose": "review", "reason": "compatible", "request_id": "both", "revisions": initial, "ttl_minutes": 12}
	stale := other("reserve", multi)
	if stale["reserved"] != false || !reflect.DeepEqual(other("reservations", both)["revisions"], stale["revisions"]) || stale["revisions"].(payload)[second] != initial[second] {
		t.Fatal(stale)
	}
	multi["revisions"] = stale["revisions"]
	multi["request_id"] = "informed"
	active := other("reserve", multi)
	entry := active["reservation"].(payload)
	created, err := time.Parse(time.RFC3339Nano, entry["created_at"].(string))
	testutil.Require(t, err)
	expires, err := time.Parse(time.RFC3339Nano, entry["expires_at"].(string))
	testutil.Require(t, err)
	if expires.Sub(created) != 12*time.Minute || len(owner("read", payload{"path": note})["reservations"].([]any)) != 2 {
		t.Fatal(entry)
	}
	testutil.Put(t, root, note, "# Edited\n")
	report := other("report_changes", payload{"request_id": "update", "reason": "publish edit", "changes": []payload{{"path": note, "base_version": version}}})
	if report["accepted"] != true || len(report["reservation_warnings"].([]any)) != 1 || report["reservation_warnings"].([]any)[0].(payload)["reservation_id"] != win.result["reservation_id"] {
		t.Fatal(report)
	}
	updated := owner("guide", payload{"path": note})
	if updated["record"].(payload)["version"] == version || updated["reservation_revision"] != active["revisions"].(payload)[note] {
		t.Fatal(updated)
	}
	release := payload{"reservation_id": active["reservation_id"], "request_id": "release", "reason": "finished"}
	if _, err := useTool(ctx, clients[win.index], "release_reservation", release); err == nil {
		t.Fatal("wrong holder released")
	}
	if other("release_reservation", release)["released"] != true {
		t.Fatal(release)
	}
	events, err := os.ReadDir(filepath.Join(root, ".projmo/events"))
	testutil.Require(t, err)
	for _, f := range events {
		if strings.Contains(string(testutil.Get(t, root, ".projmo/events/"+f.Name())), "private-intent") {
			t.Fatal("reservation recorded in history")
		}
	}
}

func TestReservationApproval(t *testing.T) {
	root := reservationRoot(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	a := connectStdio(t, ctx, root)
	defer a.Close()
	owner := caller(t, ctx, a)
	rev := owner("reservations", payload{"targets": []string{note}})["revisions"]
	r := owner("reserve", payload{"targets": []string{note}, "revisions": rev, "purpose": "edit", "reason": "preparing", "request_id": "start"})
	revoke := payload{"reservation_id": r["reservation_id"], "request_id": "remove", "reason": "handoff"}
	unsupported := connectStdio(t, ctx, root)
	defer unsupported.Close()
	if _, err := useTool(ctx, unsupported, "revoke_reservation", revoke); err == nil || !strings.Contains(err.Error(), "Contact the holder") {
		t.Fatal(err)
	}
	decisions := make(chan string, 1)
	b := connectWithOptions(t, ctx, root, &mcp.ClientOptions{ElicitationHandler: func(prompt context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		current, err := useTool(ctx, a, "reservations", payload{})
		if err != nil {
			return nil, err
		}
		for _, field := range []string{note, "preparing", "edit", "handoff", "Holder PID", "Requesting PID", current["reservations"].([]any)[0].(payload)["expires_at"].(string)} {
			if !strings.Contains(req.Params.Message, field) {
				t.Errorf("missing %s from %s", field, req.Params.Message)
			}
		}
		select {
		case choice := <-decisions:
			switch choice {
			case "decline", "cancel":
				return &mcp.ElicitResult{Action: choice}, nil
			case "renew":
				_, err := useTool(ctx, a, "renew_reservation", payload{"reservation_id": r["reservation_id"], "request_id": "extend", "ttl_minutes": 45})
				if err != nil {
					return nil, err
				}
			case "wait":
				<-prompt.Done()
				return nil, prompt.Err()
			}
			return &mcp.ElicitResult{Action: "accept", Content: payload{"confirm": choice != "false"}}, nil
		case <-prompt.Done():
			return nil, prompt.Err()
		}
	}})
	defer b.Close()
	for _, choice := range []string{"decline", "cancel", "false", "wait", "renew", "approve"} {
		decisions <- choice
		limit := time.Second * 5
		if choice == "wait" {
			limit = 500 * time.Millisecond
		}
		prompt, stop := context.WithTimeout(ctx, limit)
		result, err := useTool(prompt, b, "revoke_reservation", revoke)
		stop()
		if choice == "approve" {
			if err != nil || result["released"] != true || len(owner("reservations", payload{})["reservations"].([]any)) != 0 {
				t.Fatal(result, err)
			}
			break
		}
		if err == nil || len(owner("reservations", payload{})["reservations"].([]any)) != 1 {
			t.Fatal(choice, result, err)
		}
		if choice == "renew" && !strings.Contains(err.Error(), "changed during approval") {
			t.Fatal(err)
		}
		if len(decisions) != 0 {
			t.Fatalf("%s failed before elicitation: %v", choice, err)
		}
	}
}

func TestReservationRecovery(t *testing.T) {
	root := reservationRoot(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	a := connectStdio(t, ctx, root)
	owner := caller(t, ctx, a)
	filter := payload{"targets": []string{note}}
	args := payload{"targets": []string{note}, "revisions": owner("reservations", filter)["revisions"], "purpose": "review", "reason": "testing", "request_id": "r1"}
	r := owner("reserve", args)
	testutil.Require(t, a.Close())
	files, err := filepath.Glob(filepath.Join(root, ".projmo/.live/index-*.sqlite*"))
	testutil.Require(t, err)
	if len(files) == 0 {
		t.Fatal("missing query index")
	}
	for _, file := range files {
		testutil.Require(t, os.Remove(file))
	}
	b := connectStdio(t, ctx, root)
	defer b.Close()
	call := caller(t, ctx, b)
	if got := call("reservations", filter); !reflect.DeepEqual(got["revisions"], r["revisions"]) || len(got["reservations"].([]any)) != 1 {
		t.Fatal(got)
	}
	if _, err := useTool(ctx, b, "renew_reservation", payload{"reservation_id": r["reservation_id"], "request_id": "r2"}); err == nil {
		t.Fatal("new process inherited identity")
	}
	const ignore = ".projmo/.gitignore"
	orig := testutil.Get(t, root, ignore)
	testutil.Put(t, root, ignore, "# missing rule\n")
	if _, err := useTool(ctx, b, "reservations", filter); err == nil {
		t.Fatal("unavailable local state reported as empty")
	}
	if status := call("project_status", payload{}); status["reservations_unavailable"] == nil || status["active_reservations"] != nil {
		t.Fatal(status)
	}
	testutil.Put(t, root, ignore, string(orig))
	testutil.Require(t, os.Rename(filepath.Join(root, ".projmo/.live"), filepath.Join(root, ".previous")))
	args["request_id"] = "r3"
	if stale := call("reserve", args); stale["reserved"] != false || len(stale["reservations"].([]any)) != 0 {
		t.Fatal(stale)
	}
}

func TestLegacyReservationStorage(t *testing.T) {
	root := testutil.Fixture(t)
	const legacy = "schema_version: 5\nfallbacks:\n  inbox:\n    path: inbox/{slug}.md\n    default: true\n"
	testutil.Put(t, root, ".projmo/project.yaml", legacy)
	testutil.Put(t, root, note, "# Legacy\n")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c := connectStdio(t, ctx, root)
	defer c.Close()
	call := caller(t, ctx, c)
	if status := call("project_status", payload{}); status["reservations_unavailable"] == nil {
		t.Fatal(status)
	}
	testutil.Put(t, root, ".projmo/.gitignore", "/.live/\n")
	filter := payload{"targets": []string{note}}
	r := call("reserve", payload{"purpose": "investigate", "targets": filter["targets"], "revisions": call("reservations", filter)["revisions"], "request_id": "legacy", "reason": "research"})
	if r["reserved"] != true || string(testutil.Get(t, root, ".projmo/project.yaml")) != legacy {
		t.Fatal(r)
	}
}
