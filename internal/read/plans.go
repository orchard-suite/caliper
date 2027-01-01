package read

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/terraform"
)

// plansReader names the reader on each link it makes.
const plansReader = "plans"

// Plans puts on a map the links between Terraform roots that a plan
// resolved: which root reads what another makes, where the code finds it by
// looking it up. It reads the records the infra tool wrote beside each
// apply, from the folder named. It runs no plan and holds no sign-in.
//
// The records are no part of a commit, so this joins a map after every
// reader and is never cached. They say how things are now, so they speak
// for the working tree and for HEAD alone. Any other commit, and any read
// with no folder, gets the links kept with the last landing at or before it.
func (c *Checkout) Plans(ctx context.Context, m *facts.Map, commit, folder string) error {
	plans, err := c.plans(ctx, m, commit, folder)
	if err != nil || plans == nil {
		return err
	}
	// Records come from many repositories, and a root kept here once may be
	// gone. A link is this repository's when it holds one of the ends.
	for _, l := range plans.Links() {
		if !holds(m, l.From) && !holds(m, l.To) {
			continue
		}
		for _, end := range []facts.ID{l.From, l.To} {
			if err := m.AddPart(facts.Part{ID: end}); err != nil {
				return err
			}
		}
		if err := m.AddLink(l); err != nil {
			return err
		}
	}
	return nil
}

// holds says a part is on the map and the repository holds it.
func holds(m *facts.Map, id facts.ID) bool {
	p, held := m.Part(id)
	return held && !p.In.IsZero()
}

func (c *Checkout) plans(ctx context.Context, m *facts.Map, commit, folder string) (*facts.Map, error) {
	head, err := c.repo.Commit(ctx, "HEAD")
	if err != nil {
		return nil, err
	}
	if folder != "" && (commit == head || commit == c.edits) {
		return c.brought(ctx, m, commit, folder)
	}
	if commit == c.edits {
		commit = c.head
	}
	kept, _, err := c.kept(ctx, commit)
	return kept, err
}

