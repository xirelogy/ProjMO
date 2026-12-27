package web

import (
	"bytes"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	htmltmpl "html/template"
	"io"
	"log"
	"maps"
	mimepkg "mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/planning"
	"projmo/internal/preview"
	"projmo/internal/release"
	"projmo/internal/reservation"
)

type Reader struct {
	*engine.Engine
	previews    *preview.Store
	questions   *preview.Sessions
	kanbanOrder []string
	kanbanMap   statusStyles
}

func New(e *engine.Engine) *Reader { return &Reader{Engine: e} }

//go:embed browser.html
var browserHTML string

//go:embed local-time.js
var localTimeJS string

//go:embed theme.js
var themeJS string

//go:embed reader.js
var readerJS string

//go:embed language.js
var languageJS string

//go:embed messages.json
var readerMessages string

var browser = htmltmpl.Must(htmltmpl.New("browser").Funcs(htmltmpl.FuncMap{
	"minuteHours":  planning.Hours,
	"hours":        planning.Interval.Hours,
	"basename":     path.Base,
	"splitAfter":   strings.SplitAfter,
	"displayName":  func() string { return release.DisplayName },
	"buildVersion": func() string { return release.Version },
	"historyTime": func(stamp string) string {
		when, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			return stamp
		}
		return when.UTC().Format("02 Jan 2006 · 15:04:05 UTC")
	},
}).Parse(browserHTML))

var errNotFound = errors.New("document not found")

