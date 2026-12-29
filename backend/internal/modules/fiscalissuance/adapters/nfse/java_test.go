package nfse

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

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
)

// Compare the complete response without storing or printing unexpected output.
type javaReply struct {
	remaining string
	mismatch  bool
}

func (r *javaReply) Write(p []byte) (int, error) {
	if !strings.HasPrefix(r.remaining, string(p)) {
		r.mismatch = true
	} else {
		r.remaining = r.remaining[len(p):]
	}
	return len(p), nil
}

// B-BR-FIS-NFS-006. Java receives only the pinned public leaf and the synthetic
// document on stdin. A missing JDK, timeout or other error is never a refusal.
func checkJavaDPS(t *testing.T, der, document []byte, valid bool) {
	t.Helper()
	source, err := filepath.Abs("../../../../../../scripts/fiscal_schemas/VerifyDPS.java")
	if err != nil {
		t.Fatal("cannot locate the offline DPS verifier")
	}
	code, token := 0, "PASS\n"
	if !valid {
		code, token = 3, "INVALID\n"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	// Use source-file mode directly. Some Java 21 installations provide
	// jdk.compiler but omit the release archive needed by --source 21.
	cmd := exec.CommandContext(ctx, "java", "-Xmx96m", "-XX:ActiveProcessorCount=2", "-XX:-UsePerfData", source)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"LC_ALL=C.UTF-8"}
	cmd.WaitDelay = time.Second
	cmd.Stdin = io.MultiReader(strings.NewReader(base64.StdEncoding.EncodeToString(der)+"\n"), bytes.NewReader(document))
	out, diagnostics := &javaReply{remaining: token}, &javaReply{}
	cmd.Stdout, cmd.Stderr = out, diagnostics
	err = cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil {
		t.Fatal("offline Java DPS verifier unavailable or timed out")
	}
	if cmd.ProcessState.ExitCode() != code || (err == nil) != valid || out.mismatch || out.remaining != "" || diagnostics.mismatch {
		t.Fatalf("unexpected DPS verifier result (exit %d, expected %d)", cmd.ProcessState.ExitCode(), code)
	}
}

func TestDPSJavaVerify(t *testing.T) {
	switch os.Getenv("NFSE_JAVA_VERIFY") {
	case "":
		t.Skip("set NFSE_JAVA_VERIFY=1 to run the offline Java 21 verification")
	case "1":
	default:
		t.Fatal("NFSE_JAVA_VERIFY must be empty or 1")
	}
	s := exampleDPS()
	key := localKey(t)
	der := signingDER(t, key, s.ProviderCNPJ, s.IssuedAt)
	sign := func(snapshot dps.Snapshot) []byte {
		t.Helper()
		signed, err := SignDPS(t.Context(), snapshot, key, der, func() time.Time { return snapshot.IssuedAt }, permitExample)
		if err != nil {
			t.Fatal("cannot prepare the synthetic DPS")
		}
		return signed.Bytes()
	}
	ordinary := sign(s)
	rtc := s
	rtc.Number++
	rtc.NBS = "120012000"
	rtc.RTC = &dps.RTC{Operation: "050101", CST: "000", Classification: "000001"}
	reformed := sign(rtc)
	if bytes.Contains(ordinary, []byte("<IBSCBS>")) || !bytes.Contains(reformed, []byte("<IBSCBS>")) {
		t.Fatal("expected separate ordinary and RTC examples")
	}
	t.Run("ordinary", func(t *testing.T) { checkJavaDPS(t, der, ordinary, true) })
	t.Run("RTC", func(t *testing.T) { checkJavaDPS(t, der, reformed, true) })
	for _, tc := range []struct{ name, before, after string }{
		{"payload", "<vServ>123.45", "<vServ>123.46"},
		{"reference", "#" + s.ID(), "#" + rtc.ID()},
		{"duplicate-target", "<Signature ", "<infDPS Id=\"" + s.ID() + "\"/><Signature "},
		{"external-reference", "#" + s.ID(), "urn:synthetic:unavailable"},
		{"doctype", "<DPS ", "<!DOCTYPE DPS><DPS "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if bytes.Count(ordinary, []byte(tc.before)) != 1 {
				t.Fatal("synthetic mutation target missing or ambiguous")
			}
			checkJavaDPS(t, der, bytes.Replace(ordinary, []byte(tc.before), []byte(tc.after), 1), false)
		})
	}
	t.Run("signature", func(t *testing.T) {
		const tag = "<SignatureValue>"
		changed := bytes.Clone(reformed)
		start := bytes.Index(changed, []byte(tag))
		if start < 0 || start+len(tag) >= len(changed) {
			t.Fatal("missing signature value")
		}
		i := start + len(tag)
		if changed[i] == 'A' {
			changed[i] = 'B'
		} else {
			changed[i] = 'A'
		}
		checkJavaDPS(t, der, changed, false)
	})
	t.Run("different-leaf-same-key", func(t *testing.T) {
		other := signingDER(t, key, s.ProviderCNPJ, s.IssuedAt.Add(time.Second))
		checkJavaDPS(t, other, ordinary, false)
	})
}
