package read

import (
	"fmt"
	"os"

	"github.com/orchard-suite/caliper/internal/facts"
	"github.com/orchard-suite/caliper/internal/terraform"
)

// RootOrder puts on a map the order a company runs its Terraform roots in,
// read from the list the company keeps, in the file named. Caliper holds no
// list of its own: no name is no order. A root on the list and not on the map
// is another repository's, and adds nothing. The list is no part of the
// commit, so this joins a map after every reader and is never cached.
func RootOrder(m *facts.Map, file string) error {
	if file == "" {
		return nil
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("the list of Terraform roots: %w", err)
	}
	list, err := terraform.ReadList(text)
	if err != nil {
		return fmt.Errorf("the list of Terraform roots in %s: %w", file, err)
	}
	for _, l := range list {
		root := facts.Unit(TerraformRoot, l.Root)
		if _, held := m.Part(root); !held {
			continue
		}
		if err := m.AddMeasure(facts.Measure{Part: root, Kind: facts.KindOrder, Value: float64(l.Place), Reader: "roots"}); err != nil {
			return err
		}
	}
	return nil
}