func (e *Reader) Serve(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := flags.Int("port", 8787, "local TCP port (0 selects a free port)")
	var order []string
	flags.Func("kanban-order", "preferred mixed-board statuses, comma separated", func(value string) error {
		for _, label := range strings.Split(value, ",") {
			label = strings.TrimSpace(label)
			if label == "" || slices.Contains(order, label) {
				return fmt.Errorf("expected distinct nonempty status labels, got %q", label)
			}
			order = append(order, label)
		}
		return nil
	})
	var mappings []string
	flags.Func("kanban-map", "set Kanban bucket and reader badge color with TYPE:STATUS=BUCKET,COLOR (repeatable)", func(value string) error {
		mappings = append(mappings, value)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *port < 0 || *port > 65535 {
		return errors.New("usage: projmo serve [--port 0..65535] [--kanban-order LABEL,LABEL,...] [--kanban-map TYPE:STATUS=BUCKET,COLOR] [--root ./pmo]")
	}
	if _, err := e.Run(false, func() (map[string]any, error) { return e.Status(), nil }); err != nil {
		return err
	}
	if len(order) > 0 {
		stages := mixedStages(e.Config)
		for _, label := range order {
			if stages[label] == nil {
				return fmt.Errorf("--kanban-order: unknown configured status %q", label)
			}
		}
	}
	e.kanbanOrder = order
	styles, err := parseKanbanMap(e.Config, mappings)
	if err != nil {
		return err
	}
	e.kanbanMap = styles
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	defer ln.Close()
	var stop func()
	e.previews, stop = preview.Start(e.Root.Name())
	defer stop()
	if lease, err := e.previews.Advertise(ln.Addr().(*net.TCPAddr).Port); err == nil {
		defer lease.Close()
		e.questions = preview.NewSessions(ln.Addr().(*net.TCPAddr).Port)
		if stopQuestions, err := e.previews.ListenQuestions(e.questions); err == nil {
			defer stopQuestions()
		} else {
			log.Printf("preview questions unavailable: %v", err)
		}
	} else {
		log.Printf("preview discovery unavailable: %v", err)
	}
	host := ln.Addr().String()
	srv := http.Server{Handler: e.Handler(host), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, WriteTimeout: 30 * time.Second}
	fmt.Fprintf(os.Stderr, "%s · %s · http://%s/ (read-only PMO)\n", release.DisplayName, e.Root.Name(), host)
	return srv.Serve(ln)
}

func readerPolicy(diagrams, day bool) string {
	policy := "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; img-src 'self'"
	if diagrams {
		// Only diagram pages need the sandboxed frame and its static images.
		policy += " blob:; frame-src 'self'"
	}
	if day {
		policy += "; connect-src 'self'"
	}
	return policy
}

func (e *Reader) Handler(host string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", readerPolicy(false, false))
		if r.Host != host {
			http.Error(w, "Invalid host", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/previews/q-") {
			e.serveQuestions(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Read only", 405)
			return
		}
		if r.URL.Path == "/local-time.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, localTimeJS)
			return
		}
		if r.URL.Path == "/reader.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, readerJS)
			return
		}
		if r.URL.Path == "/language.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, "const readerMessages = "+readerMessages+";\n"+languageJS)
			return
		}
		if r.URL.Path == "/theme.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, themeJS)
			return
		}
		if r.URL.Path == "/previews" || strings.HasPrefix(r.URL.Path, "/previews/") {
			e.servePreview(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/rendered/") {
			e.renderArchived(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/downloads/") || r.URL.Path == "/image" || strings.HasPrefix(r.URL.Path, "/images/") {
			e.webFile(w, r)
			return
		}
		var page webPage
		refresh := strings.HasPrefix(r.URL.EscapedPath(), "/refresh/")
		_, err := e.Run(refresh, func() (map[string]any, error) {
			// After a full scan, redirect to the canonical list so ordinary
			// navigation and bookmarks keep using incremental updates.
			if refresh {
				target, err := url.ParseRequestURI(strings.TrimPrefix(r.URL.EscapedPath(), "/refresh"))
				if err != nil {
					return nil, errNotFound
				}
				q, err := e.listQuery(target)
				if err != nil {
					return nil, err
				}
				page.Permalink = "/"
				if target.Path != "/" {
					page.Permalink = listPath(q)
				}
				return nil, nil
			}
			q, err := e.pageQuery(r)
			if err != nil {
				return nil, err
			}
			if (q.Get("planned") == "today" && !q.Has("doc")) || q.Has("member_today") {
				// Browser-local dates may differ from the host's calendar day.
				page.Day = r.Header.Get("X-ProjMO-Day")
				if page.Day == "" {
					page.Day = time.Now().Format(time.DateOnly)
				} else if _, err := time.Parse(time.DateOnly, page.Day); err != nil {
					return nil, errNotFound
				}
			}
			return nil, e.fillPage(&page, q)
		})
		if errors.Is(err, errNotFound) {
			http.NotFound(w, r)
			return
		}
		if err == nil && page.Permalink != "" && r.URL.RequestURI() != page.Permalink {
			http.Redirect(w, r, page.Permalink, http.StatusFound)
			return
		}
		var out bytes.Buffer
		if err == nil {
			err = browser.Execute(&out, page)
		}
		if err != nil {
			log.Printf("browser: %v", err)
			http.Error(w, "Could not load the PMO. Check the server log.", 500)
			return
		}
		w.Header().Set("Content-Security-Policy", readerPolicy(page.HasMermaid, page.Day != ""))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(out.Bytes())
	})
}

// An accepted ID survives renames. Keep paths in a separate namespace so
// an unnumbered file named like a record can never shadow that record.
func (e *Reader) documentURL(p, fragment string) string {
	route := "/files/" + p
	if id := e.Accepted[p].ID; id != "" {
		route = "/docs/" + id
	}
	return (&url.URL{Path: route, Fragment: fragment}).String()
}

