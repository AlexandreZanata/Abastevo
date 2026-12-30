// Package domain owns Mercado Pro paid coverage and its account allowance.
package domain

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
	"time"
)

const Price int64 = 4990

const (
	FreeLimit = 10
	Burst     = 30
)

var (
	ErrQuota    = errors.New("market pro: free allowance exhausted")
	ErrRate     = errors.New("market pro: rate exceeded")
	ErrConflict = errors.New("market pro: incompatible billing state")
)

func Covered(state string, start, end time.Time, reversed bool, now time.Time) bool {
	switch state {
	case "active", "past_due", "cancelled":
		return !reversed && !start.IsZero() && !now.Before(start) && now.Before(end)
	}
	return false
}

func Renews(now time.Time) time.Time {
	t := now.UTC()
	return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}

// Query uses only typed, normalized inputs supplied by the application.
func Query(path string, canonical []byte) []byte {
	sum := sha256.Sum256(append([]byte(path+"\x00"), canonical...))
	return sum[:]
}

func Repeated(history [][]byte, query []byte) bool {
	return slices.ContainsFunc(history, func(h []byte) bool { return bytes.Equal(h, query) })
}

func Admit(active bool, history [][]byte, query []byte) error {
	if !active && len(history) >= FreeLimit && !Repeated(history, query) {
		return ErrQuota
	}
	return nil
}
