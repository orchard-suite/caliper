package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// agent connects to the server as an agent's client does.
func agent(t *testing.T) *mcp.ClientSession {
	t.Helper()
	here, there := mcp.NewInMemoryTransports()
	server, err := newServer().Connect(context.Background(), there, nil)
	if err != nil {
		t.Fatal(err)
	}
	client, err := mcp.NewClient(&mcp.Implementation{Name: "a test", Version: "1"}, nil).Connect(context.Background(), here, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Wait()
	})
	return client
}

func callTool(t *testing.T, s *mcp.ClientSession, name string, args any) (string, bool) {
	t.Helper()
	got, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return got.Content[0].(*mcp.TextContent).Text, !got.IsError
}

// What an agent carries for having the tools at all, and what it reads for
// one question, are held to a budget in characters. Raise one only for
// something an agent needs.
const (
	toolBudget = 1000 // one tool: its name, its words, and its arguments
	readBudget = 600  // what is said once of them all
	askBudget  = 5800 // a question on the fixed tree, with every call that reads on
)

func TestToolsCarryTheProgramsNameAndStayInBudget(t *testing.T) {
	t.Parallel()
	s := agent(t)
	list, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if said := len(s.InitializeResult().Instructions); said > readBudget {
		t.Errorf("the instructions hold %d characters, over the %d they may", said, readBudget)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		text, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		if len(text) > toolBudget {
			t.Errorf("%s costs an agent %d characters, over the %d it may", tool.Name, len(text), toolBudget)
		}
		if !strings.HasPrefix(tool.Name, "caliper_") || !tool.Annotations.ReadOnlyHint {
			t.Errorf("the tool %s does not carry the program's name, or does not say it only reads", tool.Name)
		}
	}
	for _, want := range []string{"caliper_ties", "caliper_hot", "caliper_shape", "caliper_check"} {
		if !strings.Contains(strings.Join(names, " "), want) {
			t.Errorf("no tool is named %s: %v", want, names)
		}
	}
}

// An agent asks what a part ties together, then follows each call an answer
// names, as it is written, until every part a change reaches is read.
func TestAnAgentReadsAWholeAnswerInBudget(t *testing.T) {
	t.Parallel()
	const over = 100
	r := layered(t, over)
	r.Write("api/more.go", "package api\n") // an edit nobody committed
	s := agent(t)
	first, ok := callTool(t, s, "caliper_ties", map[string]any{"repo": r.Dir, "part": "store", "at": "", "from": nil})
	if !ok || !strings.Contains(first, "with edits not committed") {
		t.Fatalf("caliper_ties: %s", first)
	}
	read, cost, calls := map[string]bool{}, 0, 0
	for text, more := first, true; more; calls++ {
		if len(text) > answerLimit {
			t.Errorf("an answer holds %d bytes", len(text))
		}
		cost += len(text)
		more = false
		for line := range strings.Lines(text) {
			line = strings.TrimSpace(line)
			if i := strings.Index(line, "example.com/acme/app/cmd/"); i >= 0 {
				read[line[i:]] = true
			}
			if next, found := strings.CutPrefix(line, "more: caliper_ties "); found {
				if text, ok = callTool(t, s, "caliper_ties", json.RawMessage(next)); !ok {
					t.Fatalf("%s: %s", next, text)
				}
				more = true
			}
		}
	}
	if len(read) != over || calls < 2 {
		t.Errorf("%d calls read %d of the %d parts", calls, len(read), over)
	}
	if cost > askBudget {
		t.Errorf("the question cost an agent %d characters, over the %d it may", cost, askBudget)
	}
	t.Logf("%d calls, %d characters", calls, cost)
}

// A tool and its command are one program, so they say the same.
func TestAToolAnswersAsItsCommandDoes(t *testing.T) {
	t.Parallel()
	r := layered(t, 2)
	s := agent(t)
	for tool, args := range map[string][]string{"caliper_hot": {"hot"}, "caliper_shape": {"shape"}, "caliper_ties": {"ties"}} {
		_, want, _ := run(append(args, "--repo", r.Dir)...)
		if got, ok := callTool(t, s, tool, map[string]any{"repo": r.Dir}); !ok || got != want || got == "" {
			t.Errorf("%s says\n%s\nand its command\n%s", tool, got, want)
		}
	}
	for _, c := range []struct {
		args map[string]any
		says string
	}{
		{map[string]any{"path": "store"}, `takes no "path"; it takes at, from, part, repo, show`},
		{map[string]any{"part": []string{"store"}}, "part takes one value"},
		{map[string]any{"part": "store", "show": "all"}, "used-by, uses, changes, laws, reach"},
		{map[string]any{"part": "stoer"}, "no part is named"},
		{map[string]any{"from": "x"}, "invalid value"},
	} {
		c.args["repo"] = r.Dir
		if got, ok := callTool(t, s, "caliper_ties", c.args); ok || !strings.Contains(got, c.says) || strings.Contains(got, "--help") {
			t.Errorf("%v says %q", c.args, got)
		}
	}
}
