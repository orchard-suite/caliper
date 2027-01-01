package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/review"
	"github.com/orchard-suite/caliper/internal/sarif"
)

// runReview shows what the AI reviewer found and read. With what a model
// claimed, it holds each claim to the code and keeps what stands. It calls no
// model: skills/security-review does, and asks this between its two passes.
func runReview(c *call) int {
	t, fs := newTarget(c)
	due := fs.Bool("due", false, "print the files to read again, one to a line, and nothing when none is due; the line . means all")
	claims := fs.String("claims", "", "the `transcript` of a first pass, to hold to the code")
	ask := fs.String("ask", "", "with --claims, write what the second pass is to prove wrong to this `file`, print how many, and keep nothing")
	verdicts := fs.String("verdicts", "", "with --claims, the `transcript` of the second pass; left out, every claim is unsure")
	out := fs.String("sarif", "", "write the review to this `file` too, in SARIF")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	switch {
	case *claims == "" && (*ask != "" || *verdicts != ""):
		return t.refuse(errors.New("--ask and --verdicts go with --claims"))
	case *ask != "" && (*verdicts != "" || *out != ""):
		return t.refuse(errors.New("--ask comes before the second pass, so there is no verdict and no review to write yet"))
	case *due && (*claims != "" || *out != ""):
		return t.refuse(errors.New("--due stands alone"))
	}
	t.reviews = true
	// What scanners found is beside the point of a review that cost money, so no
	// fault in their file may lose it.
	t.findings = !*due && *claims == ""
	var head string
	var rows []string
	err := t.open(func(checkout *read.Checkout) (err error) {
		if *claims != "" && t.edited {
			return errors.New("a review is of a commit, and this working tree holds edits; the reviewer reads a worktree of its own")
		}
		m, err := t.mapOf(checkout, t.commit, nil)
		if err != nil {
			return err
		}
		changed := t.changedSince(checkout)
		if *due {
			rows = dueRows(review.DueOn(m, changed))
			return nil
		}
		record := t.record
		if *claims != "" {
			r, files, err := t.held(checkout, m, *claims)
			if err != nil {
				return err
			}
			for _, why := range r.Refused {
				fmt.Fprintf(c.stderr, "caliper review: left out, %s\n", why)
			}
			if *ask != "" {
				text, err := json.MarshalIndent(r.Questions, "", " ")
				if err == nil {
					err = read.WriteWhole(*ask, text)
				}
				rows = []string{strconv.Itoa(len(r.Questions))}
				return err
			}
			if record, err = t.settle(checkout, r, files, *verdicts); err != nil {
				return err
			}
			if err := t.keepReview(checkout, m, record); err != nil {
				return err
			}
		}
		if *out != "" {
			if record == nil {
				return errors.New("no review was made in this clone, so there is none to write")
			}
			text, err := reviewText(m, record)
			if err == nil {
				err = read.WriteWhole(*out, text)
			}
			if err != nil {
				return err
			}
		}
		files := t.filesAt(checkout, t.commit)
		head, rows = reviewHead(t, m, record, files), reviewRows(m, record, files, review.Parts(m, changed))
		return nil
	})
	if err != nil {
		return t.fail(err)
	}
	if *due || *ask != "" {
		for _, row := range rows {
			fmt.Fprintln(c.stdout, row)
		}
		return exitOK
	}
	if *from < 1 || *from > max(1, len(rows)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", *from, len(rows)))
	}
	fmt.Fprint(c.stdout, page(head, rows, *from, func(next int) string {
		// The claims are kept by now, so the next page only shows them.
		line := "caliper review"
		if t.repo != "." {
			line += " --repo " + quote(t.repo)
		}
		if t.at != "" {
			line += " --at " + quote(t.commit)
		}
		return line + " --from " + strconv.Itoa(next)
	}))
	return exitOK
}

// filesAt answers the text of each file of a commit, read once.
func (t *target) filesAt(c *read.Checkout, commit string) review.Files {
	type file struct {
		text string
		held bool
	}
	known := map[string]file{}
	return func(path string) (string, bool) {
		f, asked := known[path]
		if !asked {
			// Only the files a claim names are read. One that does not read is
			// one the claim cannot rest on.
			held, _ := c.Tree(t.call.ctx, commit, func(p string) bool { return p == path })
			f.text, f.held = held[path]
			known[path] = f
		}
		return f.text, f.held
	}
}

// addReview puts on a map what the last review here and the last landing say
// the reviewer found and read. A review is no reason for another answer to
// fail, so one that does not read is told and passed over.
func (t *target) addReview(c *read.Checkout, m *facts.Map, commit string) error {
	now, err := c.Now(t.call.ctx, commit)
	if err != nil {
		return err
	}
	from := []*facts.Map{m}
	if kept, err := c.LastKept(t.call.ctx, commit); err != nil {
		t.warn(err)
	} else {
		from = append(from, kept)
	}
	if now {
		here, err := t.reviewed(c, m, commit)
		if err != nil {
			t.warn(fmt.Errorf("the last review made here: %w", err))
		} else if here != nil {
			from = append(from, here)
		}
	}
	return m.SetReview(from...)
}

