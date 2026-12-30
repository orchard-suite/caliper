package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/history"
	"github.com/orchard-suite/caliper/internal/read"
	"github.com/orchard-suite/caliper/internal/ties"
)

func runTies(c *call) int {
	t, fs := newTarget(c)
	t.takesWord("part", "a file or directory by its path from the repository's root, or a package by its name")
	show := fs.String("show", "", "one `section` of a part's answer, at full length: used-by, uses, changes, or reach")
	from := fs.Int("from", 1, "the `row` to start at")
	if code, ok := t.parse(); !ok {
		return code
	}
	if t.word == "" && *show != "" {
		return t.refuse(errors.New("--show is of one part, and none is named"))
	}
	if t.word != "" && *show == "" && *from != 1 {
		return t.refuse(errors.New("--from needs --show, to say which section"))
	}
	if *show != "" && !slices.Contains(sectionNames, *show) {
		return t.refuse(fmt.Errorf("--show %q is none of %s", *show, strings.Join(sectionNames, ", ")))
	}
	m, err := t.read(read.History)
	if err != nil {
		return t.fail(err)
	}
	if t.word == "" {
		return t.pairs(history.Together(m), *from)
	}
	part, err := ties.Find(m, t.word)
	if err != nil {
		return t.fail(fmt.Errorf("%w, at %s", err, t.name()))
	}
	return t.part(ties.Of(m, part), *show, *from)
}

// pairs answers for a whole repository: the files that change together with
// no link between them.
func (t *target) pairs(together history.Ties, from int) int {
	pairs := together.Hidden
	if from < 1 || from > max(1, len(pairs)) {
		return t.refuse(fmt.Errorf("--from %d is not one of the %d pairs", from, len(pairs)))
	}
	head := fmt.Sprintf("%s often change together with no link between them, at %s.\n", count(len(pairs), "pair of files", "pairs of files"), t.name())
	if together.Links {
		head += count(len(together.Linked), "more is", "more are") + " left out, since a link explains them.\n"
	} else {
		head += "No reader found links in this code, so some of these may have one.\n"
	}
	table := [][]string{{"pair", "together", "either", "files"}}
	for i, p := range pairs {
		table = append(table, []string{strconv.Itoa(i + 1), strconv.Itoa(p.Both), strconv.Itoa(p.Either), short(p.A.Label()) + "  " + short(p.B.Label())})
	}
	head, rows := headed(head+t.cutOff(), table)
	fmt.Fprint(t.call.stdout, page(head, rows, from, func(next int) string { return t.again("from", strconv.Itoa(next)) }))
	return exitOK
}

// section is one list of a part's answer.
type section struct {
	name  string
	title string
	table [][]string // its first row names the columns
}

// sectionNames are the sections, in the order an answer has them.
var sectionNames = []string{"used-by", "uses", "changes", "reach"}

// part answers for one part: every section, each cut to its share of the
// answer, or one section alone.
func (t *target) part(got ties.Ties, show string, from int) int {
	sections := sectionsOf(got)
	head := t.partHead(got)
	if show != "" {
		s := sections[slices.Index(sectionNames, show)]
		if rows := len(s.table) - 1; from < 1 || from > max(1, rows) {
			return t.refuse(fmt.Errorf("--from %d is not one of the %d rows", from, rows))
		}
		head, rows := headed(head+"\n"+s.title+"\n", s.table)
		fmt.Fprint(t.call.stdout, page(head, rows, from, func(next int) string { return t.again("from", strconv.Itoa(next)) }))
		return exitOK
	}
	out := head
	if !got.Read {
		// A list of links nobody read would say there are none.
		sections = slices.DeleteFunc(sections, func(s section) bool { return s.name != "changes" })
	}
	for i, s := range sections {
		// What a short section leaves goes to the ones after it.
		share := (answerLimit - len(out)) / (len(sections) - i)
		head, rows := headed("\n"+s.title+"\n", s.table)
		out += cut(head, rows, 1, share, false, func(next int) string {
			return t.again("show", s.name, "from", strconv.Itoa(next))
		})
	}
	fmt.Fprint(t.call.stdout, out)
	return exitOK
}

