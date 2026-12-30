// Command fiscal-client signs one Abastevo Fiscal API request at a time.
// Only the public key and successful JSON responses go to stdout. A key that
// is about to end is announced on stderr.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"
	"unicode/utf8"
)

var (
	errUsage       = errors.New("usage: fiscal-client keygen KEY_FILE | fiscal-client call KEY_FILE HTTPS_ORIGIN ORG_ID CLIENT_ID OPERATION < request.json")
	errKey         = errors.New("cannot use private key file, require a regular 0600 file and a new path for keygen")
	errOutput      = errors.New("cannot confirm output, check the result before repeating")
	errUnconfirmed = errors.New("response unconfirmed, check the result and preserve the original operation ID and body")
	uuid           = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "fiscal-client:", err)
		os.Exit(1)
	}
}

func validID(v string) bool {
	return v != "00000000-0000-0000-0000-000000000000" && uuid.MatchString(v)
}

func allowed(op string) bool {
	switch op {
	case "overview/read", "report/read", "stock/history", "stock/read", "operations/read", "entries/post", "drafts/create",
		"cash/read", "cash/movements", "cash/history", "cash/record", "cash/terms", "cash/agenda", "cash/schedule":
		return true
	}
	return false
}

func object(raw []byte) bool {
	return utf8.Valid(raw) && json.Valid(raw) && bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{"))
}

func run(args []string, in io.Reader, out, notice io.Writer, roots *x509.CertPool) error {
	if len(args) == 2 && args[0] == "keygen" {
		return generateKey(args[1], out)
	}
	if len(args) != 6 || args[0] != "call" || !validOrigin(args[2]) || !validID(args[3]) || !validID(args[4]) || !allowed(args[5]) {
		return errUsage
	}
	const limit = 8192
	body, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(body) > limit || !object(body) {
		return errors.New("expected one UTF-8 JSON object of at most 8192 bytes on stdin")
	}
	key, err := readKey(args[1])
	if err != nil {
		return err
	}
	defer clear(key)
	path := "/v1/fiscal/organizations/" + args[3] + "/" + args[5]
	response, ends, err := call(roots, key, args[2], args[4], path, body)
	if err != nil {
		return err
	}
	if n, err := out.Write(response); err != nil || n != len(response) {
		return errOutput
	}
	// B-BR-FIS-238. Advice only. A lost warning must not make a committed
	// command look unconfirmed.
	if ends > 0 && ends < time.Now().Add(14*24*time.Hour).Unix() {
		_, _ = fmt.Fprintln(notice, "fiscal-client: this key ends at", time.Unix(ends, 0).UTC().Format(time.RFC3339)+". Register and test another key before then.")
	}
	return nil
}

// The destination directory is trusted and private. Exclusive creation
// prevents replacement of a key or following an existing destination link.
func generateKey(path string, out io.Writer) error {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return errKey
	}
	defer clear(key)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return errKey
	}
	defer clear(der)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errKey
	}
	info, err := f.Stat()
	if err != nil || info.Mode() != 0600 {
		f.Close()
		return errKey
	}
	n, err := f.Write(der)
	if err != nil || n != len(der) || f.Sync() != nil {
		f.Close()
		return errKey
	}
	if f.Close() != nil {
		return errKey
	}
	text := "ed25519:" + base64.RawURLEncoding.EncodeToString(pub) + "\n"
	if n, err := io.WriteString(out, text); err != nil || n != len(text) {
		return errOutput
	}
	return nil
}

func readKey(path string) (ed25519.PrivateKey, error) {
	before, err := os.Lstat(path)
	if err != nil || before.Mode() != 0600 || before.Size() > 4096 {
		return nil, errKey
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errKey
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || opened.Mode() != 0600 || !os.SameFile(before, opened) {
		return nil, errKey
	}
	der, err := io.ReadAll(io.LimitReader(f, 4097))
	defer clear(der)
	if err != nil || len(der) > 4096 {
		return nil, errKey
	}
	value, err := x509.ParsePKCS8PrivateKey(der)
	key, ok := value.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errKey
	}
	return key, nil
}