func (t *target) warn(err error) {
	fmt.Fprintf(t.call.stderr, "caliper %s: passed over: %v\n", t.call.verb, err)
}

// reviewed answers the facts of the last review made in this clone as they
// stand at a commit, and nil when there is none. It keeps the record itself
// for whoever shows it.
func (t *target) reviewed(c *read.Checkout, m *facts.Map, commit string) (*facts.Map, error) {
	text, err := c.Review()
	if err != nil || text == nil {
		return nil, err
	}
	was, err := sarif.Record(text)
	if err != nil {
		return nil, err
	}
	next, err := c.Next(t.call.ctx, was.Commit, commit)
	if err != nil {
		return nil, err
	}
	now := was.At(commit, next, t.filesAt(c, commit))
	t.record = &now
	return now.Facts(m)
}

// changedSince answers which files changed between a commit and what was read.
func (t *target) changedSince(c *read.Checkout) review.Changed {
	type since struct {
		files map[facts.ID]bool
		held  bool
	}
	known := map[string]since{}
	return func(commit string) (map[facts.ID]bool, bool) {
		s, asked := known[commit]
		if !asked {
			paths, err := c.Touched(t.call.ctx, commit, t.commit)
			s = since{map[facts.ID]bool{}, err == nil}
			for _, p := range paths {
				s.files[facts.File(p)] = true
			}
			known[commit] = s
		}
		return s.files, s.held
	}
}

// held reads a first pass and holds it to the code.
func (t *target) held(c *read.Checkout, m *facts.Map, file string) (*review.Review, review.Files, error) {
	pass, err := t.pass(c, file)
	if err != nil {
		return nil, nil, err
	}
	files := t.filesAt(c, t.commit)
	r, err := review.Start(pass, t.record, m, files, t.commit, time.Now().Unix())
	return r, files, err
}

func (t *target) pass(c *read.Checkout, file string) (review.Pass, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return review.Pass{}, err
	}
	within, err := c.Within(t.call.ctx)
	if err != nil {
		return review.Pass{}, err
	}
	pass, err := review.ReadPass(text, within)
	if err != nil {
		err = fmt.Errorf("%s: %w", file, err)
	}
	return pass, err
}

// settle answers the record with the second pass's word on each claim. A
// second pass that failed settled nothing, and the first one still counts.
func (t *target) settle(c *read.Checkout, r *review.Review, files review.Files, verdicts string) (*review.Record, error) {
	var second *review.Pass
	if verdicts != "" {
		pass, err := t.pass(c, verdicts)
		if err != nil {
			t.warn(fmt.Errorf("the second pass: %w", err))
		} else {
			second = &pass
		}
	}
	record := r.Settle(second, files, func(commit string) review.Files {
		if _, err := c.Commit(t.call.ctx, commit); err != nil {
			return nil
		}
		return t.filesAt(c, commit)
	})
	return &record, nil
}

// keepReview keeps a review in the clone, for the next one to go on from and
// for the next landing to keep, and puts what it says on the map.
func (t *target) keepReview(c *read.Checkout, m *facts.Map, record *review.Record) error {
	text, err := reviewText(m, record)
	if err != nil {
		return err
	}
	if err := c.KeepReview(text); err != nil {
		return err
	}
	now, err := record.Facts(m)
	if err != nil {
		return err
	}
	return m.SetReview(m.Clone(), now)
}

func reviewText(m *facts.Map, record *review.Record) ([]byte, error) {
	now, err := record.Facts(m)
	if err != nil {
		return nil, err
	}
	return sarif.OfReview(*record, now.Looks(), Version)
}

func dueRows(due []review.Due, known bool) []string {
	if !known {
		return []string{"."}
	}
	var rows []string
	for _, d := range due {
		rows = append(rows, d.Entry.Path())
		for _, file := range d.Changed {
			rows = append(rows, file.Path())
		}
	}
	slices.Sort(rows)
	return slices.Compact(rows)
}