// headed puts a table's own head under the words before it, and answers its
// rows. An empty table has no head.
func headed(head string, table [][]string) (string, []string) {
	lines := align(table)
	if len(lines) > 1 {
		head += lines[0] + "\n"
	}
	return head, lines[1:]
}

// partHead says which part the answer is of, and what bounds it.
func (t *target) partHead(got ties.Ties) string {
	var b strings.Builder
	b.WriteString(partLabel(got.Part.ID))
	if chain := got.Part.ID.Toolchain(); chain != "" && chain != history.Directory {
		b.WriteString(" (" + chain + ")")
	}
	if got.Part.ID.Grain() != facts.GrainFile {
		b.WriteString(", " + count(len(got.Part.Files), "file", "files"))
	}
	fmt.Fprintf(&b, ", at %s.\n", t.name())
	if !got.Whole.IsZero() {
		fmt.Fprintf(&b, "Links lead to the whole of %s, which holds it, so what uses it and what a change reaches are said of that.\n", partLabel(got.Whole))
	}
	if !got.Read {
		b.WriteString("No reader found a link to or from this code, so what it uses, what uses it, and what a change reaches are not known.\n")
	}
	return b.String() + t.cutOff()
}

func (t *target) cutOff() string {
	if t.shallow {
		return "This clone's history is cut off, so older changes are not counted.\n"
	}
	return ""
}

func sectionsOf(got ties.Ties) []section {
	usedBy := section{"used-by", "Used by " + count(len(got.UsedBy), "part", "parts") + ".", [][]string{{"files", "tests", "part"}}}
	for _, u := range got.UsedBy {
		usedBy.table = append(usedBy.table, []string{strconv.Itoa(u.Files), strconv.Itoa(u.Tests), partLabel(u.ID)})
	}

	held := 0
	uses := section{name: "uses", table: [][]string{{"files", "from", "part"}}}
	for _, u := range got.Uses {
		from := u.ID.Toolchain()
		if u.Held {
			held++
			from = "here"
		}
		uses.table = append(uses.table, []string{strconv.Itoa(u.Files), from, partLabel(u.ID)})
	}
	uses.title = fmt.Sprintf("Uses %s, %d of them held here.", count(len(got.Uses), "part", "parts"), held)

	unlinked := 0
	changes := section{name: "changes", table: [][]string{{"together", "either", "link", "files"}}}
	for _, p := range got.Changes {
		link := "yes"
		if !p.Linked {
			unlinked++
			link = "no"
		}
		names := short(p.B.Label())
		if got.Part.ID.Grain() != facts.GrainFile {
			names = short(p.A.Label()) + "  " + names
		}
		changes.table = append(changes.table, []string{strconv.Itoa(p.Both), strconv.Itoa(p.Either), link, names})
	}
	changes.title = fmt.Sprintf("Often changes with %s outside it, %d with no link to say why.",
		count(len(got.Changes), "file", "files"), unlinked)
	if got.Part.ID.Grain() != facts.GrainFile {
		changes.title = fmt.Sprintf("%s often change together across its edge, %d with no link to say why.",
			count(len(got.Changes), "pair of files", "pairs of files"), unlinked)
	}

	tests := got.OwnTests
	reach := section{name: "reach", table: [][]string{{"steps", "tests", "part"}}}
	for _, r := range got.Reach {
		tests += r.Tests
		label := partLabel(r.ID)
		if r.OnlyTests && r.ID.Grain() != facts.GrainFile {
			label += "  (its tests alone)"
		}
		reach.table = append(reach.table, []string{strconv.Itoa(r.Steps), strconv.Itoa(r.Tests), label})
	}
	reach.title = fmt.Sprintf("A change can reach %s, with %s behind it, %d of them its own.",
		count(len(got.Reach), "more part", "more parts"), count(tests, "test file", "test files"), got.OwnTests)
	return []section{usedBy, uses, changes, reach}
}

// partLabel names any part to a person.
func partLabel(id facts.ID) string {
	if id.Grain() == facts.GrainRepository {
		return "the repository"
	}
	return short(moduleLabel(id))
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
