package storage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	// MaxFileBytes is the largest file that the product stores, the recording of
	// a help report. A copy holds one file for each lane in memory.
	MaxFileBytes = 20 << 20
	copyLanes    = 8
)

// retryWaits is longer than the first moments of a new pod, when the network
// policy of the own storage still refuses it.
var retryWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}

// CopyTally counts files after a copy. Bytes are those of the files that are
// equal on both sides.
type CopyTally struct {
	Copied, Equal, Missing, Different, Extra int
	Bytes                                    int64
}

// Complete says that both sides hold the same files.
func (t CopyTally) Complete() bool { return t.Missing+t.Different+t.Extra == 0 }

// CopyReport has the tally of each prefix that has files.
type CopyReport map[string]CopyTally

// Total adds the prefixes.
func (r CopyReport) Total() CopyTally {
	var total CopyTally
	for _, tally := range r {
		total.Copied += tally.Copied
		total.Equal += tally.Equal
		total.Missing += tally.Missing
		total.Different += tally.Different
		total.Extra += tally.Extra
		total.Bytes += tally.Bytes
	}
	return total
}

const (
	stateCopied    = "copied"
	stateEqual     = "equal"
	stateMissing   = "missing"
	stateDifferent = "different"
	stateExtra     = "extra"
)

// Copy brings every file of one storage to another and compares both sides by
// SHA-256, also the files that were there before. It never deletes and never
// replaces a file, writes nothing to the source, and can be stopped and
// repeated. A dry run only compares. note receives the state and the key of
// each file that is not equal on both sides.
//
// With an error the copy ended early: the report then has only the files
// compared until that moment, and says nothing about the others.
func Copy(ctx context.Context, from, to Service, dryRun bool, note func(state, key string)) (CopyReport, error) {
	if from.Endpoint == to.Endpoint && from.Bucket == to.Bucket {
		return nil, errors.New("storage: source and target are the same storage")
	}
	source, target, err := listBoth(ctx, from, to)
	if err != nil {
		return nil, err
	}
	states, err := copyFiles(ctx, from, to, source, target, dryRun)
	report := CopyReport{}
	add := func(key, state string, size int64) {
		prefix, _ := productPrefix(key)
		tally := report[prefix]
		switch state {
		case stateCopied:
			tally.Copied, tally.Bytes = tally.Copied+1, tally.Bytes+size
		case stateEqual:
			tally.Equal, tally.Bytes = tally.Equal+1, tally.Bytes+size
		case stateMissing:
			tally.Missing++
		case stateDifferent:
			tally.Different++
		case stateExtra:
			tally.Extra++
		}
		report[prefix] = tally
		if note != nil && state != stateCopied && state != stateEqual {
			note(state, key)
		}
	}
	// What both sides hold now decides, not what they held at the start.
	var lastSource, lastTarget map[string]Object
	if err == nil {
		lastSource, lastTarget, err = listBoth(ctx, from, to)
	}
	if err != nil {
		for _, key := range slices.Sorted(maps.Keys(states)) {
			add(key, states[key], source[key].Size)
		}
		return report, err
	}
	for _, key := range slices.Sorted(maps.Keys(lastSource)) {
		state := states[key]
		if _, there := lastTarget[key]; !there {
			state = stateMissing
		} else if state == "" || source[key] != lastSource[key] {
			state = stateDifferent
		}
		add(key, state, lastSource[key].Size)
	}
	for _, key := range slices.Sorted(maps.Keys(lastTarget)) {
		if _, there := lastSource[key]; !there {
			add(key, stateExtra, 0)
		}
	}
	return report, nil
}

func listBoth(ctx context.Context, from, to Service) (source, target map[string]Object, err error) {
	if source, err = from.files(ctx); err != nil {
		return nil, nil, fmt.Errorf("list the source: %w", err)
	}
	if target, err = to.files(ctx); err != nil {
		return nil, nil, fmt.Errorf("list the target: %w", err)
	}
	return source, target, nil
}

func (s Service) files(ctx context.Context) (map[string]Object, error) {
	listed, err := s.List(ctx, "")
	if err != nil {
		// The transport hides its cause, and an interruption is not a failure of the service.
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, err
	}
	files := make(map[string]Object, len(listed))
	for _, object := range listed {
		if _, known := productPrefix(object.Key); !known {
			return nil, ErrUnknownPrefix
		}
		files[object.Key] = object
	}
	return files, nil
}

