package read

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/git"
	"github.com/orchard-suite/caliper/internal/terraform"
)

// The toolchains a Terraform unit is named in.
const (
	// TerraformRoot holds the folders applied on their own, each by the name
	// the catalog gives it, such as "github/acme/infra/network". Where nothing
	// gives a name, a root has its folder's.
	TerraformRoot = "terraform-root"
	// TerraformModule holds the folders others call, by path here and by
	// address elsewhere.
	TerraformModule = "terraform"
	// TerraformProvider holds the providers the code requires.
	TerraformProvider = "terraform-provider"
	// TerraformState holds states the code reads and no root here keeps.
	TerraformState = "terraform-state"
)

// Terraform reads a repository's Terraform roots and modules, and the links
// their code declares: the modules each file calls, the providers it
// requires, and the roots whose state it reads. What a root reads by looking
// a thing up is known only to a plan: Plans adds that. It needs no sign-in
// and runs nothing.
var Terraform = Reader{Name: "terraform", Version: 2, Given: repositoryKey, Read: func(ctx context.Context, repo *git.Repo, commit string) (*facts.Map, error) {
	code, err := terraformCode(ctx, repo, commit)
	if err != nil {
		return nil, err
	}
	key, err := repositoryKey(ctx, repo)
	if err != nil {
		return nil, err
	}
	return code.facts(key)
}, Owns: terraform.IsCode, Draft: draftTerraform}

// draftTerraform takes a name as a module's source or as a provider's
// address, which is two words where a module's in the registry is three.
func draftTerraform(ctx context.Context, repo *git.Repo, commit, file, name string) (*facts.Map, error) {
	code, err := terraformCode(ctx, repo, commit)
	if err != nil {
		return nil, err
	}
	key, err := repositoryKey(ctx, repo)
	if err != nil {
		return nil, err
	}
	b := &builder{m: facts.New()}
	units, _ := code.named(key)
	dir := path.Dir(file)
	own := units[dir]
	if own.IsZero() {
		own = facts.Unit(TerraformModule, terraform.Local(dir))
	}
	b.part(own, facts.Repository())
	b.part(facts.File(file), own)
	module := terraform.Module(dir, name)
	to := facts.Unit(TerraformModule, module)
	if at, here := localDir(module); here {
		to = units[at]
	} else if strings.HasPrefix(module, "../") || module == ".." {
		to = facts.ID{}
	} else if strings.Count(name, "/") < 2 && !strings.Contains(name, ":") {
		to = facts.Unit(TerraformProvider, terraform.Provider(name, name))
	}
	if !to.IsZero() {
		b.part(to, facts.ID{})
		b.link(file, facts.Imports, to)
	}
	return b.m, b.err
}

// repositoryKey is the repository's name in the catalog. The commit does not
// hold it, since a repository does not know where it is hosted.
func repositoryKey(ctx context.Context, repo *git.Repo) (string, error) {
	remote, err := repo.Origin(ctx)
	return terraform.RepositoryKey(remote), err
}

// tfCode is what one commit holds of Terraform.
type tfCode struct {
	folders  map[string]terraform.Folder
	dirs     []string // the folders' paths, in order
	projects []terraform.Project
	own      []string // every file that can only be Terraform's
	unread   map[string]int
}

func terraformCode(ctx context.Context, repo *git.Repo, commit string) (*tfCode, error) {
	c := &tfCode{folders: map[string]terraform.Folder{}, unread: map[string]int{}}
	files, projects := map[string]map[string][]byte{}, map[string][]byte{}
	want := func(p string) bool { return terraform.IsOwn(p) || path.Base(p) == terraform.ProjectFile }
	err := repo.Contents(ctx, commit, want, func(p string, text []byte) error {
		if terraform.IsOwn(p) {
			c.own = append(c.own, p)
			if !terraform.IsCode(p) {
				return nil
			}
		}
		if !terraform.IsCode(p) {
			projects[p] = text
			return nil
		}
		dir := path.Dir(p)
		if files[dir] == nil {
			files[dir] = map[string][]byte{}
			c.dirs = append(c.dirs, dir)
		}
		files[dir][p] = text
		return nil
	})
	if err != nil || len(files) == 0 {
		return c, err
	}
	slices.Sort(c.dirs)
	for dir, held := range files {
		f := terraform.Read(dir, held)
		c.folders[dir] = f
		for file, n := range f.Unread {
			c.unread[file] = n
		}
	}
	for file, text := range projects {
		p, is, err := terraform.ReadProject(file, text)
		if err != nil {
			c.unread[file] = 1
		} else if is {
			c.projects = append(c.projects, p)
		}
	}
	slices.SortFunc(c.projects, func(a, b terraform.Project) int { return strings.Compare(a.Dir, b.Dir) })
	return c, nil
}