func (e *Reader) pageQuery(r *http.Request) (url.Values, error) {
	p := r.URL.Path
	if !strings.HasPrefix(p, "/docs/") && !strings.HasPrefix(p, "/files/") {
		return e.listQuery(r.URL)
	}
	var file string
	var memberView string
	var memberToday bool
	switch {
	case strings.HasPrefix(p, "/docs/"):
		id, suffix, _ := strings.Cut(strings.TrimPrefix(p, "/docs/"), "/")
		switch suffix {
		case "":
		case "view/kanban", "view/status", "view/workflow":
			memberView = strings.TrimPrefix(suffix, "view/")
		case "view/today", "planned/today":
			memberToday = true
		case "planned/today/view/kanban", "planned/today/view/status", "planned/today/view/workflow":
			memberToday, memberView = true, strings.TrimPrefix(suffix, "planned/today/view/")
		default:
			return nil, errNotFound
		}
		if id != "" {
			original := id
			id = e.CurrentID(id)
			for name, record := range e.Accepted {
				if record.ID == id || record.ID == original {
					file = name
					break
				}
			}
		}
	case strings.HasPrefix(p, "/files/"):
		file = strings.TrimPrefix(p, "/files/")
	}
	if !document.Source(file) || e.Observed[file].Path == "" {
		return nil, errNotFound
	}

	// Restore the originating list in the breadcrumb without embedding its
	// filters in a shared document URL. Direct visits use the record's catalog.
	q := url.Values{"doc": {file}}
	if from, err := url.Parse(r.Referer()); err == nil && from.Scheme == "http" && from.Host == r.Host {
		if list, err := e.listQuery(from); err == nil && !list.Has("doc") {
			for _, key := range []string{"list", "q", "type", "container", "status_category", "status", "sort", "offset", "view", "folder", "planned"} {
				if list.Has(key) {
					q.Set(key, list.Get(key))
				}
			}
		}
	}
	if memberView != "" || memberToday {
		if !e.Config.Types[e.Accepted[file].Type].Batch || e.Accepted[file].ID == "" {
			return nil, errNotFound
		}
		q.Set("member_view", memberView)
		if memberToday {
			q.Set("member_today", "true")
		}
	}
	return q, nil
}

type statusBadge struct {
	Status, Category string
	cardStyle
}

type webItem struct {
	Priority int64
	Effort   string
	statusBadge
	TypeLabel, State, ID      string
	Folder                    bool
	Title, Path, URL, Excerpt string
	TargetVersion, TargetDate string
}

func batchTargets(d document.Doc) (string, string) {
	version, _ := d.Fields["target_version"].(string)
	date, _ := d.Fields["target_date"].(string)
	return strings.TrimSpace(version), strings.TrimSpace(date)
}

type webBacklink struct {
	URL        string
	References int
}

type categoryLink struct {
	Label, URL string
	Count      int
	Current    bool
}

type catalogEntry struct {
	Grouped                  bool
	Open                     int
	Label, URL, Path, Prefix string
	Count                    int
}

type localActivity struct {
	Entries []reservation.Entry
	Links   map[string]string
	Catalog bool
	Warning string
}

func (e *Reader) activity(path string) localActivity {
	if !e.Managed {
		return localActivity{}
	}
	snap, err := reservation.Inspect(e.Root)
	if err != nil {
		return localActivity{Warning: reservation.Unavailable}
	}
	a := localActivity{Entries: snap.Active, Catalog: path == "", Links: make(map[string]string)}
	if path != "" {
		current := e.ReservationTarget(path)
		a.Entries = snap.For(current)
		for i, entry := range a.Entries {
			// Only link to other documents. Keep the snapshot intact.
			a.Entries[i].Targets = slices.DeleteFunc(slices.Clone(entry.Targets), func(target string) bool {
				return target == current
			})
		}
	}
	for _, entry := range a.Entries {
		for _, target := range entry.Targets {
			// A reservation can outlive a moved or deleted target.
			if d, err := e.Resolve(target); err == nil {
				a.Links[target] = e.documentURL(d.Path, "")
			}
		}
	}
	return a
}

