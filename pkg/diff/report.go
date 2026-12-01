package diff

// ChangeKind classifies the type of difference recorded for an Entry.
type ChangeKind string

const (
	// ChangeAdded indicates a value present only on the right side.
	ChangeAdded ChangeKind = "added"
	// ChangeRemoved indicates a value present only on the left side.
	ChangeRemoved ChangeKind = "removed"
	// ChangeModified indicates a value that differs between left and right.
	ChangeModified ChangeKind = "modified"
	// ChangeUnchanged indicates a value that is equal on both sides.
	ChangeUnchanged ChangeKind = "unchanged"
)

// Entry represents a single structural difference at a normalized path.
type Entry struct {
	Group  string     `json:"group,omitempty" yaml:"group,omitempty"`
	Path   string     `json:"path" yaml:"path"`
	Kind   ChangeKind `json:"kind" yaml:"kind"`
	Before any        `json:"before,omitempty" yaml:"before,omitempty"`
	After  any        `json:"after,omitempty" yaml:"after,omitempty"`
	Detail string     `json:"detail,omitempty" yaml:"detail,omitempty"`
}

// Summary holds aggregate entry counts for a Report.
type Summary struct {
	Total     int `json:"total" yaml:"total"`
	Added     int `json:"added" yaml:"added"`
	Removed   int `json:"removed" yaml:"removed"`
	Modified  int `json:"modified" yaml:"modified"`
	Unchanged int `json:"unchanged,omitempty" yaml:"unchanged,omitempty"`
}

// Report describes the structural differences between two inputs.
type Report struct {
	Kind     string  `json:"kind" yaml:"kind"`
	LeftRef  string  `json:"leftRef,omitempty" yaml:"leftRef,omitempty"`
	RightRef string  `json:"rightRef,omitempty" yaml:"rightRef,omitempty"`
	Entries  []Entry `json:"entries" yaml:"entries"`
	Summary  Summary `json:"summary" yaml:"summary"`
}

// New creates an empty Report with a non-nil Entries slice so JSON marshaling
// always emits "[]" rather than "null".
func New(kind, leftRef, rightRef string) *Report {
	return &Report{
		Kind:     kind,
		LeftRef:  leftRef,
		RightRef: rightRef,
		Entries:  []Entry{},
	}
}

// Add appends an Entry to the Report and updates Summary counters.
func (r *Report) Add(e Entry) {
	if r == nil {
		return
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	r.Entries = append(r.Entries, e)
	r.Summary.Total++
	switch e.Kind {
	case ChangeAdded:
		r.Summary.Added++
	case ChangeRemoved:
		r.Summary.Removed++
	case ChangeModified:
		r.Summary.Modified++
	case ChangeUnchanged:
		r.Summary.Unchanged++
	}
}

// HasChanges reports whether the Report records at least one added, removed,
// or modified entry.
func (r *Report) HasChanges() bool {
	if r == nil {
		return false
	}
	return r.Summary.Added+r.Summary.Removed+r.Summary.Modified > 0
}
