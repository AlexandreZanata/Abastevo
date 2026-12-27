package database

import (
	"flag"
	"os"
)

// DSNFlag adds --dsn to an operator command. ANPFUEL_DATABASE_URL stands in for
// it and is the better way: other users of the computer can read the arguments
// of a process. The value is never printed, because help and the message for a
// mistyped argument show the default of every flag.
func DSNFlag(flags *flag.FlagSet) *string {
	dsn := os.Getenv("ANPFUEL_DATABASE_URL")
	flags.Var((*unprinted)(&dsn), "dsn", "postgres `URL`; prefer ANPFUEL_DATABASE_URL, because other users of the computer can read the arguments")
	return &dsn
}

// unprinted is a text flag that shows nothing as its value.
type unprinted string

func (v *unprinted) Set(raw string) error { *v = unprinted(raw); return nil }

func (*unprinted) String() string { return "" }