type webPage struct {
	Styles                                                                    statusStyles
	TableTones                                                                string
	HasMermaid                                                                bool
	Activity                                                                  localActivity
	Priority                                                                  int64
	CanSortPriority, CanSortID                                                bool
	Workload                                                                  *planning.WorkloadSummary
	HoursPerDay                                                               float64
	Day                                                                       string
	Plans                                                                     planningPage
	PlannedDate                                                               string
	ShowTargetVersion, ShowTargetDate                                         bool
	Batch                                                                     bool
	Members, MemberOf                                                         []planning.BatchMember
	TaskCount, OpenTasks, ClosedTasks, UnclassifiedTasks                      int
	Categories                                                                []categoryLink
	SelectedBadge                                                             statusBadge
	Category, FormURL                                                         string
	FlatURL, FoldersURL, RootURL                                              string
	ByFolder                                                                  bool
	Crumbs                                                                    []webItem
	FileText, ImageURL, DownloadURL, RenderedURL                              string
	HasSource                                                                 bool
	Preview                                                                   *previewPage
	PreviewImages                                                             map[string][]byte
	Project, Query, Type, Container, Status, State, Previous, Next, Permalink string
	Home                                                                      bool
	Count                                                                     int
	ListTitle, ListURL, ClearURL, Sort                                        string
	Types, Statuses                                                           map[string]string
	Catalog, Fallbacks                                                        []catalogEntry
	Items                                                                     []webItem
	Selected                                                                  document.Doc
	Body                                                                      htmltmpl.HTML
	Outline                                                                   []webItem
	Backlinks                                                                 map[string]webBacklink
	History                                                                   []map[string]any
}

