package delta

import (
	"strings"
	"testing"

	"github.com/orchard-suite/caliper/internal/laws"
)

func lawful(t *testing.T, app string) *laws.File {
	t.Helper()
	f, err := laws.Parse([]byte("parts: {app: " + app + ", log: 'unit:made-up:log'}\nlaws:\n" +
		"- {name: quiet, says: A., from: {decision: B}, fix: C., part: app, never-uses: log}\n"))
	must(t, err)
	return f
}

// breaksOf writes what became of the one law's breaks.
func breaksOf(e Effect) string {
	var out []string
	for i, breaks := range [][]laws.Break{e.Laws[0].New, e.Laws[0].Standing, e.Laws[0].Ended} {
		for _, b := range breaks {
			out = append(out, []string{"new ", "old ", "ended "}[i]+b.Link.From.Path())
		}
	}
	return strings.Join(out, ", ")
}

func TestABreakIsNewOnlyWhereTheChangeMadeIt(t *testing.T) {
	log := []string{"log"}
	for _, c := range []struct {
		name    string
		was, is tree
		renamed map[string]string
		gone    []string
		old     string // what the law called the app before
		want    string
	}{
		{"one stays, one comes, one goes",
			tree{"app/a.src": {1, log}, "app/b.src": {1, log}, "app/c.src": {1, nil}},
			tree{"app/a.src": {1, log}, "app/b.src": {1, nil}, "app/c.src": {1, log}}, nil, nil, "./app",
			"new app/c.src, old app/a.src, ended app/b.src"},
		{"a renamed file brings its break",
			tree{"app/a.src": {1, log}}, tree{"app/z.src": {1, log}}, map[string]string{"app/a.src": "app/z.src"}, nil, "./app",
			"old app/z.src"},
		{"a file that moves in breaks it, though no line changed",
			tree{"web/a.src": {1, log}}, tree{"app/a.src": {1, log}}, map[string]string{"web/a.src": "app/a.src"}, nil, "./app",
			"new app/a.src"},
		{"a file that moves out ends it",
			tree{"app/a.src": {1, log}}, tree{"web/a.src": {1, log}}, map[string]string{"app/a.src": "web/a.src"}, nil, "./app",
			"ended app/a.src"},
		{"a new file under a gone one's name breaks it anew",
			tree{"app/a.src": {1, log}}, tree{"app/a.src": {1, log}}, nil, []string{"app/a.src"}, "./app",
			"new app/a.src, ended app/a.src"},
		{"a folder and its law that move together break nothing",
			tree{"main/a.src": {1, log}}, tree{"app/a.src": {1, log}}, map[string]string{"main/a.src": "app/a.src"}, nil, "./main",
			"old app/a.src"},
		{"a law that takes in more finds old breaks",
			tree{"app/a.src": {1, log}}, tree{"app/a.src": {1, log}}, nil, nil, "./web",
			"old app/a.src"},
	} {
		was, is := Tree{c.was.facts(t), lawful(t, c.old)}, Tree{c.is.facts(t), lawful(t, "./app")}
		if got := breaksOf(Effects(carry(t, was.Map, c.renamed, c.gone...), was, is)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
