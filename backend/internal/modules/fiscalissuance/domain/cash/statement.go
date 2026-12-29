package cash

const StatementLimit = 20

// Observation binds a proposed match to a locked account snapshot.
// Multiple payments of one account share the same reviewed revision.
type Observation struct {
	EntryID, OriginalID string
	Account             Account
	Command             Command
}

type PlannedMatch struct {
	Revision int64
	Event    Event
}

// PlanMatches prepares the whole batch before any append. All financial
// checks, including direction after a return, use the single-payment rule.
// Only the revision and unmatched count change between matches.
func PlanMatches(rows []Observation) ([]PlannedMatch, error) {
	if len(rows) == 0 || len(rows) > StatementLimit {
		return nil, ErrInvalid
	}
	type position struct{ initial, current Account }
	accounts := make(map[string]position)
	seen, refs := make(map[string]bool), make(map[string]bool)
	plan := make([]PlannedMatch, len(rows))
	for i, row := range rows {
		cmd := row.Command
		if row.EntryID == "" || row.OriginalID == "" || seen[row.OriginalID] || refs[cmd.Digest] || cmd.Kind != "MATCH" {
			return nil, ErrInvalid
		}
		seen[row.OriginalID], refs[cmd.Digest] = true, true
		prev, ok := accounts[row.EntryID]
		if !ok {
			prev = position{row.Account, row.Account}
		} else if prev.initial != row.Account {
			return nil, ErrUnavailable
		}
		if cmd.Revision != prev.initial.Revision {
			return nil, ErrConflict
		}
		cmd.Revision = prev.current.Revision
		event, err := Apply(prev.current, cmd)
		if err != nil {
			return nil, err
		}
		plan[i] = PlannedMatch{cmd.Revision, event}
		prev.current.Revision++
		prev.current.Unmatched--
		accounts[row.EntryID] = prev
	}
	return plan, nil
}