func (e *Reader) fillPage(v *webPage, q url.Values) error {
	root := e.Root.Name()
	v.Project = filepath.Base(root)
	if v.Project == "pmo" {
		v.Project = filepath.Base(filepath.Dir(root))
	}
	v.Count = len(e.Observed)
	v.Query = strings.TrimSpace(q.Get("q"))
	v.Type = q.Get("type")
	v.Container = q.Get("container")
	v.Status = q.Get("status")
	v.Category = q.Get("status_category")
	v.Home = v.Category == "" && !q.Has("doc") && !q.Has("list") && !q.Has("q") && v.Type == "" && v.Container == "" && v.Status == "" && !q.Has("offset")
	v.Types = map[string]string{}
	v.Statuses = map[string]string{}
	if v.Status != "" {
		// Keep the active filter visible if the last matching item changed.
		v.Statuses[v.Status] = v.Status
	}
	counts := map[string]int{}
	opened := map[string]int{}
	batchList := !q.Has("doc") && e.Config.Types[v.Type].Batch
	for p := range e.Observed {
		d := e.Document(p)
		// Keep the same columns across filters, folders and pages of a catalog.
		if batchList && d.Type == v.Type && d.ID != "" {
			version, date := batchTargets(d)
			v.ShowTargetVersion = v.ShowTargetVersion || version != ""
			v.ShowTargetDate = v.ShowTargetDate || date != ""
		}
		if d.Type != "" {
			v.Types[d.Type] = d.Type
			counts["type="+d.Type]++
			if v.Home && e.Config.StatusCategory(d) == "open" {
				opened[d.Type]++
			}
		}
		if d.Container != "" {
			counts["container="+d.Container]++
		}
		if d.Status != "" && (v.Type == "" || v.Type == d.Type) && (v.Container == "" || v.Container == d.Container) {
			v.Statuses[d.Status] = d.Status
		}
	}
	for _, group := range []struct {
		param   string
		defs    map[string]catalog.Definition
		entries *[]catalogEntry
	}{
		{"type", e.Config.Types, &v.Catalog}, {"container", e.Config.Fallbacks, &v.Fallbacks},
	} {
		for _, key := range slices.Sorted(maps.Keys(group.defs)) {
			def := group.defs[key]
			label := def.Label
			if label == "" {
				label = strings.ToUpper(key[:1]) + strings.ReplaceAll(key[1:], "_", " ")
			}
			if group.param == "type" {
				v.Types[key] = label
			}
			selector := group.param + "=" + key
			entry := catalogEntry{Grouped: def.Statuses.Groups != nil, Open: opened[key], Label: label, URL: listPath(url.Values{group.param: {key}}), Path: def.Placement(), Count: counts[selector]}
			if def.ID != nil {
				entry.Prefix = def.ID.Prefix
			}
			*group.entries = append(*group.entries, entry)
		}
	}
	if v.Home {
		v.Activity = e.activity("")
		return nil
	}
	selected := q.Get("doc")
	q.Del("doc")
	memberView := q.Get("member_view")
	q.Del("member_view")
	q.Del("member_today")
	if selected != "" {
		d, err := e.Resolve(selected)
		if err != nil {
			return errNotFound
		}
		v.Selected = d
		v.Activity = e.activity(d.Path)
		v.Priority = e.Config.Priority(d)
		v.Styles = e.kanbanMap
		v.SelectedBadge = v.Styles.Badge(d.Type, d.Status, e.Config.StatusCategory(d))
		if len(q) == 0 {
			if _, ok := e.Config.Types[d.Type]; ok {
				v.Type = d.Type
				q.Set("type", d.Type)
			} else if d.Container != "" {
				v.Container = d.Container
				q.Set("container", d.Container)
			}
			if def := e.listDefinition(q); def.Nested() && def.ID == nil {
				if dir, ok := strings.CutPrefix(path.Dir(d.Path), def.Directory()+"/"); ok {
					q.Set("folder", dir)
				}
			}
		}
	}
	v.ListTitle = "All files"
	v.ClearURL = listPath(url.Values{"type": {v.Type}, "container": {v.Container}})
	for _, entries := range [][]catalogEntry{v.Catalog, v.Fallbacks} {
		for _, entry := range entries {
			if entry.URL == v.ClearURL {
				v.ListTitle = entry.Label
				v.ClearURL = entry.URL
			}
		}
	}
	if v.Type == "" && v.Container == "" {
		q.Set("list", "all")
	}
	folder := e.folderNavigation(v, q)
	v.ListURL = listPath(q)
	if selected != "" {
		if err := e.fillDocument(v); err != nil {
			return err
		}
		v.PlannedDate = planning.PlannedDate(v.Selected)
		if v.Batch {
			e.memberPlans(v, memberView)
			if err := e.itemEffort(v); err != nil {
				return err
			}
		}
		return nil
	}
	v.Plans = listPlans(q)
	v.Permalink = v.ListURL
	v.CanSortPriority = e.Config.CanSortPriority(v.Type, v.Container)
	v.CanSortID = e.canSortID(q)
	v.Sort = q.Get("sort")
	if v.Sort == "" && v.CanSortID && (v.Type != "" || v.Plans.View != "") {
		v.Sort = "id-desc"
	}
	clear := maps.Clone(q)
	for _, k := range []string{"status", "q", "offset"} {
		clear.Del(k)
	}
	v.FormURL = listPath(clear)
	clear.Del("status_category")
	clear.Del("planned")
	v.ClearURL = listPath(clear)
	var totals engine.CategoryCounts
	const size = listSize
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(0, min(offset, v.Count))
	a := engine.SearchArgs{StatusCategory: v.Category, Query: v.Query, Type: v.Type, Container: v.Container, Status: v.Status, Limit: size + 1, Offset: offset, WholeScope: v.Plans.View != ""}
	a.PlannedDate = v.Day
	switch v.Category {
	case "tracked", "all":
		a.StatusCategory = ""
		a.TrackedOnly = v.Category == "tracked"
	}
	rows, err := e.SearchIn(a, v.Sort, folder, &totals)
	// A previously mixed scope can become entirely untracked after a
	// search or folder change. There is then no Tracked tab to clear.
	if err == nil && a.TrackedOnly && totals.All > 0 && totals.Tracked == 0 {
		a.TrackedOnly = false
		rows, err = e.SearchIn(a, v.Sort, folder, nil)
	}
	if err != nil {
		return err
	}
	v.Categories = categoryLinks(q, totals, e.hasCategories(q))
	// A board already contains all matching descendants. Apply its default
	// only after counting them so a board without statuses still works.
	defaultTracked := a.WholeScope && v.Category == "" && totals.Mixed()
	if offset > 0 {
		q.Set("offset", strconv.Itoa(max(0, offset-size)))
		v.Previous = listPath(q)
	}
	if !a.WholeScope && len(rows) > size {
		q.Set("offset", strconv.Itoa(offset+size))
		v.Next = listPath(q)
		rows = rows[:size]
	}
	for _, row := range rows {
		if name, ok := row["folder"].(string); ok {
			child := maps.Clone(q)
			child.Del("offset")
			child.Del("view")
			child.Set("folder", path.Join(q.Get("folder"), name))
			count := fmt.Sprintf("%d files", row["count"])
			if row["count"] == 1 {
				count = "1 file"
			}
			v.Items = append(v.Items, webItem{Title: name, Folder: true, Path: count, URL: listPath(child)})
			continue
		}
		p := row["path"].(string)
		d := e.Document(p)
		if a.WholeScope {
			if defaultTracked && d.Status == "" {
				continue
			}
			e.addPlanningItem(v, d, e.State(p))
			continue
		}
		title := d.Title
		if title == "" {
			title = path.Base(p)
		}
		item := webItem{Priority: e.Config.Priority(d), Title: title, Path: p, URL: e.documentURL(p, ""), statusBadge: e.kanbanMap.Badge(d.Type, d.Status, row["status_category"].(string)), Excerpt: row["excerpt"].(string)}
		if batchList && d.ID != "" {
			item.TargetVersion, item.TargetDate = batchTargets(d)
		}
		v.Items = append(v.Items, item)
	}
	if err := e.itemEffort(v); err != nil {
		return err
	}
	if v.Plans.View != "" {
		e.kanban(v)
	}
	return nil
}

