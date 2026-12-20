package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"gopkg.in/yaml.v3"

	"projmo/internal/release"
)

const ConfigFile = ".projmo/project.yaml"
const PortableSchema = 6
const RangeSchema = 7

// Version the durable file separately from the MCP catalog payload.
type File struct {
	Schema int `yaml:"schema_version"`
	Config `yaml:",inline"`
}

func StorageSchema(c Config, portable, ranges bool) int {
	if portable && ranges {
		return RangeSchema
	}
	if portable {
		return PortableSchema
	}
	return c.Schema()
}

func Encode(c Config, portable, ranges bool) ([]byte, error) {
	return yaml.Marshal(File{Schema: StorageSchema(c, portable, ranges), Config: c})
}

// Load returns schema zero for folders that have no project configuration.
func Load(root *os.Root) (File, error) {
	b, err := root.ReadFile(ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := root.Stat(".projmo/events"); err == nil {
			return File{}, errors.New("missing project.yaml in managed PMO, restore it before proceeding")
		}
		return File{}, nil
	}
	if err != nil {
		return File{}, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	// The original unversioned catalog used schema 1.
	file := File{Schema: 1}
	if err := dec.Decode(&file); err != nil {
		return File{}, err
	}
	if file.Schema < 1 || file.Schema > release.ProjectSchema {
		return File{}, fmt.Errorf("unsupported PMO schema %d (this build supports %d), use a compatible %s release", file.Schema, release.ProjectSchema, release.DisplayName)
	}
	if file.Config.Schema() == 5 && file.Schema < 5 {
		return File{}, errors.New("effort tracking requires PMO schema 5")
	}
	return file, file.Config.Validate()
}
