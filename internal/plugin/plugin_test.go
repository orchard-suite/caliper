// Package plugin holds the test of the agent plugin: the files a release
// packs, started the way an agent's runtime starts them.
package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/caliper/internal/gittest"
)

const repository = "../.."

func text(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repository, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// built makes a folder as a release publishes it, with this machine's
// program alone, and answers the program's name there.
func built(t *testing.T) (dist, name string) {
	t.Helper()
	dist, name = t.TempDir(), "caliper-"+runtime.GOOS+"-"+runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out, err := exec.Command("go", "build", "-ldflags", "-X github.com/orchard-suite/caliper/internal/cli.Version=1.2.3",
		"-o", filepath.Join(dist, name), repository+"/cmd/caliper").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	program, err := os.ReadFile(filepath.Join(dist, name))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(program)
	write(t, filepath.Join(dist, "SHA256SUMS"), hex.EncodeToString(sum[:])+"  "+name+"\n", 0o644)
	return dist, name
}

// unpacked is a plugin's folder with the launchers and no program. A space
// in its path is one a person's home may have.
func unpacked(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "a plugin")
	for _, file := range []string{"bin/caliper", "bin/caliper.cmd"} {
		write(t, filepath.Join(root, filepath.FromSlash(file)), text(t, file), 0o755)
	}
	return root
}

func pack(dist, root string) ([]byte, error) {
	return exec.Command("sh", filepath.Join(repository, "scripts", "plugin-programs.sh"), dist, filepath.ToSlash(filepath.Join(root, "bin"))).CombinedOutput()
}

func TestThePluginStartsTheProgramOfItsRelease(t *testing.T) {
	t.Parallel()
	dist, name := built(t)
	root := unpacked(t)
	if out, err := pack(dist, root); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	program := filepath.Join(root, "bin", runtime.GOOS+"-"+runtime.GOARCH, "caliper"+filepath.Ext(name))
	released, _ := os.ReadFile(filepath.Join(dist, name))
	if carried, err := os.ReadFile(program); err != nil || !bytes.Equal(carried, released) {
		t.Errorf("the plugin's program is not the release's, byte for byte (%v)", err)
	}
	// Some installers unpack a zip without file modes.
	if err := os.Chmod(program, 0o644); err != nil {
		t.Fatal(err)
	}

	var wired struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(text(t, ".claude-plugin/plugin.json")), &wired); err != nil {
		t.Fatal(err)
	}
	server := wired.Servers["caliper"]
	command := strings.ReplaceAll(server.Command, "${CLAUDE_PLUGIN_ROOT}", root)
	client, err := mcp.NewClient(&mcp.Implementation{Name: "a test", Version: "1"}, nil).
		Connect(context.Background(), &mcp.CommandTransport{Command: exec.Command(command, server.Args...)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if got := client.InitializeResult().ServerInfo.Version; got != "1.2.3" {
		t.Errorf("the plugin serves version %q, want its release's", got)
	}
	list, err := client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tools []string
	for _, tool := range list.Tools {
		tools = append(tools, tool.Name)
	}
	if !slices.Contains(tools, "caliper_ties") || !slices.Contains(tools, "caliper_hot") {
		t.Errorf("the plugin serves %v", tools)
	}

	answersEdits(t, root)

	if runtime.GOOS == "windows" {
		return // a link there needs an administrator
	}
	link := filepath.Join(t.TempDir(), "caliper")
	if err := os.Symlink(filepath.Join(root, "bin", "caliper"), link); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(link, "version").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "caliper 1.2.3" {
		t.Errorf("through a link it says %q (%v)", out, err)
	}
}

// answersEdits runs the hooks the plugin names as an agent's runtime does:
// through a shell, on an edit that breaks a law.
func answersEdits(t *testing.T, root string) {
	t.Helper()
	var wired struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct{ Type, Command string }
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(text(t, ".claude-plugin/plugin.json")), &wired); err != nil {
		t.Fatal(err)
	}
	r := gittest.New(t)
	r.Write("go.mod", "module example.com/acme\n")
	r.Write("laws/caliper.yaml", `
parts: { all: ./..., far: example.com/far }
laws: [{ name: near, says: Nothing uses it., from: { decision: ADR-1 }, part: all, never-uses: far, fix: Leave it out. }]
`)
	r.Commit("start")
	r.Write("a.go", "package acme\n\nimport _ \"example.com/far\"\n")
	for event, tools := range map[string][]string{"PostToolUse": {"Edit", "Write", "MultiEdit", "NotebookEdit", "Bash"}, "PostToolUseFailure": {"Bash"}} {
		if len(wired.Hooks[event]) != 1 || len(wired.Hooks[event][0].Hooks) != 1 {
			t.Fatalf("%s has the hooks %v, want one", event, wired.Hooks[event])
		}
		hook := wired.Hooks[event][0]
		if got := strings.Split(hook.Matcher, "|"); !slices.Equal(got, tools) {
			t.Errorf("after %s the hook is asked of %v, want %v", event, got, tools)
		}
		input, err := json.Marshal(map[string]string{"hook_event_name": event, "session_id": event, "cwd": r.Dir})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", hook.Hooks[0].Command)
		cmd.Env = append(os.Environ(), "CLAUDE_PLUGIN_ROOT="+filepath.ToSlash(root))
		cmd.Stdin = bytes.NewReader(input)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "fix: Leave it out.") {
			t.Errorf("after %s the plugin's hook says %q (%v)", event, out, err)
		}
	}
}