// brought answers the links in a folder of records that one of this
// repository's roots is an end of.
func (c *Checkout) brought(ctx context.Context, m *facts.Map, commit, folder string) (*facts.Map, error) {
	records, err := readRecords(folder)
	if err != nil {
		return nil, err
	}
	keepers, err := c.keepers(ctx, commit)
	if err != nil {
		return nil, err
	}
	// A root on the map goes by its name there. A record that names none is
	// told by where the code here keeps its state. Any other is elsewhere.
	parts := func(e terraform.End) []facts.ID {
		root := facts.Unit(TerraformRoot, e.Root)
		if e.Root != "" && holds(m, root) {
			return []facts.ID{root}
		}
		if here := keepers[e.State]; e.State != "" && len(here) > 0 {
			return here
		}
		if e.Root != "" {
			return []facts.ID{root}
		}
		return []facts.ID{facts.Unit(TerraformState, string(e.State))}
	}
	out := facts.New()
	for _, tie := range terraform.Resolve(records) {
		for _, from := range parts(tie.From) {
			for _, to := range parts(tie.To) {
				if from == to || !holds(m, from) && !holds(m, to) {
					continue
				}
				if err := out.AddLink(facts.Link{From: from, To: to, Kind: facts.Reads,
					Sources: []facts.Source{{Provenance: facts.Resolved, Reader: plansReader}}}); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

// readRecords reads every record in a folder and the folders in it. A record
// that does not read is refused, since the links it held would look gone.
func readRecords(folder string) ([]terraform.Record, error) {
	var records []terraform.Record
	err := filepath.WalkDir(folder, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), terraform.RecordSuffix) {
			return err
		}
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		r, err := terraform.ReadRecord(text)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		records = append(records, r)
		return nil
	})
	if err == nil && len(records) == 0 {
		err = fmt.Errorf("%s holds no file whose name ends in %s", folder, terraform.RecordSuffix)
	}
	return records, err
}

// keepers are the roots a commit's code keeps each state in.
func (c *Checkout) keepers(ctx context.Context, commit string) (map[terraform.State][]facts.ID, error) {
	name, err := repositoryKey(ctx, c.source())
	if err != nil {
		return nil, err
	}
	type found = map[terraform.State][]facts.ID
	return cached(c, []string{"keepers", strconv.Itoa(Terraform.Version), commit, name},
		func(text []byte) (f found, err error) { return f, json.Unmarshal(text, &f) },
		func(f found) ([]byte, error) { return json.Marshal(f) },
		func() (found, error) {
			code, err := terraformCode(ctx, c.source(), commit)
			if err != nil {
				return nil, err
			}
			_, keeps := code.named(name)
			return keeps, nil
		})
}

// KeptRef is the notes ref that holds what git cannot give again about each
// landing. Whoever lands signs the text Keep answers and puts it there, in
// one push with the commit.
const KeptRef = "refs/notes/caliper"

// keptHead opens the text of a kept map. Its number goes up when the lines
// before the map change; the map says its own format.
const keptHead = "caliper kept map v1"

// signature opens the signature that follows a signed note's text.
const signature = "-----BEGIN SSH SIGNATURE-----"

// Brought is what a landing has to keep: where the files other tools left are,
// a folder of the infra tool's records and a file or a folder of SARIF, and
// what the last review made here comes to at HEAD. An empty one was not
// brought.
type Brought struct {
	Plans, Findings string
	Review          *facts.Map
}

// Keep answers what a landing at HEAD must keep: the facts of it that git
// cannot give again, as the text of a note on it. It answers no text when
// the last one kept still says the same, since a commit with no note of its
// own has the facts of the last landing before it. A kind of fact nobody
// brought stays as it was last kept, since one note holds them all. m is the
// map at HEAD, and now holds all that is to be kept, even with no text.
func (c *Checkout) Keep(ctx context.Context, m *facts.Map, from Brought) (text []byte, now *facts.Map, err error) {
	now = facts.New()
	if from == (Brought{}) {
		return nil, now, nil
	}
	head, err := c.repo.Commit(ctx, "HEAD")
	if err != nil {
		return nil, nil, err
	}
	// A note that does not read back is replaced by one that does.
	was, unread := c.landed(ctx, head)
	if unread != nil {
		was = facts.New()
	}
	plans, found := was, was
	if from.Plans != "" {
		if plans, err = c.brought(ctx, m, head, from.Plans); err != nil {
			return nil, nil, fmt.Errorf("the plans reader: %w", err)
		}
	}
	if from.Findings != "" {
		if found, err = c.found(ctx, m, from.Findings); err != nil {
			return nil, nil, fmt.Errorf("the findings reader: %w", err)
		}
	}
	for _, l := range plans.Links() {
		if err := now.AddLink(l); err != nil {
			return nil, nil, err
		}
	}
	if err := addFindings(now, found); err != nil {
		return nil, nil, err
	}
	// No landing runs the reviewer, so bringing what other checkers found ends
	// nothing it did.
	reviews := []*facts.Map{was, found}
	if from.Review != nil {
		reviews = append(reviews, from.Review)
	}
	if err := now.SetReview(reviews...); err != nil {
		return nil, nil, err
	}
	body, err := now.Encode()
	if err != nil {
		return nil, nil, err
	}
	if old, err := was.Encode(); unread == nil && err == nil && string(old) == string(body) {
		return nil, now, nil
	}
	tree, err := c.repo.Tree(ctx, head)
	if err != nil {
		return nil, nil, err
	}
	return slices.Concat([]byte(keptHead+"\ntree "+tree+"\n"), body), now, nil
}

// landed answers the facts kept with the last landing at or before a commit,
// each under the name its file has at that commit, and an empty map when none
// was kept. What was kept of a file that is gone since went with it.
func (c *Checkout) landed(ctx context.Context, commit string) (*facts.Map, error) {
	from := commit
	if commit == c.edits {
		from = c.head
	}
	m, at, err := c.kept(ctx, from)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return facts.New(), nil
	}
	if len(m.Findings()) == 0 && len(m.Looks()) == 0 {
		return m, nil // nothing else kept is named by a file
	}
	carried, err := c.Carry(ctx, m, at, commit)
	if err != nil {
		return nil, err
	}
	return carried.Kept, nil
}

// kept answers the facts kept with the last landing at or before a commit,
// and the commit they were kept on, and nil when none was kept. It holds a
// note to the commit it is on, and a guarded checkout asks who signed it too.
func (c *Checkout) kept(ctx context.Context, commit string) (m *facts.Map, at string, err error) {
	note, err := c.repo.NearestNote(ctx, KeptRef, commit)
	if err != nil || note == nil {
		return nil, "", err
	}
	bad := func(err error) error {
		return fmt.Errorf("the map kept in %s on %.12s: %w", KeptRef, note.Commit, err)
	}
	text, _, _ := strings.Cut(string(note.Text), signature)
	if c.guarded {
		if err := c.repo.Signed(ctx, []byte(text), note.Text[len(text):], KeptRef); err != nil {
			return nil, "", bad(err)
		}
	}
	head, rest, _ := strings.Cut(text, "\n")
	line, body, _ := strings.Cut(rest, "\n")
	if head != keptHead {
		return nil, "", bad(errors.New("this Caliper does not know its format"))
	}
	tree, err := c.repo.Tree(ctx, note.Commit)
	if err != nil {
		return nil, "", err
	}
	if line != "tree "+tree {
		return nil, "", bad(errors.New("it was kept for another commit"))
	}
	m, err = facts.Decode([]byte(body))
	if err != nil {
		return nil, "", bad(err)
	}
	return m, note.Commit, nil
}
