package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"projmo/internal/catalog"
	"projmo/internal/engine"
	"projmo/internal/mcpserver"
	"projmo/internal/planning"
	"projmo/internal/release"
	"projmo/internal/web"
)

func CatalogFlags(args []string) (engine.CatalogArgs, error) {
	a := engine.CatalogArgs{}
	if len(args) == 0 || slices.Equal(args, []string{"list"}) {
		return a, nil
	}
	if args[0] == "effort" {
		rules := planning.DefaultEffortRules()
		f := flag.NewFlagSet("catalog effort", flag.ContinueOnError)
		f.Float64Var(&rules.HoursPerDay, "hours-per-day", rules.HoursPerDay, "engineering hours per day")
		f.IntVar(&rules.RoundingMinutes, "rounding-minutes", rules.RoundingMinutes, "estimate increment in minutes")
		f.StringVar(&rules.Rounding, "rounding", rules.Rounding, "up or nearest")
		if err := f.Parse(args[1:]); err != nil {
			return a, err
		}
		if f.NArg() != 0 || f.NFlag() != 3 {
			return a, errors.New("catalog effort requires --hours-per-day, --rounding-minutes and --rounding")
		}
		return engine.CatalogArgs{Action: "effort", Effort: &rules}, nil
	}
	if len(args) < 3 {
		return a, errors.New(usage)
	}
	a.Action = args[0]
	a.Kind = args[1]
	a.Key = args[2]
	if a.Action == "show" {
		return a, nil
	}
	d := catalog.Definition{}
	f := flag.NewFlagSet("catalog", flag.ContinueOnError)
	if a.Migration() {
		if a.Action == "consolidate" {
			f.Func("sources", "comma-separated source keys", func(v string) error { a.Sources = strings.Split(v, ","); return nil })
			f.Func("root-dir", "new fallback root", func(v string) error { a.Definition = &catalog.Definition{Root: v}; return nil })
		}
		f.StringVar(&a.Target, "target", "", "destination key")
		f.StringVar(&a.Plan, "apply", "", "reviewed plan ID")
		f.StringVar(&a.Request, "request-id", "", "unique request ID")
		f.StringVar(&a.Reason, "reason", "", "reason for applying")
		mapping := f.String("map", "", "old=new ID pairs, comma separated")
		documents := f.String("documents", "", "JSON object of revised Markdown by original path")
		if err := f.Parse(args[3:]); err != nil {
			return a, err
		}
		if f.NArg() != 0 {
			return a, errors.New(usage)
		}
		if *mapping != "" {
			a.Mapping = map[string]string{}
			for _, pair := range strings.Split(*mapping, ",") {
				old, id, ok := strings.Cut(pair, "=")
				if !ok || old == "" || id == "" || a.Mapping[old] != "" {
					return a, fmt.Errorf("invalid or duplicate mapping %q", pair)
				}
				a.Mapping[old] = id
			}
		}
		if *documents != "" {
			b, err := os.ReadFile(*documents)
			if err != nil {
				return a, err
			}
			if err := json.Unmarshal(b, &a.Documents); err != nil {
				return a, err
			}
		}
		return a, nil
	}
	f.StringVar(&d.Path, "path", "", "legacy path template")
	f.StringVar(&d.Root, "root-dir", "", "relative catalog root")
	f.StringVar(&d.Template, "template", "", "suggested filename with {slug}")
	nested := f.Bool("recursive", true, "include subdirectories")
	f.StringVar(&d.Label, "label", "", "display label")
	f.BoolVar(&d.Default, "default", false, "default fallback")
	f.BoolVar(&d.Task, "task", false, "numbered task with effort tracking")
	f.BoolVar(&d.Batch, "batch", false, "numbered batch with member IDs")
	prefix := f.String("prefix", "", "number prefix")
	digits := f.Int("digits", 3, "minimum digits")
	req := f.String("required", "", "comma-separated required fields")
	statuses := f.String("statuses", "", "comma-separated statuses")
	for _, category := range []string{"open", "closed"} {
		f.Func(category+"-statuses", "comma-separated "+category+" statuses", func(raw string) error {
			if d.Statuses.Groups == nil {
				d.Statuses.Groups = map[string][]string{}
			}
			if _, ok := d.Statuses.Groups[category]; ok {
				return fmt.Errorf("repeated %s statuses", category)
			}
			d.Statuses.Groups[category] = strings.Split(raw, ",")
			return nil
		})
	}
	if err := f.Parse(args[3:]); err != nil {
		return a, err
	}
	if f.NArg() > 0 {
		return a, errors.New(usage)
	}
	f.Visit(func(v *flag.Flag) {
		if v.Name == "recursive" {
			d.Recursive = nested
		}
	})
	if *prefix != "" {
		d.ID = &catalog.Number{Prefix: *prefix, Digits: *digits}
	}
	if *req != "" {
		d.Required = strings.Split(*req, ",")
	}
	if *statuses != "" {
		d.Statuses.Flat = strings.Split(*statuses, ",")
	}
	if err := d.Statuses.Validate(); err != nil {
		return a, err
	}
	a.Definition = &d
	return a, nil
}

func Run(args []string) error {
	dir := "./pmo"
	for i := 0; i < len(args); {
		if args[i] == "--root" && i+1 < len(args) {
			dir = args[i+1]
			args = slices.Delete(args, i, i+2)
		} else if strings.HasPrefix(args[i], "--root=") {
			dir = strings.TrimPrefix(args[i], "--root=")
			args = slices.Delete(args, i, i+1)
		} else {
			i++
		}
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(usage)
		return nil
	}
	cmd := args[0]
	ranges := cmd == "upgrade" && len(args) == 2 && args[1] == "--effort-ranges"
	if !ranges && cmd != "catalog" && cmd != "serve" && cmd != "use" && len(args) > 1 {
		return errors.New(usage)
	}
	switch cmd {
	case "version", "--version":
		return json.NewEncoder(os.Stdout).Encode(release.Info())
	case "versions", "install", "use":
		return release.Command(args)
	}
	if cmd == "init" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	e, err := engine.OpenFor(dir, cmd == "check")
	if err != nil {
		return err
	}
	defer e.Close()
	if cmd == "mcp" {
		return mcpserver.New(e).Serve()
	}
	if cmd == "serve" {
		return web.New(e).Serve(args[1:])
	}
	var request engine.CatalogArgs
	if cmd == "catalog" {
		request, err = CatalogFlags(args[1:])
		if err != nil {
			return err
		}
	}
	result, err := e.RunWithPlan(cmd == "check" || cmd == "sync", request.Plan, func() (map[string]any, error) {
		switch cmd {
		case "init":
			return e.Init()
		case "catalog":
			return e.Catalog(request)
		case "upgrade":
			if ranges {
				return e.EnableEffortRanges()
			}
			return e.Upgrade()
		case "status":
			return e.Status(), nil
		case "check", "sync":
			return e.Check(cmd == "sync")
		}
		return nil, errors.New(usage)
	})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}