// Keep the list and board compact. The document breaks down shared work
// and missing values, using the very same selection as the workload tool.
func (e *Reader) itemEffort(v *webPage) error {
	if len(v.Items) == 0 || e.Config.Schema() < 5 {
		return nil
	}
	idx := e.EffortIndex()
	for i := range v.Items {
		item := &v.Items[i]
		d := e.Accepted[item.Path]
		def := e.Config.Types[d.Type]
		if item.Folder || d.ID == "" || (!def.Task && !def.Batch) {
			continue
		}
		s, err := idx.Summarize([]string{d.ID})
		if err != nil {
			return err
		}
		if len(s.Contributions) == 0 {
			continue
		}
		parts := []string{}
		for _, m := range []struct {
			label  string
			amount planning.Amount
		}{{"estimated", s.Estimate}, {"spent", s.Spent}, {"remaining", s.Remaining}} {
			if m.amount.Known > 0 {
				value := m.amount.Minutes.Hours()
				if m.amount.Unknown > 0 {
					value += " known"
				}
				parts = append(parts, value+" "+m.label)
			}
		}
		if s.Estimate.Unknown > 0 {
			if s.Estimate.Unknown == 1 && len(s.Contributions) == 1 {
				parts = append(parts, "Unestimated")
			} else {
				parts = append(parts, fmt.Sprintf("%d unestimated", s.Estimate.Unknown))
			}
		}
		if s.Demand.Approximate > 0 {
			parts = append(parts, s.Demand.CombinedMinutes.Hours()+" demand incl. approximations")
		}
		if s.Demand.Exhausted > 0 {
			parts = append(parts, "Revised forecast needed")
		}
		if len(s.Pending) > 0 {
			parts = append(parts, "last accepted")
		}
		item.Effort = strings.Join(parts, " · ")
	}
	return nil
}