func reviewHead(t *target, m *facts.Map, r *review.Record, files review.Files) string {
	var b strings.Builder
	entries, unsure := 0, 0
	read := false
	for _, l := range m.Looks() {
		if l.How == facts.Reviewer {
			read = true
			unsure += l.Unsure
			if l.Entry {
				entries++
			}
		}
	}
	found := 0
	for _, f := range m.Findings() {
		if f.Checker == facts.Reviewer {
			found += f.Count
		}
	}
	fmt.Fprintf(&b, "What the AI reviewer knows of %s.\n", t.name())
	switch {
	case !read && r == nil:
		b.WriteString("It has read nothing here, so what it would find is not known.\n")
	case r == nil:
		fmt.Fprintf(&b, "%d found and %d unsure, in code requests enter through %s. What each one is stayed in the clone that reviewed it.\n",
			found, unsure, count(entries, "file", "files"))
	default:
		fmt.Fprintf(&b, "%d found, %d unsure, and %d proved wrong. Requests enter at %s it read.\n",
			len(r.Of(review.Found)), len(r.Of(review.Unsure)), len(r.Of(review.Wrong)), count(len(r.Entries), "place", "places"))
		if fixed := r.Of(review.Fixed); len(fixed) > 0 {
			bare := len(slices.DeleteFunc(fixed, func(c review.Settled) bool { return c.Ruled(files) }))
			fmt.Fprintf(&b, "%d fixed", len(fixed))
			if bare > 0 {
				fmt.Fprintf(&b, ", %d with no scanner rule to stop its return", bare)
			}
			b.WriteString(".\n")
		}
		if r.Unproven > 0 {
			fmt.Fprintf(&b, "The last review left out %s the code does not bear out.\n", count(r.Unproven, "claim", "claims"))
		}
		if r.Ended > 0 {
			fmt.Fprintf(&b, "It ended %s whose code had changed, after it read the file again.\n", count(r.Ended, "earlier claim", "earlier claims"))
		}
		fmt.Fprintf(&b, "Last review: %s, by %s", day(r.When), r.Model)
		if r.Second != "" {
			fmt.Fprintf(&b, ", and %s tried to prove it wrong", r.Second)
		}
		b.WriteString(".\n")
	}
	b.WriteString("This is a model's word. It stops no change.\n")
	if !t.findings {
		return b.String()
	}
	scanners := slices.DeleteFunc(m.Ran(), func(name string) bool { return name == facts.Reviewer })
	if len(scanners) > 0 {
		fmt.Fprintf(&b, "By rules, all of it was looked at by: %s.\n", strings.Join(scanners, ", "))
	} else {
		b.WriteString("By rules: not known, since no scanner's findings were kept or brought.\n")
	}
	return b.String()
}

func placeText(file string, first, last int) string {
	if last > first {
		return fmt.Sprintf("%s:%d-%d", file, first, last)
	}
	return fmt.Sprintf("%s:%d", file, first)
}

// claimRow is one claim, as one row, so a page never cuts it in two.
func claimRow(c review.Settled, files review.Files) string {
	rows := []string{fmt.Sprintf("  %s %s  %s", c.Claim.Rule(), placeText(c.At.File, c.At.First, c.At.Last), c.Says), "    name: " + c.Name}
	switch {
	case c.Ruled(files):
		rows = append(rows, "    rule: "+c.Rule.File)
	case c.State == review.Fixed || c.Changed():
		rows = append(rows, "    rule: none yet")
	}
	if c.State == review.Fixed {
		return strings.Join(append(rows, "    fixed: "+c.Why), "\n")
	}
	if c.State != review.Wrong {
		var steps []string
		for _, s := range c.Path {
			steps = append(steps, fmt.Sprintf("%s:%d", s.File, s.Line))
		}
		rows = append(rows, "    gains: "+c.Gains, "    path: "+strings.Join(steps, " > "))
	}
	if c.State == review.Unsure {
		rows = append(rows, "    unsure: "+c.Why)
	}
	if c.State == review.Wrong {
		rows = append(rows, fmt.Sprintf("    guard: %s:%d %s", c.Guard.File, c.Guard.Line, c.Why))
	}
	return strings.Join(rows, "\n")
}

func reviewRows(m *facts.Map, r *review.Record, files review.Files, parts []review.Part) []string {
	var rows []string
	if r != nil {
		for _, s := range []struct {
			state review.State
			title string
		}{{review.Found, "found"}, {review.Unsure, "unsure"}, {review.Wrong, "proved wrong"}, {review.Fixed, "fixed"}} {
			of := r.Of(s.state)
			if s.state == review.Fixed && len(of) == 0 {
				continue
			}
			rows = append(rows, fmt.Sprintf("%s (%d)", s.title, len(of)))
			for _, c := range of {
				rows = append(rows, claimRow(c, files))
			}
		}
		rows = append(rows, fmt.Sprintf("where requests enter (%d)", len(r.Entries)))
		for _, e := range r.Entries {
			rows = append(rows, fmt.Sprintf("  %s:%d  %s", e.File, e.Line, e.Does))
		}
	} else {
		for _, f := range m.Findings() {
			if f.Checker == facts.Reviewer {
				rows = append(rows, fmt.Sprintf("found  %s %s, %s", f.Rule, f.Part.Label(), count(f.Count, "time", "times")))
			}
		}
	}
	rows = append(rows, fmt.Sprintf("parts (%d)", len(parts)))
	for _, p := range parts {
		rows = append(rows, "  "+history.Label(p.Module)+"  "+partState(p))
	}
	return rows
}

// partState says how much of a part was read, and when. A part with a claim on
// it is no less read for that.
func partState(p review.Part) string {
	if p.Read+p.Changed == 0 {
		return "not read"
	}
	text := fmt.Sprintf("read %d of %s, last at %.12s on %s", p.Read, count(p.Files, "file", "files"), p.Commit, day(p.When))
	if p.Changed > 0 {
		text += fmt.Sprintf("; %d changed since", p.Changed)
	}
	return text
}
