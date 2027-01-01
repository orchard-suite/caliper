package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/hub"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/numbers"
	"github.com/orchard-suite/caliper/internal/read"
)

// The variables that say which hub the numbers go to, and the token of a
// source there.
const (
	hubVar   = "ORRERY_URL"
	tokenVar = "ORRERY_TOKEN"
)

// runPush sends what HEAD comes to, in a few numbers, to an Orrery hub. The
// map stays here.
func runPush(c *call) int {
	t, fs := newTarget(c)
	show := fs.Bool("print", false, "print what would be sent, as JSON, and send nothing")
	if code, ok := t.parse(); !ok {
		return code
	}
	if t.at != "" {
		return t.refuse(errors.New("the numbers are of what landed, so --at has no meaning here"))
	}
	t.at = "HEAD"
	var client *hub.Client
	if !*show {
		for _, name := range []string{hubVar, tokenVar} {
			if strings.TrimSpace(os.Getenv(name)) == "" {
				return t.fail(fmt.Errorf("%s is not set; it takes %s, the address of an Orrery hub, and %s, the token of a source there", name, hubVar, tokenVar))
			}
		}
		var err error
		if client, err = hub.New(os.Getenv(hubVar), os.Getenv(tokenVar)); err != nil {
			return t.fail(fmt.Errorf("%s: %w", hubVar, err))
		}
	}
	t.findings, t.reviews = true, true
	var m *facts.Map
	var file *laws.File
	var key string
	var when time.Time
	err := t.open(func(checkout *read.Checkout) (err error) {
		if t.shallow {
			return errors.New("this clone's history is cut off, so its numbers would be wrong; fetch all of it (in GitHub Actions, fetch-depth: 0)")
		}
		if key, err = checkout.Key(c.ctx); err != nil {
			return err
		}
		if key == "" {
			return errors.New("the clone's origin is on no forge the catalog reads, so nothing says which repository this is")
		}
		if when, err = checkout.When(c.ctx, t.commit); err != nil {
			return err
		}
		if file, err = t.laws(checkout, t.commit); err != nil {
			return err
		}
		m, err = t.mapOf(checkout, t.commit, []read.Reader{read.History})
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	n, err := numbers.Of(m, file)
	if err != nil {
		return t.fail(err)
	}
	requests := hub.Push(key, t.commit, when, n)
	if *show {
		out := json.NewEncoder(c.stdout)
		out.SetEscapeHTML(false)
		out.SetIndent("", "  ")
		if err := out.Encode(map[string]any{"requests": requests}); err != nil {
			return t.fail(err)
		}
		return exitOK
	}
	sent, err := client.Send(c.ctx, requests)
	if err != nil {
		return t.fail(err)
	}
	fmt.Fprintf(c.stdout, "Sent the numbers of %s at %s, as of %s.\n", key, t.name(), when.Format(time.RFC3339))
	fmt.Fprintf(c.stdout, "Change spread: %s. Old breaks: %s. Hidden ties: %s. Findings: %s.\n",
		valueText(n.Spread, 1), valueText(n.OldBreaks, 0), valueText(n.HiddenTies, 0), foundText(n.Found))
	fmt.Fprintf(c.stdout, "%s: %d new to the hub, %d changed, %d as before, and %d gone.\n",
		count(len(n.Laws), "law", "laws"), sent.Created, sent.Updated, sent.Unchanged, sent.Missing)
	return exitOK
}

// unknown is how a number nobody can know reads, which is never 0.
const unknown = "not known"

func valueText(n numbers.Number, decimals int) string {
	if n.Value == nil {
		return unknown
	}
	return strconv.FormatFloat(*n.Value, 'f', decimals, 64)
}

func foundText(f numbers.Found) string {
	if !f.Known {
		return unknown
	}
	return strconv.Itoa(f.Total)
}
