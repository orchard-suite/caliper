package read

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ChangePlan is the parts of the repository a change was agreed to touch. It
// is a signed text in the message of one of the change's own commits, so it
// goes where the change goes: through a rebase, a merge, and a push, with no
// network and no sign-in to read it.
type ChangePlan struct {
	// For is what the change is for, such as the name of a work item.
	For string
	// Made is when it was written, so two plans never have one text.
	Made time.Time
	// Parts are the code it may touch, each named as a law names it.
	Parts []string
	// Spent says a change that landed carried this very text. An agreement
	// is for one change, so it names nothing for another.
	Spent bool
}

const (
	// planHead opens the text of a plan, and planForm says which form it has.
	planHead = "caliper change plan "
	planForm = "v1"
	// PlanSigner is the namespace a plan is signed in, so a signature made for
	// anything else is none for a plan.
	PlanSigner = "caliper-plan"

	signatureEnd = "-----END SSH SIGNATURE-----"
	// planLine is the most characters a line of a plan holds.
	planLine = 300
)

// Text is the plan as it is signed. It refuses what would not read back.
func (p ChangePlan) Text() (string, error) {
	if len(p.Parts) == 0 {
		return "", errors.New("a plan names at least one part")
	}
	for _, line := range append([]string{p.For}, p.Parts...) {
		if line == "" || strings.TrimSpace(line) != line || strings.ContainsFunc(line, unicode.IsControl) || utf8.RuneCountInString(line) > planLine {
			return "", fmt.Errorf("%q is not one plain line of at most %d characters", line, planLine)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s\nfor: %s\nmade: %s\n", planHead, planForm, p.For, p.Made.UTC().Format(time.RFC3339))
	for _, part := range p.Parts {
		b.WriteString("part: " + part + "\n")
	}
	return b.String(), nil
}

// parsePlan reads a plan back. A text that is not just what Text writes is
// refused, so nothing in it is signed and then passed over.
func parsePlan(text string) (ChangePlan, error) {
	var p ChangePlan
	head, rest, _ := strings.Cut(text, "\n")
	if head != planHead+planForm {
		return p, errors.New("this Caliper does not know its form")
	}
	for line := range strings.Lines(rest) {
		key, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
		switch key {
		case "for":
			p.For = value
		case "made":
			p.Made, _ = time.Parse(time.RFC3339, value)
		case "part":
			p.Parts = append(p.Parts, value)
		}
	}
	if again, err := p.Text(); err != nil || again != text {
		return p, errors.New("it is not written as caliper plan writes it")
	}
	return p, nil
}

// signedPlan is a plan's text as a commit's message holds it, with its
// signature, which is empty when nobody signed it.
type signedPlan struct{ text, signature string }

// plansIn finds each plan in a commit's message. A squashed change may hold
// several.
func plansIn(message string) (all []signedPlan) {
	for rest := "\n" + message; ; {
		_, after, found := strings.Cut(rest, "\n"+planHead)
		if !found {
			return all
		}
		text := planHead + after
		next := len(text)
		if i := strings.Index(text[1:], "\n"+planHead); i >= 0 {
			next = i + 1
		}
		text, rest = text[:next], text[next:]
		text, signed, _ := strings.Cut(text, signature)
		if armor, _, whole := strings.Cut(signed, signatureEnd); whole {
			signed = signature + armor + signatureEnd + "\n"
		} else {
			signed = ""
		}
		all = append(all, signedPlan{text, signed})
	}
}

// ChangePlans are the plans the commits of a change carry, oldest first: the
// ones that lead to commit and not to base, the tree it lands on. Each must
// be signed by a signer the clone allows, or a change could widen the plan
// it is held to.
func (c *Checkout) ChangePlans(ctx context.Context, base, commit string) ([]ChangePlan, error) {
	carried, err := c.repo.Messages(ctx, commit, base, planHead)
	if err != nil {
		return nil, err
	}
	var plans []ChangePlan
	var texts []string
	for _, m := range carried {
		for _, s := range plansIn(m.Text) {
			var p ChangePlan
			err := c.repo.Signed(ctx, []byte(s.text), []byte(s.signature), PlanSigner)
			if err == nil {
				p, err = parsePlan(s.text)
			}
			if err != nil {
				return nil, fmt.Errorf("the plan in commit %.12s: %w", m.Commit, err)
			}
			plans, texts = append(plans, p), append(texts, s.text)
		}
	}
	if len(plans) == 0 {
		return nil, nil
	}
	if shallow, err := c.Shallow(); err != nil {
		return nil, err
	} else if shallow {
		return nil, errors.New("the change carries a plan, and this clone is too shallow to say if another change used it: fetch its history")
	}
	landed, err := c.repo.Messages(ctx, base, "", planHead)
	if err != nil {
		return nil, err
	}
	for _, m := range landed {
		for _, s := range plansIn(m.Text) {
			if i := slices.Index(texts, s.text); i >= 0 {
				plans[i].Spent = true
			}
		}
	}
	return plans, nil
}

// Touched are the paths a change touched, from one commit to another. A file
// that moved gives both of its paths.
func (c *Checkout) Touched(ctx context.Context, from, to string) ([]string, error) {
	return c.repo.Differ(ctx, from, to)
}
