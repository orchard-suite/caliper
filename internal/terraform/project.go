package terraform

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ProjectFile is the name of the infra tool's file: one Terraform root it
// applies, and the name the catalog gives that root.
const ProjectFile = "infra.yaml"

// Project is one infra.yaml.
type Project struct {
	// Dir is its folder, from the repository's root.
	Dir string
	// Service is the root's name in the catalog, or nothing when the file
	// leaves it to the folder.
	Service string
	// Vars is the file of variables every environment shares, from the
	// repository's root. It sits in the root's own Terraform.
	Vars string
	// States are where the root's state is kept, one for each environment.
	States []State
}

// ReadProject reads an infra.yaml. It answers false for another tool's file
// of the same name, which lacks what the infra tool asks of each of its own.
func ReadProject(file string, text []byte) (Project, bool, error) {
	var vars struct {
		Vars map[string]string `yaml:"vars"`
	}
	// A file whose vars are no such map is another tool's.
	if err := yaml.Unmarshal(text, &vars); err != nil {
		var any map[string]any
		if yaml.Unmarshal(text, &any) == nil {
			return Project{}, false, nil
		}
		return Project{}, false, fmt.Errorf("%s: %w", file, err)
	}
	var f struct {
		Version      any `yaml:"version"`
		Environments map[string]struct {
			StateContainer string `yaml:"state_container"`
		} `yaml:"environments"`
		Config struct {
			Terraform struct {
				BuildContext string `yaml:"build_context"`
				BaseVars     string `yaml:"base_vars"`
				State        struct {
					Account string `yaml:"account"`
					Key     string `yaml:"key"`
				} `yaml:"state"`
			} `yaml:"terraform"`
			Orrery struct {
				Service string `yaml:"service"`
			} `yaml:"orrery"`
		} `yaml:"config"`
	}
	if err := yaml.Unmarshal(expand(text, vars.Vars), &f); err != nil {
		return Project{}, false, nil
	}
	tf := f.Config.Terraform
	if f.Version != 1 || len(f.Environments) == 0 || strings.TrimSpace(tf.BuildContext) == "" {
		return Project{}, false, nil
	}
	p := Project{Dir: path.Dir(file), Service: strings.ToLower(strings.Trim(strings.TrimSpace(f.Config.Orrery.Service), "/"))}
	if tf.BaseVars != "" {
		p.Vars = path.Join(p.Dir, tf.BuildContext, tf.BaseVars)
	}
	key := tf.State.Key
	if key == "" {
		key = "terraform.tfstate"
	}
	for _, e := range f.Environments {
		if tf.State.Account != "" && e.StateContainer != "" {
			p.States = append(p.States, AzureState(tf.State.Account, e.StateContainer, key))
		}
	}
	return p, true, nil
}

var varRef = regexp.MustCompile(`\$\{var\.([a-zA-Z0-9_.-]+)\}`)

// expand writes each ${var.name} as its value in the file's own vars, which
// may name one another. One that is not there stays as it is.
func expand(text []byte, vars map[string]string) []byte {
	for range len(vars) + 1 {
		next := varRef.ReplaceAllFunc(text, func(ref []byte) []byte {
			if value, held := vars[string(varRef.FindSubmatch(ref)[1])]; held {
				return []byte(value)
			}
			return ref
		})
		if string(next) == string(text) {
			break
		}
		text = next
	}
	return text
}
