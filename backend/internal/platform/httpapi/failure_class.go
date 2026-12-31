package httpapi

// FailureClass is a cause that the code itself recognised. NoteFailure keeps
// its name as it is, so it must be a constant and never carry data.
type FailureClass string

func (c FailureClass) Error() string { return string(c) }