// copyFiles returns the state of each file it finished: copied, equal or
// different. It ends at the first failure that patience does not solve, since
// the next files would meet the same service.
func copyFiles(ctx context.Context, from, to Service, source, target map[string]Object, dryRun bool) (map[string]string, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	states := make(map[string]string, len(source))
	var mu sync.Mutex
	var lanes sync.WaitGroup
	keys := make(chan string)
	for range copyLanes {
		lanes.Go(func() {
			for key := range keys {
				_, there := target[key]
				state, err := copyFile(ctx, from, to, key, there)
				if err != nil {
					prefix, _ := productPrefix(key)
					stop(fmt.Errorf("a file under %s: %w", prefix, err))
					return
				}
				if state != "" {
					mu.Lock()
					states[key] = state
					mu.Unlock()
				}
			}
		})
	}
feed:
	for _, key := range slices.Sorted(maps.Keys(source)) {
		if _, there := target[key]; dryRun && !there {
			continue
		}
		select {
		case keys <- key:
		case <-ctx.Done():
			break feed
		}
	}
	close(keys)
	lanes.Wait()
	return states, context.Cause(ctx)
}

// copyFile returns no state when one side lost the file meanwhile; the last
// listing tells which one.
func copyFile(ctx context.Context, from, to Service, key string, there bool) (string, error) {
	body, contentType, err := from.read(ctx, key)
	if absent(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read from the source: %w", err)
	}
	state := stateEqual
	if !there {
		address, err := to.sign(httpMethodPut, key, contentType, nil)
		if err != nil {
			return "", err
		}
		err = patiently(ctx, func() error {
			created, err := PutIfAbsent(ctx, to.Client, address, contentType, body)
			if created {
				state = stateCopied
			}
			return err
		})
		if err != nil {
			return "", fmt.Errorf("write to the target: %w", err)
		}
	}
	stored, err := to.digest(ctx, key)
	if absent(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read from the target: %w", err)
	}
	if stored != sha256.Sum256(body) {
		return stateDifferent, nil
	}
	return state, nil
}

func (s Service) read(ctx context.Context, key string) (body []byte, contentType string, err error) {
	address, err := s.sign(httpMethodGet, key, "", nil)
	if err != nil {
		return nil, "", err
	}
	err = patiently(ctx, func() error {
		raw, header, err := fetch(ctx, s.Client, address, MaxFileBytes)
		if body, contentType = raw, header.Get("Content-Type"); contentType == "" {
			contentType = "application/octet-stream"
		}
		return err
	})
	return body, contentType, err
}

// digest reads a file without keeping it.
func (s Service) digest(ctx context.Context, key string) (sum [sha256.Size]byte, err error) {
	address, err := s.sign(httpMethodGet, key, "", nil)
	if err != nil {
		return sum, err
	}
	err = patiently(ctx, func() error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return ErrBadEndpoint
		}
		response, err := privateClient(s.Client).Do(request)
		if err != nil {
			return errTransport
		}
		defer response.Body.Close()
		if response.StatusCode/100 != 2 {
			return statusError(response)
		}
		hash := sha256.New()
		if _, err = io.Copy(hash, response.Body); err != nil {
			return errTransport
		}
		hash.Sum(sum[:0])
		return nil
	})
	return sum, err
}

func absent(err error) bool {
	var status *StatusError
	return errors.As(err, &status) && status.Status == http.StatusNotFound
}

// patiently repeats what a service may accept a moment later: a connection
// that failed, a limit of requests, a write that met another one for the same
// name, an error of its own. Anything else will not change by waiting.
func patiently(ctx context.Context, send func() error) error {
	for _, wait := range retryWaits {
		err := send()
		var status *StatusError
		if errors.As(err, &status) {
			passing := status.Status == http.StatusTooManyRequests || status.Status == http.StatusConflict
			if !passing && (status.Status < 500 || status.Status == http.StatusNotImplemented) {
				return err
			}
		} else if !errors.Is(err, errTransport) {
			return err
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return err
		}
	}
	return send()
}
