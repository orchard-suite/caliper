package hub

// Blueprint is a kind of thing in the catalog, as a source offers it. A hub
// that has the kind gains the fields it lacks, and keeps all it has.
type Blueprint struct {
	ID          string              `json:"id"`
	Title       string              `json:"title"`
	Description string              `json:"description,omitempty"`
	Fields      map[string]Field    `json:"fields"`
	Relations   map[string]Relation `json:"relations,omitempty"`
}

// Field is one field of a blueprint.
type Field struct {
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
	// Overridable is false for what only a source writes.
	Overridable *bool    `json:"overridable,omitempty"`
	Calculation string   `json:"calculation,omitempty"`
	History     *History `json:"history,omitempty"`
	Budget      *Budget  `json:"budget,omitempty"`
	// Light names the number whose budget this field judges.
	Light string `json:"light,omitempty"`
}

// History is how long a number's past is kept, or which number's past a trend
// shows.
type History struct {
	Keep  string `json:"keep,omitempty"`
	Of    string `json:"of,omitempty"`
	Every string `json:"every,omitempty"`
	Last  string `json:"last,omitempty"`
}

// Budget is the most a number should be, which the hub reads from a field.
type Budget struct {
	Max struct {
		Field string `json:"field"`
	} `json:"max"`
}

// Relation is one way a blueprint ties to another.
type Relation struct {
	Target       string `json:"target"`
	Title        string `json:"title"`
	InverseTitle string `json:"inverseTitle,omitempty"`
	Required     bool   `json:"required,omitempty"`
}

// The blueprints Caliper writes.
const (
	repositoryKind = "sw_repository"
	lawKind        = "caliper_law"
)

// The fields of a repository.
const (
	changeSpread = "structure_change_spread"
	oldBreaks    = "structure_old_breaks"
	hiddenTies   = "structure_hidden_ties"
	commitField  = "structure_commit"
	findings     = "findings_total"
	kinds        = "findings_by_kind"
	checkers     = "findings_checkers"
	foundText    = "findings_evidence"
)

// read is the field Caliper writes a number to. The hub keeps a past only for
// a number it works out itself, so the number people read, budget, and judge
// is worked out from this one.
func read(number string) string { return number + "_read" }

// keep is how long the hub keeps a number's past: two years.
const keep = "730d"

func number(title, says string) Field { return Field{Type: "number", Title: title, Description: says} }

// written is a field only Caliper writes.
func written(kind, title, says string) Field {
	no := false
	return Field{Type: kind, Title: title, Description: says, Overridable: &no}
}

// pair adds a number with a past, and the field it is worked out from.
func pair(fields map[string]Field, name string, n Field) {
	fields[read(name)] = written("number", n.Title+", as sent", "What caliper push last sent. Read "+n.Title+" in its place, which keeps its past.")
	n.Calculation, n.History = read(name), &History{Keep: keep}
	fields[name] = n
}

// blueprints are what Caliper offers a hub.
func blueprints() []Blueprint {
	fields := map[string]Field{
		commitField: written("string", "Structure read at", "The commit the structure numbers were read from."),
		kinds:       written("array", "Findings by kind", "How many times each rule of each checker was met. Empty when no checker is known to have run."),
	}
	fields[checkers] = written("array", "Checkers that looked", "The checkers that say they ran, those that found nothing too. Empty when none is known to have run.")
	fields[foundText] = written("string", "Findings, the most met", "The kinds of finding met most, in words.")
	pair(fields, findings, number("Findings", "What the repository's own checkers found. Empty when none is known to have run."))
	for _, n := range []struct{ name, title, says string }{
		{changeSpread, "Change spread", "How many modules a typical change touches."},
		{oldBreaks, "Old breaks", "How many breaks of the repository's own laws about structure stand."},
		{hiddenTies, "Hidden ties", "How many pairs of files often change together with no link between them."},
	} {
		f := number(n.title, n.says+" Empty when it cannot be known.")
		f.Budget = &Budget{}
		f.Budget.Max.Field = n.name + "_budget"
		pair(fields, n.name, f)
		fields[n.name+"_budget"] = number(n.title+" budget", "The most it should be. The repository's owner sets it, and Caliper never does.")
		fields[n.name+"_light"] = Field{Type: "enum", Title: n.title + " light", Light: n.name}
		fields[n.name+"_trend"] = Field{Type: "trend", Title: n.title + " by week", History: &History{Of: n.name, Every: "1w", Last: "52w"}}
		fields[n.name+"_evidence"] = written("markdown", n.title+": what it is made of", "")
		fields[n.name+"_cut"] = written("markdown", n.title+": the cheapest cut", "The cheapest way known to lower it, and how sure that is.")
	}
	return []Blueprint{
		{ID: repositoryKind, Title: "Repository", Fields: fields},
		{
			ID: lawKind, Title: "Structure law",
			Description: "A law a repository wrote for its own structure, and how its code stands against it.",
			Fields: map[string]Field{
				"says":   written("string", "Says", "What the law means."),
				"source": written("string", "Source", "The decision, the escape, or the correction the law comes from."),
				"fix":    written("string", "Fix", "How to end a break."),
				"result": {Type: "enum", Title: "Result", Values: []string{"holds", "broken", "unjudged"},
					Description: "Unjudged when it could not be judged in full, or when nothing could break it.", Overridable: new(bool)},
				"breaks": written("number", "Breaks", "How many breaks stand. Empty when the law could not be judged."),
				"limit":  written("number", "Ceiling", "The most breaks the law may have. Empty when it names none."),
				"over":   written("boolean", "Over its ceiling", ""),
				"parts":  written("array", "Parts that break it", "Each package, module, or Terraform root that breaks the law, and how many times. What a checker found in no file counts on the repository."),
				"commit": written("string", "Read at", "The commit it was judged at."),
			},
			Relations: map[string]Relation{
				"repository": {Target: repositoryKind, Title: "Repository", InverseTitle: "Structure laws", Required: true},
			},
		},
	}
}
