package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// instructions is what an agent reads once, before it picks a tool.
const instructions = "Caliper says how a repository's code depends on itself. Each tool reads the working tree this server was started in, " +
	"edits not committed included. In another checkout, such as your own worktree, pass its absolute path as repo. " +
	"A line that starts with more: is the call that reads on."

// runMCP serves every command that has a tool, until its input ends.
func runMCP(c *call) int {
	if len(c.args) > 0 {
		fmt.Fprintf(c.stderr, "caliper mcp: %q is one word too many\n", c.args[0])
		return exitUsage
	}
	if err := newServer().Run(c.ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, io.EOF) && c.ctx.Err() == nil {
		fmt.Fprintf(c.stderr, "caliper mcp: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// newServer holds one tool for each command that has one. A tool runs the
// command itself, so an agent and a person get the same answer.
func newServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "caliper", Version: Version},
		&mcp.ServerOptions{Instructions: instructions, Capabilities: &mcp.ServerCapabilities{}})
	for _, c := range commands() {
		if c.tool == "" {
			continue
		}
		takes := c.takes()
		server.AddTool(&mcp.Tool{
			Name: toolName(c.name), Description: c.tool, InputSchema: takes.schema(),
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			text, ok := c.asTool(ctx, takes, req.Params.Arguments)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: !ok}, nil
		})
	}
	return server
}

func toolName(verb string) string { return "caliper_" + verb }

// takes answers the flags and the word a command reads.
func (c command) takes() *target {
	var takes *target
	c.run(&call{ctx: context.Background(), verb: c.name, stdout: io.Discard, stderr: io.Discard,
		describe: func(t *target) { takes = t }})
	return takes
}

// asTool runs the command for an agent. Its second answer is false when the
// text says what went wrong.
func (c command) asTool(ctx context.Context, takes *target, given json.RawMessage) (string, bool) {
	args, err := takes.arguments(given)
	if err != nil {
		return err.Error(), false
	}
	var stdout, stderr bytes.Buffer
	if c.run(&call{ctx: ctx, verb: c.name, args: args, stdout: &stdout, stderr: &stderr, agent: true}) != exitOK {
		return strings.TrimSpace(stderr.String()), false
	}
	return stdout.String(), true
}

// property is one argument of a tool, as JSON Schema has it.
type property struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

// schema says what the tool takes: each flag, and the word by its name.
func (t *target) schema() map[string]any {
	properties := map[string]property{}
	if t.takes != "" {
		properties[t.takes] = property{"string", t.about}
	}
	t.flags.VisitAll(func(f *flag.Flag) {
		_, usage := flag.UnquoteUsage(f)
		properties[f.Name] = property{kind(f), usage}
	})
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
}

// kind is a flag's type in JSON.
func kind(f *flag.Flag) string {
	if value, ok := f.Value.(flag.Getter); ok {
		switch value.Get().(type) {
		case int:
			return "integer"
		case bool:
			return "boolean"
		}
	}
	return "string"
}

// arguments writes what an agent sent as the words a shell would give.
func (t *target) arguments(given json.RawMessage) ([]string, error) {
	var sent map[string]any
	if len(given) > 0 {
		from := json.NewDecoder(bytes.NewReader(given))
		from.UseNumber()
		if err := from.Decode(&sent); err != nil {
			return nil, fmt.Errorf("the arguments are no JSON object: %w", err)
		}
	}
	var names, args, word []string
	t.flags.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	for name, value := range sent {
		switch value.(type) {
		case string, json.Number, bool:
		case nil:
			continue
		default:
			return nil, fmt.Errorf("%s takes one value", name)
		}
		switch {
		case name == t.takes && t.takes != "":
			if value != "" {
				word = []string{"--", fmt.Sprint(value)}
			}
		case slices.Contains(names, name):
			// An empty value is one left out, as some models send every argument.
			if value != "" {
				args = append(args, fmt.Sprintf("--%s=%v", name, value))
			}
		default:
			if t.takes != "" {
				names = append(names, t.takes)
			}
			slices.Sort(names)
			return nil, fmt.Errorf("%s takes no %q; it takes %s", toolName(t.call.verb), name, strings.Join(names, ", "))
		}
	}
	return append(args, word...), nil
}

// toolCall writes a call of the tool: its name, and its arguments as JSON.
func (t *target) toolCall(args []string) string {
	if t.word != "" {
		args = append(args, t.takes, t.word)
	}
	sent := map[string]any{}
	for i := 0; i < len(args); i += 2 {
		sent[args[i]] = args[i+1]
		if f := t.flags.Lookup(args[i]); f != nil && kind(f) != "string" {
			sent[args[i]] = json.RawMessage(args[i+1])
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(sent); err != nil {
		return toolName(t.call.verb) + " " + strconv.Quote(err.Error())
	}
	return toolName(t.call.verb) + " " + strings.TrimSpace(b.String())
}