func TestAPluginWithNoProgramForTheMachineSaysSo(t *testing.T) {
	t.Parallel()
	out, err := exec.Command(filepath.Join(unpacked(t), "bin", "caliper"), "version").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "holds no program for "+runtime.GOOS+"-"+runtime.GOARCH) {
		t.Errorf("it says %q (%v)", out, err)
	}
}

func TestAProgramThatIsNotTheReleasesIsNotPacked(t *testing.T) {
	t.Parallel()
	dist, name := built(t)
	write(t, filepath.Join(dist, name), "another program", 0o755)
	root := unpacked(t)
	if out, err := pack(dist, root); err == nil {
		t.Errorf("it was packed: %s", out)
	}
	if held, _ := filepath.Glob(filepath.Join(root, "bin", "*-*")); len(held) > 0 {
		t.Errorf("the plugin holds %v", held)
	}
}

// The plugin, the program, and the pipeline's copy are one release: one
// version, built once.
func TestOneReleaseHoldsThePluginAndTheProgram(t *testing.T) {
	t.Parallel()
	var manifest struct{ Name, Version string }
	if err := json.Unmarshal([]byte(text(t, ".claude-plugin/plugin.json")), &manifest); err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(text(t, "VERSION")); manifest.Name != "caliper" || manifest.Version != want {
		t.Errorf("the plugin is %s %s, and VERSION says %s", manifest.Name, manifest.Version, want)
	}
	type step struct {
		Uses string            `yaml:"uses"`
		With map[string]string `yaml:"with"`
	}
	var build struct {
		Jobs map[string]struct {
			Steps []step `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(text(t, ".github/workflows/build.yml")), &build); err != nil {
		t.Fatal(err)
	}
	with := map[string]map[string]string{}
	for _, s := range build.Jobs["cli"].Steps {
		action, _, _ := strings.Cut(strings.TrimPrefix(s.Uses, "orchard-suite/pipelines/actions/"), "@")
		with[action] = s.With
	}
	if with["cli"] == nil || with["plugin"] == nil {
		t.Fatalf("one job builds the programs and packs them; its steps are %v", with)
	}
	// What is not in this list is not in the plugin.
	packed := strings.Split(strings.TrimSpace(with["plugin"]["files"]), "\n")
	for _, want := range []string{"bin bin", "skills skills", "LICENSE LICENSE"} {
		if !slices.Contains(packed, want) {
			t.Errorf("the plugin does not pack %q, only %q", want, packed)
		}
	}
	if !strings.Contains(with["plugin"]["build"], "steps.cli.outputs.dist") {
		t.Error("the plugin packs programs the release did not just build")
	}
	want := []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"}
	got := strings.Fields(with["cli"]["targets"])
	if slices.Sort(got); !slices.Equal(got, want) {
		t.Errorf("a release builds for %v, want %v", got, want)
	}
}

// An agent's runtime finds a skill by its folder and the words at its top.
func TestThePluginBringsTheSecurityReview(t *testing.T) {
	t.Parallel()
	skill := text(t, "skills/security-review/SKILL.md")
	top, _, _ := strings.Cut(strings.TrimPrefix(skill, "---\n"), "\n---\n")
	var words struct{ Name, Description string }
	if err := yaml.Unmarshal([]byte(top), &words); err != nil {
		t.Fatal(err)
	}
	if words.Name != "security-review" {
		t.Errorf("the skill is named %q", words.Name)
	}
	for _, when := range []string{"someone asks", "a schedule", "a change touches where requests enter", "a security flaw was fixed"} {
		if !strings.Contains(words.Description, when) {
			t.Errorf("the skill does not say it is for when %s", when)
		}
	}
	for _, name := range []string{"review.sh", "rule.sh", "scan.py"} {
		script, err := os.Stat(filepath.Join(repository, "skills", "security-review", name))
		if err != nil || runtime.GOOS != "windows" && script.Mode()&0o100 == 0 {
			t.Errorf("%s does not run: %v", name, err)
		}
	}
}
