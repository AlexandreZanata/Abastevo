package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Level says what a finding means for the use of the service.
type Level int

const (
	Passed Level = iota
	// Noted is for a person to look at. It does not stop the use.
	Noted
	Failed
)

// The steps of a check, in their order.
const (
	StepWrite      = "write"
	StepRead       = "read back"
	StepRange      = "read a part"
	StepCondition  = "never overwrite"
	StepStrangers  = "refuse strangers"
	StepList       = "list"
	StepRule       = "one-day rules"
	StepEncryption = "encryption"
	StepLasting    = "keep the other files"
	StepDelete     = "delete"
)

// removalTime is what the removal of the files may take, also after the
// check was stopped: the Job gives it longer before it is killed.
var removalTime = 20 * time.Second

// Finding is what one step of a check found. Its text never has a key, a
// secret or a signed address.
type Finding struct {
	Step  string
	Level Level
	Text  string
}

// Check proves with a small file of its own under each prefix that a service can
// hold the files of the product, and says one finding for each step. It returns
// true only when every step ran and none failed. The files have random names and
// are removed at the end, also when ctx ends before it.
func Check(ctx context.Context, s Service, say func(Finding)) bool {
	check := checker{service: s, name: "ops-check/" + rand.Text(), content: []byte(strings.Repeat(strings.ToLower(rand.Text()), 200))}
	check.file = QuarantinePrefix + check.name
	ready := true
	tell := func(step string, level Level, text string) {
		ready = ready && level != Failed
		say(Finding{Step: step, Level: level, Text: text})
	}
	level, text := check.write(ctx)
	tell(StepWrite, level, text)
	if level == Failed {
		// The answer may have been lost after the file was stored.
		last, cancel := removal(ctx)
		defer cancel()
		_, _ = check.removeAll(last)
		return false
	}
	for _, step := range []struct {
		name string
		run  func(context.Context) (Level, string)
	}{
		{StepRead, check.readBack}, {StepRange, check.readPart}, {StepCondition, check.condition}, {StepStrangers, check.strangers},
		{StepList, check.list}, {StepRule, check.rule}, {StepEncryption, check.encryption}, {StepLasting, check.lasting},
	} {
		level, text := step.run(ctx)
		if ctx.Err() != nil {
			ready = false
			break
		}
		tell(step.name, level, text)
	}
	last, cancel := removal(ctx)
	defer cancel()
	level, text = check.removeAll(last)
	tell(StepDelete, level, text)
	return ready
}

// removal gives the end of a check its own time, whatever happened before it.
func removal(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), removalTime)
}

type checker struct {
	service    Service
	name, file string   // the name under every prefix, and the file under q/
	left       []string // every file that may be stored
	content    []byte
	stored     []byte // the content as the service gave it back
	showsRules bool
}

// send signs and sends one request for a file. Every answer outside of 2xx is
// a StatusError.
func (c *checker) send(ctx context.Context, method, key string, body []byte) (http.Header, error) {
	header := http.Header{}
	contentType := ""
	if method == http.MethodPut {
		contentType = "image/jpeg"
		header.Set("Content-Type", contentType)
	}
	address, err := c.service.sign(method, key, contentType, nil)
	if err != nil {
		return nil, err
	}
	response, err := c.ask(ctx, method, address, header, body)
	if err != nil {
		return nil, err
	}
	return response.Header, nil
}

func (c *checker) ask(ctx context.Context, method, address string, header http.Header, body []byte) (response *http.Response, err error) {
	err = patiently(ctx, func() (err error) {
		response, err = sendRepeatable(ctx, c.service.Client, method, address, header, body)
		if err == nil && response.StatusCode/100 != 2 {
			err = statusError(response)
		}
		return err
	})
	return response, err
}

func (c *checker) write(ctx context.Context) (Level, string) {
	c.left = append(c.left, c.file)
	if _, err := c.send(ctx, http.MethodPut, c.file, c.content); err != nil {
		return Failed, reason(err, "s3:PutObject")
	}
	return Passed, "a file was stored"
}

func (c *checker) readBack(ctx context.Context) (Level, string) {
	body, _, err := c.service.read(ctx, c.file)
	if err != nil {
		return Failed, reason(err, "s3:GetObject")
	}
	c.stored = body
	if !bytes.Equal(body, c.content) {
		return Failed, "the service changes the bytes of a file. Do not use this service"
	}
	return Passed, "the same bytes came back"
}

