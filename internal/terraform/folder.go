// Package terraform reads what Terraform code declares: the modules it calls,
// the providers it uses, the state it keeps, and the state it reads. It
// parses with the library Terraform itself uses, evaluates nothing but plain
// values, and runs neither Terraform nor a plan.
package terraform

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/json"
	"github.com/zclconf/go-cty/cty"
)

// Folder is the Terraform files of one folder, which Terraform reads as one
// module.
type Folder struct {
	// Dir is the folder's path from the repository's root, "." for the root.
	Dir string
	// Files are its Terraform files, by path.
	Files []string
	// Modules, Providers, and Reads are what the code uses, each with the file
	// that says so. A module is named as Module names one, a provider as
	// Provider does, and a read as a State.
	Modules, Providers, Reads []Use
	// KeepsState says the code names where its state is kept, so the folder is
	// applied on its own.
	KeepsState bool
	// State is that place, or nothing when the code does not say all of it.
	State State
	// Unread counts what could not be read, by file.
	Unread map[string]int
}

// Use is one thing a file uses.
type Use struct{ File, Name string }

// IsCode says whether a path is Terraform code. Terraform's own folder of
// downloaded modules holds copies, not this repository's code.
func IsCode(p string) bool {
	return (strings.HasSuffix(p, ".tf") || strings.HasSuffix(p, ".tf.json")) && !downloaded(p)
}

// IsOwn says whether a path can only be Terraform's, code or not: its
// variables, its tests, its lock.
func IsOwn(p string) bool {
	if downloaded(p) {
		return false
	}
	for _, end := range []string{".tf", ".tf.json", ".tfvars", ".tfvars.json", ".tfbackend", ".tftest.hcl", ".tftest.json", "/.terraform.lock.hcl"} {
		if strings.HasSuffix("/"+p, end) {
			return true
		}
	}
	return false
}

func downloaded(p string) bool { return strings.Contains("/"+p, "/.terraform/") }

// declared is a block's value and the file that said it last.
type declared[T any] struct {
	file  string
	value T
}

// reading is what the files of one folder have said so far. A later file
// wins over an earlier one, which is how an override file works.
type reading struct {
	folder    *Folder
	file      string
	modules   map[string]declared[string]
	providers map[string]declared[string]
	reads     map[string]declared[State]
	// implied is the first file to use each provider, by its local name.
	implied map[string]string
}

var fileSchema = &hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
	{Type: "terraform"},
	{Type: "module", LabelNames: []string{"name"}},
	{Type: "provider", LabelNames: []string{"name"}},
	{Type: "resource", LabelNames: []string{"type", "name"}},
	{Type: "ephemeral", LabelNames: []string{"type", "name"}},
	{Type: "data", LabelNames: []string{"type", "name"}},
}}

var terraformSchema = &hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
	{Type: "backend", LabelNames: []string{"type"}},
	{Type: "cloud"},
	{Type: "required_providers"},
}}

// Read reads the Terraform files of one folder, given by path. A file that
// does not parse gives what could be read of it, and is counted as unread.
func Read(dir string, files map[string][]byte) Folder {
	f := Folder{Dir: dir, Files: slices.Sorted(maps.Keys(files)), Unread: map[string]int{}}
	r := reading{folder: &f, modules: map[string]declared[string]{}, providers: map[string]declared[string]{}, reads: map[string]declared[State]{}, implied: map[string]string{}}
	inOrder := slices.Clone(f.Files)
	slices.SortStableFunc(inOrder, func(a, b string) int { return rank(a) - rank(b) })
	for _, name := range inOrder {
		r.file = name
		r.read(name, files[name])
	}
	for _, d := range r.modules {
		f.Modules = append(f.Modules, Use{d.file, d.value})
	}
	// Terraform takes a provider the code uses and never names in
	// required_providers to be HashiCorp's.
	for name, file := range r.implied {
		if _, named := r.providers[name]; !named {
			r.providers[name] = declared[string]{file, Provider(name, "")}
		}
	}
	for _, d := range r.providers {
		f.Providers = append(f.Providers, Use{d.file, d.value})
	}
	for _, d := range r.reads {
		if d.value != "" {
			f.Reads = append(f.Reads, Use{d.file, string(d.value)})
		}
	}
	return f
}

// rank puts an override file after the files it overrides.
func rank(file string) int {
	name := strings.TrimSuffix(strings.TrimSuffix(path.Base(file), ".json"), ".tf")
	if name == "override" || strings.HasSuffix(name, "_override") {
		return 1
	}
	return 0
}

func (r *reading) unread(diags hcl.Diagnostics) {
	for _, d := range diags {
		if d.Severity == hcl.DiagError {
			r.folder.Unread[r.file]++
		}
	}
}