func (e *Reader) fillDocument(v *webPage) error {
	d := v.Selected
	v.State = e.State(d.Path)
	v.Permalink = e.documentURL(d.Path, "")
	history, err := e.History(engine.PathArgs{Path: d.Path})
	if err != nil {
		return err
	}
	v.History = history["events"].([]map[string]any)
	related, err := e.Related(engine.PathArgs{Path: d.Path})
	if err != nil {
		return err
	}
	v.Workload, _ = related["workload"].(*planning.WorkloadSummary)
	v.HoursPerDay = e.Config.EffortRules().HoursPerDay
	v.Members, v.Batch = related["members"].([]planning.BatchMember)
	v.MemberOf, _ = related["member_of"].([]planning.BatchMember)
	// Group only for display. MCP clients need each individual reference.
	v.Backlinks = make(map[string]webBacklink)
	for _, link := range related["backlinks"].([]map[string]any) {
		p := link["path"].(string)
		source := v.Backlinks[p]
		if source.References == 0 {
			source.URL = e.documentURL(p, "")
		}
		source.References++
		v.Backlinks[p] = source
	}
	body, err := e.Body(d.Path)
	if err != nil {
		return err
	}
	if d.Markdown() {
		if err := e.renderMarkdown(v, []byte(body)); err != nil {
			return err
		}
		if strings.Contains(string(v.Body), "<table>") {
			v.TableTones, err = e.kanbanMap.tableTones(e.Config)
		}
		return err
	}
	v.DownloadURL = (&url.URL{Path: "/downloads/" + d.Path}).String()
	if document.ImageType(d.Path) != "" {
		v.ImageURL = (&url.URL{Path: "/images/" + d.Path}).String()
	}
	if document.HasSource(d, body) {
		v.FileText, v.HasSource = body, true
		if htmlFile(d.Path) {
			v.RenderedURL = (&url.URL{Path: "/rendered/" + d.Path}).String()
		}
	}
	return nil
}

// Render only Goldmark's safe output. Route document links back through
// the inventory instead of exposing the PMO as a static file server.
func (e *Reader) renderMarkdown(v *webPage, src []byte) error {
	return e.markdownFragment(v, src, "")
}