func (c *checker) readPart(ctx context.Context) (Level, string) {
	address, err := c.service.sign(httpMethodGet, c.file, "", nil)
	if err == nil {
		body, openErr := Open(ctx, c.service.Client, address, 100, 1000, int64(len(c.content)))
		if err = openErr; err == nil {
			_ = body.Close()
		}
	}
	var status *StatusError
	if err != nil && !errors.As(err, &status) && !errors.Is(err, errTransport) {
		return Failed, "the service does not send a part of a file, and the recordings of a help report need it"
	}
	if err != nil {
		return Failed, reason(err, "s3:GetObject")
	}
	return Passed, "a part of a file has the exact length"
}

func (c *checker) condition(ctx context.Context) (Level, string) {
	created, err := c.create(ctx, c.file, bytes.Repeat([]byte("x"), len(c.content)))
	var status *StatusError
	switch {
	case errors.As(err, &status) && (status.Status == http.StatusBadRequest || status.Status == http.StatusNotImplemented):
		return Failed, fmt.Sprintf("the service has no conditional writes (answer %d). Do not use this service", status.Status)
	case err != nil:
		return Failed, reason(err, "s3:PutObject")
	case created:
		return Failed, "the service overwrites a file that must stay. Do not use this service"
	}
	body, _, err := c.service.read(ctx, c.file)
	if err != nil {
		return Failed, reason(err, "s3:GetObject")
	}
	if !bytes.Equal(body, c.stored) {
		return Failed, "the service refused a second write and still changed the file. Do not use this service"
	}
	return Passed, "a second write was refused and the first content is still there"
}

func (c *checker) create(ctx context.Context, key string, body []byte) (created bool, err error) {
	address, err := c.service.sign(httpMethodPut, key, "image/jpeg", nil)
	if err != nil {
		return false, err
	}
	err = patiently(ctx, func() (err error) {
		created, err = PutIfAbsent(ctx, c.service.Client, address, "image/jpeg", body)
		return err
	})
	return created, err
}

func (c *checker) strangers(ctx context.Context) (Level, string) {
	bucket := strings.TrimSuffix(c.service.Endpoint, "/") + "/" + c.service.Bucket
	for _, request := range [...]struct{ what, address string }{
		{"the files", bucket + "/" + encodeKey(c.file)}, {"the list of the files", bucket + "?list-type=2"},
	} {
		response, err := c.ask(ctx, http.MethodGet, request.address, http.Header{}, nil)
		var status *StatusError
		switch {
		case err == nil || errors.As(err, &status) && status.Status < 400:
			return Failed, fmt.Sprintf("THE BUCKET IS PUBLIC: %s are open to anybody (answer %d). Stop, and block all public access", request.what, response.StatusCode)
		case status == nil || status.Status >= 500 || status.Status == http.StatusTooManyRequests:
			return Failed, "it is not proven that strangers are refused: " + reason(err, "")
		}
	}
	return Passed, "a request without a signature gets neither a file nor the list"
}

func (c *checker) list(ctx context.Context) (Level, string) {
	listed, err := c.service.List(ctx, c.file)
	if err != nil {
		return Failed, reason(err, "s3:ListBucket") + ". Without a list a missing file cannot be told from a refusal, and no deletion would ever count"
	}
	if len(listed) != 1 || listed[0].Key != c.file || listed[0].Size != int64(len(c.content)) {
		return Failed, "the list does not have the file that was just stored"
	}
	return Passed, "the list has the file"
}

// longestDay is what a rule of one day may take: a service counts from the next
// midnight. The rest is for its clock.
const longestDay = 49 * time.Hour

// expiry reads the date on which a rule erases a file. A service that shows no
// rule, or not in this form, gives none.
func expiry(header http.Header) (time.Time, bool) {
	_, rest, _ := strings.Cut(header.Get("X-Amz-Expiration"), `expiry-date="`)
	date, _, _ := strings.Cut(rest, `"`)
	at, err := http.ParseTime(date)
	return at, err == nil
}

func (c *checker) rule(ctx context.Context) (Level, string) {
	var without, late []string
	var last time.Time
	for _, prefix := range oneDayPrefixes {
		key := prefix + c.name
		if key != c.file {
			c.left = append(c.left, key)
			if _, err := c.send(ctx, http.MethodPut, key, c.content); err != nil {
				return Failed, "no file can be stored under " + prefix + ": " + reason(err, "s3:PutObject")
			}
		}
		header, err := c.send(ctx, http.MethodHead, key, nil)
		if err != nil {
			return Failed, reason(err, "s3:GetObject")
		}
		at, shown := expiry(header)
		switch {
		case !shown:
			without = append(without, prefix)
		case time.Until(at) > longestDay:
			late = append(late, prefix)
		}
		if at.After(last) {
			last = at
		}
	}
	c.showsRules = len(without) < len(oneDayPrefixes)
	switch {
	case !c.showsRules:
		return Noted, "the service shows no expiry for a file. Look at the rules of the bucket by hand: one day for " + strings.Join(oneDayPrefixes[:], ", ")
	case len(without) != 0:
		return Failed, "no rule erases the files under " + strings.Join(without, ", ") + " after one day"
	case len(late) != 0:
		return Failed, "the files under " + strings.Join(late, ", ") + " must expire after one day, and stay until " + last.Format(time.DateOnly)
	}
	return Passed, "the files under " + strings.Join(oneDayPrefixes[:], ", ") + " are erased by " + last.Format(time.DateOnly)
}