func (r *reading) read(name string, text []byte) {
	var file *hcl.File
	var diags hcl.Diagnostics
	if strings.HasSuffix(name, ".json") {
		file, diags = json.Parse(text, name)
	} else {
		file, diags = hclsyntax.ParseConfig(text, name, hcl.InitialPos)
	}
	r.unread(diags)
	if file == nil || file.Body == nil {
		return
	}
	content, _, _ := file.Body.PartialContent(fileSchema)
	for _, b := range content.Blocks {
		switch b.Type {
		case "terraform":
			r.settings(b.Body)
		case "module":
			r.module(b.Labels[0], b.Body)
		case "provider":
			r.uses(b.Labels[0])
		case "resource", "ephemeral":
			r.uses(providerOf(b))
		case "data":
			r.uses(providerOf(b))
			if b.Labels[0] == "terraform_remote_state" {
				r.remoteState(b.Labels[1], b.Body)
			}
		}
	}
}

// uses notes the first file to use a provider. The one named terraform is
// built into Terraform.
func (r *reading) uses(provider string) {
	if _, seen := r.implied[provider]; !seen && provider != "terraform" {
		r.implied[provider] = r.file
	}
}

// providerOf is the local name of the provider a block is of: the one it
// names, or else the first word of its type.
func providerOf(b *hcl.Block) string {
	content, _, _ := b.Body.PartialContent(&hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "provider"}}})
	if a, given := content.Attributes["provider"]; given {
		if t, diags := hcl.AbsTraversalForExpr(a.Expr); !diags.HasErrors() {
			return t.RootName()
		}
	}
	name, _, _ := strings.Cut(b.Labels[0], "_")
	return name
}

func (r *reading) module(name string, body hcl.Body) {
	content, _, _ := body.PartialContent(&hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "source"}}})
	source, given := content.Attributes["source"]
	if !given {
		return
	}
	text, plain := plainText(source.Expr)
	if !plain || text == "" {
		r.folder.Unread[r.file]++
		return
	}
	r.modules[name] = declared[string]{r.file, Module(r.folder.Dir, text)}
}

func (r *reading) settings(body hcl.Body) {
	content, _, _ := body.PartialContent(terraformSchema)
	for _, b := range content.Blocks {
		switch b.Type {
		case "backend":
			r.folder.KeepsState = true
			r.folder.State = stateOf(r.folder.Dir, b.Labels[0], block(b.Body))
		case "cloud":
			r.folder.KeepsState = true
			r.folder.State = stateOf(r.folder.Dir, "remote", block(b.Body))
		case "required_providers":
			attrs, _ := b.Body.JustAttributes()
			for name, a := range attrs {
				r.providers[name] = declared[string]{r.file, Provider(name, object(a.Expr)["source"])}
			}
		}
	}
}

func (r *reading) remoteState(name string, body hcl.Body) {
	content, _, _ := body.PartialContent(&hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "backend"}, {Name: "config"}}})
	backend, held := content.Attributes["backend"]
	if !held {
		return
	}
	kind, _ := plainText(backend.Expr)
	config := map[string]string{}
	if c, held := content.Attributes["config"]; held {
		config = object(c.Expr)
	}
	r.reads[name] = declared[State]{r.file, stateOf(r.folder.Dir, kind, config)}
}

// block is the plain values of a backend's block, with the ones of its
// workspaces block as workspaces.name and the like.
func block(body hcl.Body) map[string]string {
	content, rest, _ := body.PartialContent(&hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{{Type: "workspaces"}}})
	out := map[string]string{}
	attrs, _ := rest.JustAttributes()
	for name, a := range attrs {
		put(out, name, a.Expr)
	}
	for _, b := range content.Blocks {
		attrs, _ := b.Body.JustAttributes()
		for name, a := range attrs {
			put(out, "workspaces."+name, a.Expr)
		}
	}
	return out
}

// object is the plain values of an object, with the ones of an object in it
// as outer.inner. A value the code works out is left out.
func object(e hcl.Expression) map[string]string {
	out := map[string]string{}
	pairs, diags := hcl.ExprMap(e)
	if diags.HasErrors() {
		return out
	}
	for _, p := range pairs {
		name, plain := plainText(p.Key)
		if !plain {
			continue
		}
		put(out, name, p.Value)
		for inner, value := range object(p.Value) {
			out[name+"."+inner] = value
		}
	}
	return out
}

func put(out map[string]string, name string, e hcl.Expression) {
	if text, plain := plainText(e); plain {
		out[name] = text
	}
}

// plainText is the text an expression is, and false when Terraform would
// have to work it out.
func plainText(e hcl.Expression) (string, bool) {
	v, diags := e.Value(nil)
	if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
		return "", false
	}
	return v.AsString(), true
}
