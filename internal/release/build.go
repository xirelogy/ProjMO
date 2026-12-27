package release

import "runtime"

const DisplayName = "ProjMO"

const ProjectSchema = 7

const SQLiteSchema = 2

// Set by the release build. Ordinary go builds stay identifiable as development builds.
var Version = "0.1.10-dev"

var commit = "unknown"

var sourceDigest = ""

func Info() map[string]any {
	return map[string]any{"version": Version, "commit": commit, "source_sha256": sourceDigest,
		"platform": runtime.GOOS + "/" + runtime.GOARCH, "go": runtime.Version(),
		"pmo_schema": ProjectSchema, "sqlite_schema": SQLiteSchema}
}
