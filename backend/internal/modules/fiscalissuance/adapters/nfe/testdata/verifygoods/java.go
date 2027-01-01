// Package verifygoods runs the independent offline validators for synthetic
// NF-e fixtures. Only test packages import this code.
package verifygoods

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Compare the complete response without storing or printing unexpected output.
type goodsVerifierReply struct {
	remaining string
	mismatch  bool
}

func (r *goodsVerifierReply) Write(p []byte) (int, error) {
	if !strings.HasPrefix(r.remaining, string(p)) {
		r.mismatch = true
	} else {
		r.remaining = r.remaining[len(p):]
	}
	return len(p), nil
}

// Resolve only the checked-in Java source, from either Go test package.
// Debug paths can be trimmed, and the launching environment is untrusted.
func verifierSource(t *testing.T, name string) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal("missing Goods verifier working directory")
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		t.Fatal("invalid Goods verifier working directory")
	}
	for _, pkg := range []string{"/backend/internal/modules/fiscalissuance/adapters/nfe", "/backend/internal/modules/fiscalissuance/adapters/trust", "/backend/internal/modules/organization/adapters"} {
		if root, ok := strings.CutSuffix(filepath.ToSlash(cwd), pkg); ok {
			source := filepath.Join(filepath.FromSlash(root), "scripts", "fiscal_schemas", name)
			resolved, err := filepath.EvalSymlinks(source)
			if err == nil && resolved == source {
				return source
			}
		}
	}
	t.Fatal("cannot locate the offline Goods verifier")
	return ""
}

// Java receives only the pinned public leaf and the synthetic
// document on stdin. A missing JDK, timeout or other error is never a refusal.
func Java(t *testing.T, der, document []byte, valid bool, mode ...string) {
	t.Helper()
	if len(mode) > 1 || len(mode) == 1 && mode[0] != "--nfe-proc" && mode[0] != "--soap-batch" && mode[0] != "--document" {
		t.Fatal("invalid Goods verifier mode")
	}
	run(t, verifierSource(t, "VerifyGoods.java"), der, document, valid, mode...)
}

// JavaEvent checks a signed synthetic event or number disposal.
func JavaEvent(t *testing.T, der, document []byte, valid bool) {
	t.Helper()
	run(t, verifierSource(t, "VerifyEvent.java"), der, document, valid)
}

func run(t *testing.T, source string, der, document []byte, valid bool, mode ...string) {
	t.Helper()
	code, token := 0, "PASS\n"
	if !valid {
		code, token = 3, "INVALID\n"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	// Use source-file mode directly. Some Java 21 installations provide
	// jdk.compiler but omit the release archive needed by --source 21.
	args := []string{"-Xmx96m", "-XX:ActiveProcessorCount=2", "-XX:-UsePerfData", source}
	cmd := exec.CommandContext(ctx, "/usr/bin/java", append(args, mode...)...)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"LC_ALL=C.UTF-8"}
	cmd.WaitDelay = time.Second
	cmd.Stdin = io.MultiReader(strings.NewReader(base64.StdEncoding.EncodeToString(der)+"\n"), bytes.NewReader(document))
	out, diagnostics := &goodsVerifierReply{remaining: token}, &goodsVerifierReply{}
	cmd.Stdout, cmd.Stderr = out, diagnostics
	err := cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil {
		t.Fatal("offline Java Goods verifier unavailable or timed out")
	}
	if cmd.ProcessState.ExitCode() != code || (err == nil) != valid || out.mismatch || out.remaining != "" || diagnostics.mismatch {
		t.Fatalf("unexpected Goods verifier result (exit %d, expected %d)", cmd.ProcessState.ExitCode(), code)
	}
}