// facts puts the code on a map. key is the repository's name in the
// catalog, or nothing.
func (c *tfCode) facts(key string) (*facts.Map, error) {
	m := facts.New()
	b := &builder{m: m}
	units, keeps := c.named(key)
	for _, dir := range c.dirs {
		b.part(units[dir], facts.Repository())
	}
	for _, file := range c.own {
		if dir, in := nearest(path.Dir(file), func(d string) bool { return units[d] != facts.ID{} }); in {
			b.part(facts.File(file), units[dir])
		}
	}
	for _, dir := range c.dirs {
		f := c.folders[dir]
		for _, u := range f.Modules {
			to := facts.Unit(TerraformModule, u.Name)
			if at, here := localDir(u.Name); here && units[at] != (facts.ID{}) {
				to = units[at]
			} else {
				b.part(to, facts.ID{})
			}
			b.link(u.File, facts.Imports, to)
		}
		for _, u := range f.Providers {
			to := facts.Unit(TerraformProvider, u.Name)
			b.part(to, facts.ID{})
			b.link(u.File, facts.Imports, to)
		}
		for _, u := range f.Reads {
			keepers := keeps[terraform.State(u.Name)]
			if len(keepers) == 0 {
				keepers = []facts.ID{facts.Unit(TerraformState, u.Name)}
				b.part(keepers[0], facts.ID{})
			}
			for _, to := range keepers {
				b.link(u.File, facts.Reads, to)
			}
		}
	}
	for file, n := range c.unread {
		b.add(m.AddFinding(facts.Finding{Part: facts.File(file), Checker: "terraform", Rule: "unread", Count: n, Reader: "terraform"}))
	}
	return m, b.err
}

// named answers the unit each folder is, and the roots that keep each state.
func (c *tfCode) named(key string) (units map[string]facts.ID, keeps map[terraform.State][]facts.ID) {
	roots := c.roots()
	units, keeps = map[string]facts.ID{}, map[terraform.State][]facts.ID{}
	taken := map[string]bool{}
	for _, dir := range c.dirs {
		units[dir] = facts.Unit(TerraformModule, terraform.Local(dir))
		p, is := roots[dir]
		if !is {
			continue
		}
		name := c.rootName(dir, p, key)
		if taken[name] {
			name = terraform.Local(dir)
		}
		taken[name] = true
		units[dir] = facts.Unit(TerraformRoot, name)
		states := []terraform.State{c.folders[dir].State}
		if p != nil {
			states = append(states, p.States...)
		}
		for _, s := range states {
			if s != "" && !slices.Contains(keeps[s], units[dir]) {
				keeps[s] = append(keeps[s], units[dir])
			}
		}
	}
	return units, keeps
}

// roots are the folders applied on their own, each with the infra.yaml that
// applies it, or nil for one that only keeps a state.
func (c *tfCode) roots() map[string]*terraform.Project {
	roots := map[string]*terraform.Project{}
	called := map[string]bool{}
	for _, dir := range c.dirs {
		if c.folders[dir].KeepsState {
			roots[dir] = nil
		}
		for _, u := range c.folders[dir].Modules {
			if at, here := localDir(u.Name); here {
				called[at] = true
			}
		}
	}
	for i := range c.projects {
		p := &c.projects[i]
		if dir, found := c.appliedBy(p, called); found && roots[dir] == nil {
			roots[dir] = p
		}
	}
	return roots
}

// appliedBy finds the folder an infra.yaml applies: the one its variables
// sit in, or the only one under it that could be a root.
func (c *tfCode) appliedBy(p *terraform.Project, called map[string]bool) (string, bool) {
	holds := func(d string) bool { _, held := c.folders[d]; return held }
	if p.Vars != "" {
		if dir, found := nearest(path.Dir(p.Vars), holds); found {
			return dir, true
		}
	}
	var keep, top []string
	for _, dir := range c.dirs {
		at, under := nearest(dir, func(d string) bool {
			return slices.ContainsFunc(c.projects, func(o terraform.Project) bool { return o.Dir == d })
		})
		if !under || at != p.Dir {
			continue
		}
		if c.folders[dir].KeepsState {
			keep = append(keep, dir)
		}
		if !called[dir] {
			top = append(top, dir)
		}
	}
	for _, only := range [][]string{keep, top} {
		if len(only) == 1 {
			return only[0], true
		}
	}
	return "", false
}

// rootName is the name the catalog gives a root: the service its infra.yaml
// names, or the repository's name and a folder. That folder is the
// infra.yaml's. With none, it is the root's own, or the one that holds all
// of the repository's Terraform when it has a single root.
func (c *tfCode) rootName(dir string, p *terraform.Project, key string) string {
	if p != nil {
		inKey := key == "" || p.Service == key || strings.HasPrefix(p.Service, key+"/")
		if p.Service != "" && inKey {
			return p.Service
		}
	}
	if key == "" {
		return terraform.Local(dir)
	}
	at := dir
	if p != nil {
		at = p.Dir
	} else if len(c.roots()) == 1 {
		for _, d := range c.dirs {
			at, _ = nearest(at, func(a string) bool { return a == "." || d == a || strings.HasPrefix(d, a+"/") })
		}
	}
	if at == "." {
		return key
	}
	return key + "/" + strings.ToLower(at)
}

// nearest climbs from a folder to the first one that holds, itself first.
func nearest(dir string, holds func(string) bool) (string, bool) {
	for {
		if holds(dir) {
			return dir, true
		}
		up := path.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// localDir answers the folder of a module of this repository.
func localDir(module string) (string, bool) {
	if module == "." {
		return module, true
	}
	return strings.CutPrefix(module, "./")
}

// builder adds a reader's facts to its map and keeps the first error.
type builder struct {
	m   *facts.Map
	err error
}

func (b *builder) add(err error) {
	if b.err == nil {
		b.err = err
	}
}

func (b *builder) part(id, in facts.ID) { b.add(b.m.AddPart(facts.Part{ID: id, In: in})) }

func (b *builder) link(file string, kind facts.LinkKind, to facts.ID) {
	b.add(b.m.AddLink(facts.Link{From: facts.File(file), To: to, Kind: kind,
		Sources: []facts.Source{{Provenance: facts.Declared, Reader: "terraform"}}}))
}