func (e *Reader) markdownFragment(v *webPage, src []byte, prefix string) error {
	if match := document.FrontMatter.FindIndex(src); v.Preview == nil && match != nil {
		src = src[match[1]:]
	}
	md := goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList))
	tree := md.Parser().Parse(text.NewReader(src))
	used := map[string]int{}
	var unsupported []ast.Node
	err := ast.Walk(tree, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.FencedCodeBlock:
			if bytes.Equal(t.Language(src), []byte("mermaid")) {
				v.HasMermaid = true
			}
		case *ast.Heading:
			name := string(t.Text(src))
			id := prefix + document.Slug(name)
			used[id]++
			if used[id] > 1 {
				id += fmt.Sprintf("-%d", used[id]-1)
			}
			t.SetAttributeString("id", []byte(id))
			if t.Level > 1 {
				v.Outline = append(v.Outline, webItem{Title: name, URL: "#" + url.PathEscape(id)})
			}
		case *ast.Image:
			if v.Preview != nil {
				name := string(t.Destination)
				t.Destination = nil
				if _, ok := v.PreviewImages[name]; ok && preview.AssetPattern.MatchString(name) {
					if v.Preview.Interactive {
						t.SetAttributeString("data-asset", []byte(name))
						break
					}
					t.Destination = []byte(fmt.Sprintf("/previews/%s/assets/%d/%s", v.Preview.Item.ID, v.Preview.Item.Revision, name))
				}
				break
			}
			u, err := url.Parse(string(t.Destination))
			t.Destination = nil
			if err == nil && u.Scheme == "" && u.Host == "" && !path.IsAbs(u.Path) && u.Path != "" {
				target := path.Join(path.Dir(v.Selected.Path), u.Path)
				if document.Source(target) && document.ImageType(target) != "" {
					t.Destination = []byte((&url.URL{Path: "/images/" + target}).String())
				}
			}
		case *ast.AutoLink:
			if v.Preview != nil && !previewExternalLink(t, t.URL(src)) {
				unsupported = append(unsupported, t)
			}
		case *ast.Link:
			if v.Preview != nil {
				if bytes.HasPrefix(t.Destination, []byte("#")) {
					t.Destination = []byte("#" + prefix + string(t.Destination[1:]))
				} else if !previewExternalLink(t, t.Destination) {
					unsupported = append(unsupported, t)
				}
				break
			}
			u, err := url.Parse(string(t.Destination))
			if err != nil || u.Host != "" || u.Scheme != "" || path.IsAbs(u.Path) {
				if err != nil || u.Scheme != "https" && u.Scheme != "http" {
					t.Destination = nil
				}
				break
			}
			if u.Path != "" {
				target := path.Join(path.Dir(v.Selected.Path), u.Path)
				if document.Source(target) {
					t.Destination = []byte(e.documentURL(target, u.Fragment))
				} else {
					t.Destination = nil
				}
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return err
	}
	// Unwrap after walking so formatting, images and adjacent links are
	// visited normally, even when the surrounding link is unsupported.
	for _, link := range unsupported {
		parent := link.Parent()
		if auto, ok := link.(*ast.AutoLink); ok {
			parent.ReplaceChild(parent, link, ast.NewString(auto.Label(src)))
			continue
		}
		for link.FirstChild() != nil {
			child := link.FirstChild()
			link.RemoveChild(link, child)
			parent.InsertBefore(parent, link, child)
		}
		parent.RemoveChild(parent, link)
	}
	var b bytes.Buffer
	if err = md.Renderer().Render(&b, src, tree); err != nil {
		return err
	}
	v.Body = htmltmpl.HTML(b.String())
	return nil
}

// Resolve Markdown references as Goldmark does, before URL escaping can
// turn malformed percent escapes into valid ones.
func previewExternalLink(link ast.Node, destination []byte) bool {
	if link.Kind() == ast.KindLink {
		destination = util.UnescapePunctuations(destination)
		destination = util.ResolveNumericReferences(destination)
		destination = util.ResolveEntityNames(destination)
	}
	u, err := url.Parse(string(destination))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return false
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
	}
	link.SetAttributeString("target", []byte("_blank"))
	link.SetAttributeString("rel", []byte("noopener noreferrer"))
	return true
}

// Only serve inventory files. Check signatures before displaying inline.
func (e *Reader) webFile(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/images/")
	downloadPath, download := strings.CutPrefix(r.URL.Path, "/downloads/")
	if download {
		p = downloadPath
	}
	if r.URL.Path == "/image" {
		p = r.URL.Query().Get("path")
	}
	mime := document.ImageType(p)
	if !download && mime == "" || !document.Source(p) {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/image" {
		http.Redirect(w, r, (&url.URL{Path: "/images/" + p}).String(), http.StatusFound)
		return
	}
	var f *os.File
	_, err := e.Run(false, func() (map[string]any, error) {
		if _, ok := e.Observed[p]; !ok || e.SafeDirectory(path.Dir(p)) != nil {
			return nil, errNotFound
		}
		info, err := e.Root.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errNotFound
		}
		f, err = e.Root.Open(p)
		return nil, err
	})
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if download {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mimepkg.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
		io.Copy(w, f)
		return
	}
	var header [512]byte
	n, _ := f.ReadAt(header[:], 0)
	if http.DetectContentType(header[:n]) != mime {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	io.Copy(w, f)
}
