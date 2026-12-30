package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/orchard-suite/caliper/internal/delta"
	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/read"
)

// runPlan prints the text of a plan: the parts a change will touch, or, with
// none named, the ones it touches that no plan of it names. It agrees to
// nothing: whoever does signs the text.
func runPlan(c *call) int {
	t, fs := newTarget(c)
	about := fs.String("for", "", "what the change is for, such as a work `item`")
	onto := fs.String("onto", "", "the `branch` or commit the change lands on; left out, the main branch of origin")
	p := read.ChangePlan{Made: time.Now()}
	fs.Func("part", "a `part` it will touch, named as a law names it, such as ./internal/store; say it once for each. "+
		"Left out, each part the change touches now that no plan names", func(name string) error {
		p.Parts = append(p.Parts, name)
		return nil
	})
	if code, ok := t.parse(); !ok {
		return code
	}
	p.For = strings.TrimSpace(*about)
	if p.For == "" {
		return t.refuse(errors.New("say what the change is for with --for"))
	}
	scope, err := laws.ParseScope(p.Parts)
	if err != nil {
		return t.refuse(err)
	}
	var doubts []laws.Doubt
	err = t.open(func(checkout *read.Checkout) error {
		if len(p.Parts) == 0 {
			p.Parts, err = t.unplanned(checkout, *onto)
			return err
		}
		m, err := t.mapOf(checkout, t.commit, nil)
		if err == nil {
			doubts = scope.Doubts(m)
		}
		return err
	})
	if err != nil {
		return t.fail(err)
	}
	if len(p.Parts) == 0 {
		return t.fail(errors.New("the change touches no part that a plan of it does not name, so there is nothing to ask"))
	}
	for _, d := range doubts {
		// Only a path can be of code nobody has written yet.
		if d.Why != laws.Gone {
			return t.refuse(fmt.Errorf("%q leads to no code: %s", d.Code, d.Why))
		}
		fmt.Fprintf(c.stderr, "caliper plan: %s holds no file yet, so check its name\n", d.Code)
	}
	text, err := p.Text()
	if err != nil {
		return t.refuse(err)
	}
	fmt.Fprint(c.stdout, text)
	fmt.Fprintf(c.stderr, `caliper plan: nobody has agreed to this yet. Whoever does signs it, and a commit of the change carries it:
  ssh-keygen -Y sign -n %s -f <their key> plan.txt
  git commit --allow-empty -m "<subject>" -m "$(cat plan.txt plan.txt.sig)"
`, read.PlanSigner)
	return exitOK
}

// planned answers the plans of a change, and what the gate asks of them: nil
// when it has none.
func (t *target) planned(c *read.Checkout, base string) ([]read.ChangePlan, *delta.Plan, error) {
	plans, err := c.ChangePlans(t.call.ctx, base, t.commit)
	if err != nil || len(plans) == 0 {
		return nil, nil, err
	}
	var parts []string
	for _, p := range plans {
		if !p.Spent {
			parts = append(parts, p.Parts...)
		}
	}
	plan, err := t.reached(c, base, parts)
	return plans, plan, err
}

func (t *target) reached(c *read.Checkout, base string, parts []string) (*delta.Plan, error) {
	scope, err := laws.ParseScope(parts)
	if err != nil {
		return nil, fmt.Errorf("the plan names %w", err)
	}
	paths, err := c.Touched(t.call.ctx, base, t.commit)
	return &delta.Plan{Scope: scope, Paths: paths}, err
}

// unplanned names the parts a change touches that no plan of it names.
func (t *target) unplanned(c *read.Checkout, onto string) (names []string, err error) {
	base, err := c.LandsOn(t.call.ctx, t.commit, onto)
	if err != nil {
		return nil, err
	}
	_, plan, err := t.planned(c, base)
	if err == nil && plan == nil {
		plan, err = t.reached(c, base, nil)
	}
	if err != nil {
		return nil, err
	}
	was, m, err := t.beside(c, base, nil)
	if err != nil {
		return nil, err
	}
	for _, p := range delta.AtGate(was.carried, delta.Tree{Map: was.m}, delta.Tree{Map: m}, plan).Reach.Past {
		names = append(names, p.Name)
	}
	return names, nil
}

// reachText says how a change stands against its plan.
func reachText(r *delta.Reach, plans []read.ChangePlan) string {
	if r == nil {
		return "Note: it has no plan, so nothing holds it to the parts it was meant to touch; caliper plan writes one.\n"
	}
	var b strings.Builder
	if len(r.Past) == 0 {
		fmt.Fprintf(&b, "It keeps to its plan, which names %s it touches.\n", all(r.Parts))
	} else {
		var names []string
		for _, p := range r.Past {
			names = append(names, short(p.Name))
		}
		fmt.Fprintf(&b, "STOP: it touches %s its plan does not name: %s.\n", count(len(r.Past), "part", "parts"), few(names))
	}
	if n := len(slices.DeleteFunc(slices.Clone(plans), func(p read.ChangePlan) bool { return !p.Spent })); n > 0 {
		fmt.Fprintf(&b, "Note: %s was used by a change that landed, so it names nothing for this one.\n", count(n, "plan", "plans"))
	}
	return b.String()
}

func all(parts int) string {
	if parts == 1 {
		return "the 1 part"
	}
	return fmt.Sprintf("all %d parts", parts)
}

// pastRows are each part past the plan, and how to ask for them.
func pastRows(t *target, r *delta.Reach, plans []read.ChangePlan, onto string) []string {
	if r == nil || len(r.Past) == 0 {
		return nil
	}
	about := plans[len(plans)-1].For
	ask := "caliper plan --for " + quote(about)
	for _, flag := range [][2]string{{"onto", onto}, {"at", t.at}} {
		if flag[1] != "" {
			ask += " --" + flag[0] + " " + quote(flag[1])
		}
	}
	if t.repo != "." {
		ask += " --repo " + quote(t.repo)
	}
	rows := []string{
		fmt.Sprintf("the plan for %s: %d of the %s the change touches are not in it", short(about), len(r.Past), count(r.Parts, "part", "parts")),
		"  An agreed plan is a contract. A change that grows past it stops and asks again.",
		"  fix: Take the change out of the parts below, or ask whoever agreed to the plan, naming each part and why it is needed.",
		"  ask with: " + ask + ", which writes down just these parts for them to sign",
	}
	for _, p := range r.Past {
		row := "  past the plan: " + short(p.Name) + ", by " + short(facts.File(p.Files[0]).Label())
		if more := len(p.Files) - 1; more > 0 {
			row += " and " + count(more, "more file", "more files")
		}
		rows = append(rows, row)
	}
	return rows
}