func (c *checker) encryption(ctx context.Context) (Level, string) {
	header, err := c.send(ctx, http.MethodHead, c.file, nil)
	if err != nil {
		return Failed, reason(err, "s3:GetObject")
	}
	if algorithm := header.Get("X-Amz-Server-Side-Encryption"); algorithm != "" {
		return Passed, "the service encrypts what it stores: " + algorithm
	}
	return Noted, "the service does not say how it encrypts what it stores. Look at its documentation"
}

// lasting uses the prefixes that nothing may expire, so its files are written
// last, as the product writes a driver photo.
func (c *checker) lasting(ctx context.Context) (Level, string) {
	for _, prefix := range lastingPrefixes {
		key := prefix + c.name
		c.left = append(c.left, key)
		if _, err := c.create(ctx, key, c.content); err != nil {
			return Failed, "no file can be stored under " + prefix + ": " + reason(err, "s3:PutObject")
		}
		header, err := c.send(ctx, http.MethodHead, key, nil)
		if err != nil {
			return Failed, reason(err, "s3:GetObject")
		}
		if at, shown := expiry(header); shown {
			return Failed, "a rule of the bucket would erase the files under " + prefix + " on " + at.Format(time.DateOnly) + ". They have to stay"
		}
	}
	all := strings.Join(lastingPrefixes[:], " and ")
	if !c.showsRules {
		return Noted, "the service shows no rule for " + all + ", but it did not show the one of " + QuarantinePrefix + " either. Look at the rules of the bucket by hand"
	}
	return Passed, "no rule erases the files under " + all
}

// remove deletes one file and asks whether it is gone. A refusal to answer is
// not an absence.
func (c *checker) remove(ctx context.Context, key string) error {
	header, err := c.send(ctx, http.MethodDelete, key, nil)
	if err != nil && !absent(err) {
		return errors.New(reason(err, "s3:DeleteObject"))
	}
	if header.Get("X-Amz-Delete-Marker") == "true" {
		return errors.New("versioning is or was on, so a deleted photo stays as an older version. Do not use this bucket: make one that never had versioning")
	}
	switch _, err = c.send(ctx, http.MethodHead, key, nil); {
	case err == nil:
		return errors.New("a deleted file is still there")
	case !absent(err):
		return errors.New("no deletion can be confirmed: " + reason(err, "s3:ListBucket"))
	}
	return nil
}

// removeAll removes the files at the same time, so that a slow service leaves
// none of them for lack of time.
func (c *checker) removeAll(ctx context.Context) (Level, string) {
	failures := make([]error, len(c.left))
	var group sync.WaitGroup
	for i, key := range c.left {
		group.Go(func() { failures[i] = c.remove(ctx, key) })
	}
	group.Wait()
	var left []string
	causes := map[string]bool{}
	for i, err := range failures {
		if err != nil {
			left, causes[err.Error()] = append(left, c.left[i]), true
		}
	}
	if len(left) != 0 {
		return Failed, strings.Join(slices.Sorted(maps.Keys(causes)), "; ") + ". Look for the files of this check and remove them by hand: " + strings.Join(left, ", ")
	}
	return Passed, "the files of this check are gone, and the service says so"
}

// reason puts the answer of a service into words. permission is what the key
// needs for the request.
func reason(err error, permission string) string {
	var status *StatusError
	switch {
	case errors.Is(err, errTransport):
		return "the service cannot be reached: look at its address, the DNS, the certificate and the way out of this server"
	case errors.Is(err, ErrNoBucket):
		return "the bucket does not exist"
	case !errors.As(err, &status):
		return err.Error()
	case status.Status/100 == 3 || status.Status == http.StatusBadRequest:
		return fmt.Sprintf("the region or the endpoint is not the one of the bucket (answer %d)", status.Status)
	case status.Status == http.StatusForbidden:
		return fmt.Sprintf("the key, its secret or the clock of this server is wrong, or the key lacks the permission %s (answer 403)", permission)
	case status.Status == http.StatusNotFound:
		return "the endpoint is not the plain address of the service: it must not have the name of the bucket (answer 404)"
	}
	return fmt.Sprintf("the service answered %d; try again later", status.Status)
}
