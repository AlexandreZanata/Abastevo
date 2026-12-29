package nfe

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

// B-BR-FIS-032. Java receives only the pinned public leaf and the synthetic
// document on stdin. A missing JDK, timeout or other error is never a refusal.
func checkJavaGoods(t *testing.T, der, document []byte, valid bool, mode ...string) {
	t.Helper()
	source, err := filepath.Abs("../../../../../../scripts/fiscal_schemas/VerifyGoods.java")
	if err != nil {
		t.Fatal("cannot locate the offline Goods verifier")
	}
	code, token := 0, "PASS\n"
	if !valid {
		code, token = 3, "INVALID\n"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	// Use source-file mode directly. Some Java 21 installations provide
	// jdk.compiler but omit the release archive needed by --source 21.
	args := []string{"-Xmx96m", "-XX:ActiveProcessorCount=2", "-XX:-UsePerfData", source}
	cmd := exec.CommandContext(ctx, "java", append(args, mode...)...)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"LC_ALL=C.UTF-8"}
	cmd.WaitDelay = time.Second
	cmd.Stdin = io.MultiReader(strings.NewReader(base64.StdEncoding.EncodeToString(der)+"\n"), bytes.NewReader(document))
	out, diagnostics := &goodsVerifierReply{remaining: token}, &goodsVerifierReply{}
	cmd.Stdout, cmd.Stderr = out, diagnostics
	err = cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil {
		t.Fatal("offline Java Goods verifier unavailable or timed out")
	}
	if cmd.ProcessState.ExitCode() != code || (err == nil) != valid || out.mismatch || out.remaining != "" || diagnostics.mismatch {
		t.Fatalf("unexpected Goods verifier result (exit %d, expected %d)", cmd.ProcessState.ExitCode(), code)
	}
}

func requireJavaGoods(t *testing.T) {
	t.Helper()
	switch os.Getenv("NFE_JAVA_VERIFY") {
	case "":
		t.Skip("set NFE_JAVA_VERIFY=1 to run independent verification with Java 21")
	case "1":
	default:
		t.Fatal("NFE_JAVA_VERIFY must be empty or 1")
	}
}

func TestGoodsSignatureJava(t *testing.T) {
	requireJavaGoods(t)
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) {
			der, doc := signedSample(t, model)
			checkJavaGoods(t, der, doc, true)
			other, _ := signedSample(t, model)
			t.Run("different-pin", func(t *testing.T) { checkJavaGoods(t, other, doc, false) })
			edits(t, model, doc, func(name string, changed []byte) {
				t.Run(name, func(t *testing.T) { checkJavaGoods(t, der, changed, false) })
			})
		})
	}
}
