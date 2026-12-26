// Package storagetest is a small S3-compatible service for tests. By default it
// behaves like a well configured AWS bucket; each field makes it differ in one
// way that a real service or a wrong configuration does.
package storagetest

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	Name      = "synthetic-photos"
	Region    = "example-region-1"
	AccessKey = "synthetic-key"
	SecretKey = "synthetic-secret"
)

// File is one stored object.
type File struct {
	Body string
	Type string
}

type Bucket struct {
	// HidesAbsence: the key may not list the bucket, so a missing file answers
	// 403 and not 404, and a listing is refused.
	HidesAbsence bool
	// Versioned: a deletion leaves the older version and answers with a marker.
	Versioned bool
	// Condition is the answer to a conditional write: 0 obeys it, 200 ignores
	// it and overwrites, any other status refuses the header.
	Condition int
	// PublicFiles and PublicList answer requests without a signature.
	PublicFiles, PublicList bool
	// Alters changes what is read back.
	Alters bool
	// NoRanges sends the whole file for a range.
	NoRanges bool
	// Expires has the prefixes with an expiry, announced in the answers.
	Expires []string
	// ExpiresAt is the announced date; the zero time means a day long past.
	ExpiresAt time.Time
	// Encryption is the algorithm that the service reports.
	Encryption string
	// PageSize of a listing; 0 means 1000.
	PageSize int

	URL string

	mu       sync.Mutex
	before   func(*http.Request) int
	files    map[string]File
	requests map[string]int
}

// Start serves the bucket until the test ends.
func (b *Bucket) Start(t testing.TB) *Bucket {
	t.Helper()
	b.files, b.requests = map[string]File{}, map[string]int{}
	server := httptest.NewServer(b)
	t.Cleanup(server.Close)
	b.URL = server.URL
	return b
}

// Before lets a function see every request first. A status other than 0 is the
// answer; a negative one closes the connection without any. nil ends it.
func (b *Bucket) Before(see func(*http.Request) int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.before = see
}

// Store puts a file without a request.
func (b *Bucket) Store(key, body string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.files[key] = File{Body: body, Type: "image/jpeg"}
}

// StoreFile puts a file with its content type, without a request.
func (b *Bucket) StoreFile(key string, file File) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.files[key] = file
}

// Remove takes a file away without a request.
func (b *Bucket) Remove(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.files, key)
}

// Files returns a copy of what is stored.
func (b *Bucket) Files() map[string]File {
	b.mu.Lock()
	defer b.mu.Unlock()
	files := make(map[string]File, len(b.files))
	for key, file := range b.files {
		files[key] = file
	}
	return files
}

// Requests counts the requests of one method since the start.
func (b *Bucket) Requests(method string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.requests[method]
}

