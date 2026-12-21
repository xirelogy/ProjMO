package web

import (
	"maps"
	"net/url"
	"path"
	"strconv"
	"strings"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/engine"
)

const listSize = 25

// A list has a scope and optional filters in a consistent, shareable order.
// Encode individual segments so a slash in a search term remains data.
func listPath(q url.Values) string {
	base := "/all"
	if key := q.Get("type"); key != "" {
		base = "/catalog/" + url.PathEscape(key)
	} else if key := q.Get("container"); key != "" {
		base = "/containers/" + url.PathEscape(key)
	}
	for _, f := range []struct{ key, part string }{{"status_category", "category"}, {"status", "status"}, {"q", "search"}, {"sort", "sort"}, {"planned", "planned"}, {"view", "view"}} {
		if v := q.Get(f.key); v != "" {
			// Browsers normalize dot segments before sending the request.
			if v == "." || v == ".." || strings.HasPrefix(v, "~") {
				v = "~" + v
			}
			base += "/" + f.part + "/" + url.PathEscape(v)
		}
	}
	if offset, err := strconv.Atoi(q.Get("offset")); err == nil && offset >= listSize {
		base += "/page/" + strconv.Itoa(offset/listSize+1)
	}
	if dir := q.Get("folder"); dir != "" {
		base += "/folders/" + (&url.URL{Path: dir}).EscapedPath()
	}
	return base
}

func (e *Reader) listQuery(u *url.URL) (url.Values, error) {
	q := url.Values{}
	if u.Path == "/" {
		q = u.Query()
		if q.Has("doc") {
			return q, nil
		}
	} else {
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(u.EscapedPath(), "/"), "/"), "/")
		q.Set("list", "all")
		switch parts[0] {
		case "all":
		case "catalog", "containers":
			if len(parts) < 2 {
				return nil, errNotFound
			}
			key, err := url.PathUnescape(parts[1])
			if err != nil || key == "" {
				return nil, errNotFound
			}
			if parts[0] == "catalog" {
				q.Set("type", key)
			} else {
				q.Set("container", key)
			}
			parts = parts[1:]
		default:
			return nil, errNotFound
		}
		for parts = parts[1:]; len(parts) > 0; parts = parts[2:] {
			if len(parts) < 2 {
				return nil, errNotFound
			}
			v, err := url.PathUnescape(parts[1])
			if err != nil || v == "" {
				return nil, errNotFound
			}
			switch parts[0] {
			case "category":
				q.Set("status_category", v)
			case "status":
				q.Set("status", strings.TrimPrefix(v, "~"))
			case "search":
				q.Set("q", strings.TrimPrefix(v, "~"))
			case "sort":
				q.Set("sort", v)
			case "planned":
				q.Set("planned", v)
			case "view":
				q.Set("view", v)
			case "folders":
				dir, err := url.PathUnescape(strings.Join(parts[1:], "/"))
				if err != nil || !document.Source(dir) {
					return nil, errNotFound
				}
				q.Set("folder", dir)
				parts = parts[:2]
			case "page":
				page, err := strconv.Atoi(v)
				if err != nil || page < 1 || page > len(e.Observed)/listSize+1 {
					return nil, errNotFound
				}
				q.Set("offset", strconv.Itoa((page-1)*listSize))
			default:
				return nil, errNotFound
			}
		}
		// Plain HTML forms submit a GET. Redirect to the same URL as a bookmark.
		form := u.Query()
		for _, key := range []string{"status_category", "status", "q", "sort"} {
			if form.Has(key) {
				q.Set(key, form.Get(key))
				q.Del("offset")
			}
		}
	}
	for _, ev := range e.Events {
		c := ev.CatalogChange
		if c == nil || c.Target == "" {
			continue
		}
		if c.Kind == "type" && q.Get("type") == c.Key {
			if _, active := e.Config.Types[c.Key]; !active {
				q.Set("type", c.Target)
			}
		} else if _, merged := c.Sources[q.Get("container")]; merged {
			if _, active := e.Config.Fallbacks[q.Get("container")]; !active {
				q.Set("container", c.Target)
			}
		} else if c.Kind == "fallback" && q.Get("container") == c.Key {
			if _, active := e.Config.Fallbacks[c.Key]; !active {
				q.Set("container", c.Target)
			}
		}
	}
	if typ, container := q.Get("type"), q.Get("container"); typ != "" {
		if _, ok := e.Config.Types[typ]; !ok || container != "" {
			return nil, errNotFound
		}
	} else if container != "" {
		if _, ok := e.Config.Fallbacks[container]; !ok {
			return nil, errNotFound
		}
	}
	if category := q.Get("status_category"); category != "" && category != "all" && category != "tracked" && (!catalog.ValidStatusCategory(category) || !e.hasCategories(q)) {
		return nil, errNotFound
	}
	if q.Get("view") == "today" { // Bookmarks from the original daily card view.
		q.Del("view")
		q.Set("planned", "today")
	}
	if q.Has("planned") && q.Get("planned") != "today" {
		return nil, errNotFound
	}
	if q.Get("view") == "kanban" {
		if q.Has("folder") && (!e.listDefinition(q).Nested() || !document.Source(q.Get("folder"))) {
			return nil, errNotFound
		}
		q.Del("offset")
	} else if q.Has("view") || q.Has("folder") {
		def := e.listDefinition(q)
		view := q.Get("view")
		dir := q.Get("folder")
		if !def.Nested() || view != "" && view != "flat" && view != "folders" || dir != "" && (!document.Source(dir) || view == "flat") {
			return nil, errNotFound
		}
		if dir != "" {
			q.Del("view")
		}
	}
	if order := q.Get("sort"); order == "priority" {
		if !e.Config.CanSortPriority(q.Get("type"), q.Get("container")) {
			return nil, errNotFound
		}
	} else if order != "" {
		if !e.canSortID(q) {
			return nil, errNotFound
		}
		switch order {
		case "id-desc":
			if q.Get("type") != "" {
				q.Del("sort")
			}
		case "id-asc", "path":
		default:
			return nil, errNotFound
		}
	}
	return q, nil
}

func (e *Reader) canSortID(q url.Values) bool {
	if q.Get("type") != "" || q.Get("container") != "" {
		return e.listDefinition(q).ID != nil
	}
	for _, def := range e.Config.Types {
		if def.ID != nil {
			return true
		}
	}
	return false
}

func (e *Reader) listDefinition(q url.Values) catalog.Definition {
	if k := q.Get("type"); k != "" {
		return e.Config.Types[k]
	}
	return e.Config.Fallbacks[q.Get("container")]
}

func (e *Reader) folderNavigation(v *webPage, q url.Values) string {
	def := e.listDefinition(q)
	if !def.Nested() {
		return ""
	}
	dir := q.Get("folder")
	root := def.Directory()
	plan := q.Get("view") == "kanban"
	if plan && dir == "" {
		return ""
	}
	folders := dir != "" || q.Get("view") == "folders"
	if q.Get("view") == "" && def.ID == nil {
		for p := range e.Observed {
			d := e.Document(p)
			if d.Type == v.Type && d.Container == v.Container && path.Dir(p) != root {
				folders = true
				break
			}
		}
	}
	target := maps.Clone(q)
	target.Del("folder")
	target.Del("offset")
	if !folders {
		target.Set("view", "folders")
		v.ToggleURL, v.ToggleLabel = listPath(target), "Browse folders"
		return ""
	}
	if plan {
		v.RootURL = listPath(target)
	} else {
		target.Set("view", "flat")
		v.ToggleURL, v.ToggleLabel = listPath(target), "Flat list"
		target.Set("view", "folders")
		v.RootURL = listPath(target)
		target.Del("view")
	}
	if dir != "" {
		for _, segment := range strings.Split(dir, "/") {
			target.Set("folder", path.Join(target.Get("folder"), segment))
			if target.Get("folder") == dir && q.Has("offset") {
				target.Set("offset", q.Get("offset"))
			}
			v.Crumbs = append(v.Crumbs, webItem{Title: segment, URL: listPath(target)})
		}
	}
	return path.Join(root, dir)
}

func (e *Reader) hasCategories(q url.Values) bool {
	if q.Get("container") != "" {
		return false
	}
	if key := q.Get("type"); key != "" {
		return e.Config.Types[key].Statuses.Groups != nil
	}
	for _, d := range e.Config.Types {
		if d.Statuses.Groups != nil {
			return true
		}
	}
	return false
}

// Keep a missing category out of links so a change of view can use its own
// default. An explicit All must survive the same transition and a refresh.
func categoryLinks(q url.Values, counts engine.CategoryCounts, grouped bool) []categoryLink {
	if !grouped && !counts.Mixed() {
		return nil
	}
	current := q.Get("status_category")
	if current == "" && q.Get("view") == "kanban" && counts.Mixed() {
		current = "tracked"
	}
	if current == "" || current == "tracked" && !counts.Mixed() {
		current = "all"
	}
	var links []categoryLink
	target := maps.Clone(q)
	target.Del("offset")
	add := func(key, label string, count int) {
		target.Set("status_category", key)
		links = append(links, categoryLink{Label: label, URL: listPath(target), Count: count, Current: current == key})
	}
	if grouped {
		add("open", "Open", counts.Open)
		add("closed", "Closed", counts.Closed)
	}
	if counts.Mixed() {
		add("tracked", "Tracked", counts.Tracked)
	}
	add("all", "All", counts.All)
	return links
}