func (b *Bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	b.requests[r.Method]++
	before := b.before
	b.mu.Unlock()
	if before != nil {
		if status := before(r); status < 0 {
			panic(http.ErrAbortHandler)
		} else if status != 0 {
			refuse(w, status, "Injected")
			return
		}
	}
	key, isFile := strings.CutPrefix(r.URL.Path, "/"+Name+"/")
	isFile = isFile && key != ""
	if !isFile && r.URL.Path != "/"+Name && r.URL.Path != "/"+Name+"/" {
		refuse(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	if !r.URL.Query().Has("X-Amz-Signature") {
		if !reads || isFile && !b.PublicFiles || !isFile && !b.PublicList {
			refuse(w, http.StatusForbidden, "AccessDenied")
			return
		}
	} else if status, code := signature(r, Region, AccessKey, SecretKey); status != 0 {
		refuse(w, status, code)
		return
	}
	if !isFile {
		b.list(w, r)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	file, stored := b.files[key]
	switch {
	case r.Method == http.MethodPut:
		b.put(w, r, key, string(body), stored)
	case r.Method == http.MethodDelete:
		delete(b.files, key)
		if b.Versioned {
			w.Header().Set("x-amz-delete-marker", "true")
		}
		w.WriteHeader(http.StatusNoContent)
	case !reads:
		refuse(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
	case !stored && b.HidesAbsence:
		refuse(w, http.StatusForbidden, "AccessDenied")
	case !stored:
		if b.Versioned {
			w.Header().Set("x-amz-delete-marker", "true")
		}
		refuse(w, http.StatusNotFound, "NoSuchKey")
	default:
		b.announce(w, key)
		w.Header().Set("Content-Type", file.Type)
		if b.NoRanges {
			r.Header.Del("Range")
		}
		content := file.Body
		if b.Alters {
			content = strings.ToUpper(content)
		}
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(content))
	}
}

func (b *Bucket) put(w http.ResponseWriter, r *http.Request, key, body string, stored bool) {
	if r.Header.Get("If-None-Match") == "*" {
		switch b.Condition {
		case 0:
			if stored {
				refuse(w, http.StatusPreconditionFailed, "PreconditionFailed")
				return
			}
		case http.StatusOK:
		default:
			refuse(w, b.Condition, "NotImplemented")
			return
		}
	}
	b.files[key] = File{Body: body, Type: r.Header.Get("Content-Type")}
	b.announce(w, key)
	w.WriteHeader(http.StatusOK)
}

func (b *Bucket) announce(w http.ResponseWriter, key string) {
	if b.Encryption != "" {
		w.Header().Set("x-amz-server-side-encryption", b.Encryption)
	}
	if slices.ContainsFunc(b.Expires, func(prefix string) bool { return strings.HasPrefix(key, prefix) }) {
		date := "Fri, 02 Jan 2026 00:00:00 GMT"
		if !b.ExpiresAt.IsZero() {
			date = b.ExpiresAt.UTC().Format(http.TimeFormat)
		}
		w.Header().Set("x-amz-expiration", fmt.Sprintf(`expiry-date="%s", rule-id="synthetic"`, date))
	}
}

func (b *Bucket) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if r.Method != http.MethodGet || query.Get("list-type") != "2" {
		refuse(w, http.StatusNotImplemented, "NotImplemented")
		return
	}
	if b.HidesAbsence {
		refuse(w, http.StatusForbidden, "AccessDenied")
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var keys []string
	for key := range b.files {
		if strings.HasPrefix(key, query.Get("prefix")) && key > query.Get("continuation-token") {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	size := b.PageSize
	if size == 0 {
		size = 1000
	}
	type entry struct {
		Key  string
		Size int
		ETag string
	}
	page := struct {
		XMLName               xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
		IsTruncated           bool
		NextContinuationToken string `xml:",omitempty"`
		Contents              []entry
	}{}
	if len(keys) > size {
		keys = keys[:size]
		page.IsTruncated, page.NextContinuationToken = true, keys[size-1]
	}
	for _, key := range keys {
		page.Contents = append(page.Contents, entry{key, len(b.files[key].Body), fmt.Sprintf(`"%x"`, md5.Sum([]byte(b.files[key].Body)))})
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(page)
}

func refuse(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "%s<Error><Code>%s</Code></Error>", xml.Header, code)
}

// signature checks a request signed in its query, written from the public
// description of SigV4 and not with the code that signs. 0 accepts it.
func signature(r *http.Request, region, access, secret string) (int, string) {
	query := r.URL.Query()
	date := query.Get("X-Amz-Date")
	at, err := time.Parse("20060102T150405Z", date)
	seconds, badNumber := strconv.Atoi(query.Get("X-Amz-Expires"))
	if err != nil || badNumber != nil {
		return http.StatusBadRequest, "AuthorizationQueryParametersError"
	}
	if age := time.Since(at); age < -15*time.Minute || age > time.Duration(seconds)*time.Second {
		return http.StatusForbidden, "AccessDenied"
	}
	scope := date[:8] + "/" + region + "/s3/aws4_request"
	if name, given, _ := strings.Cut(query.Get("X-Amz-Credential"), "/"); name != access {
		return http.StatusForbidden, "InvalidAccessKeyId"
	} else if given != scope {
		return http.StatusBadRequest, "AuthorizationQueryParametersError"
	}
	given := query.Get("X-Amz-Signature")
	query.Del("X-Amz-Signature")
	headers := ""
	for _, name := range strings.Split(query.Get("X-Amz-SignedHeaders"), ";") {
		value := r.Header.Get(name)
		if name == "host" {
			value = r.Host
		}
		headers += name + ":" + strings.TrimSpace(value) + "\n"
	}
	// url.Values.Encode sorts the names and escapes everything but the space.
	canonical := strings.Join([]string{r.Method, r.URL.EscapedPath(), strings.ReplaceAll(query.Encode(), "+", "%20"),
		headers, query.Get("X-Amz-SignedHeaders"), "UNSIGNED-PAYLOAD"}, "\n")
	digest := sha256.Sum256([]byte(canonical))
	key := []byte("AWS4" + secret)
	for _, part := range []string{date[:8], region, "s3", "aws4_request", "AWS4-HMAC-SHA256\n" + date + "\n" + scope + "\n" + hex.EncodeToString(digest[:])} {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(part))
		key = mac.Sum(nil)
	}
	if !hmac.Equal([]byte(hex.EncodeToString(key)), []byte(given)) {
		return http.StatusForbidden, "SignatureDoesNotMatch"
	}
	return 0, ""
}
