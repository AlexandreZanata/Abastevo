package adapters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"time"
)

func TestDPSIndependentApproval(t *testing.T) {
	const operator = "a0000000-0000-4000-8000-000000000001"
	now := time.Unix(1800000000, 0).UTC()
	a := DPSApproval{OperationID: operator, ReviewerID: "a0000000-0000-4000-8000-000000000002", FirstNumber: 51, Expires: now.Unix() + 1, PreviewHash: dpsHash([]byte("snapshot")), LeafHash: dpsHash([]byte("leaf"))}
	if !a.valid(operator, 51, now) {
		t.Fatal("valid independent approval refused")
	}
	for _, change := range []func(*DPSApproval){
		func(v *DPSApproval) { v.OperationID = "" },
		func(v *DPSApproval) { v.ReviewerID = operator },
		func(v *DPSApproval) { v.FirstNumber = 52 },
		func(v *DPSApproval) { v.FirstNumber = 0 },
		func(v *DPSApproval) { v.Expires = now.Unix() },
		func(v *DPSApproval) { v.LeafHash = "invalid" },
		func(v *DPSApproval) { v.PreviewHash = "" }} {
		bad := a
		change(&bad)
		if bad.valid(operator, 51, now) {
			t.Fatal("invalid approval")
		}
	}
	w := DPSWorker{LeafDER: []byte("sensitive-leaf")}
	for _, v := range []any{w, &w} {
		data, err := json.Marshal(v)
		if err != nil || !bytes.Equal(data, []byte(`"[private DPS worker]"`)) || fmt.Sprintf("%#v", v) != "[private DPS worker]" {
			t.Fatal("worker diagnostic")
		}
	}
}

func TestDPSPrivateSourceRoundTrip(t *testing.T) {
	var src dpsSource
	src.CNPJ = "private issuer"
	src.Input.Description = "private description"
	src.Input.EntityRevision = 2
	src.Input.SimplesBasisPoints = new(17)
	src.XML = []byte("private bytes")
	src.Input.Competence = "2026-11-01"
	raw, err := src.privateBytes()
	var decoded dpsSource
	if err != nil || json.Unmarshal(raw, &decoded) != nil || !reflect.DeepEqual(src, decoded) {
		t.Fatal("protected source lost data")
	}
	before := src.binding("org", "member", "actor")
	src.Input.EntityRevision++
	if before == src.binding("org", "member", "actor") {
		t.Fatal("revision omitted from approval binding")
	}
	for _, s := range []any{src, dpsJob{source: src, signed: []byte("private signing value")}, src.Input} {
		raw, err := json.Marshal(s)
		if err != nil || bytes.Contains(raw, []byte("private issuer")) || bytes.Contains(raw, []byte("private description")) || strings.Contains(fmt.Sprintf("%#v", s), "private issuer") {
			t.Fatal("private state exposed in normal diagnostics")
		}
	}
}

func TestDPSIntentDeadlines(t *testing.T) {
	var j dpsJob
	at := time.Unix(1800000000, 0)
	j.row.RecordedAt.Time = at
	j.source.Approval.Expires = at.Add(10 * time.Second).Unix()
	if j.deadline(dispatch.Submit).Sub(at) != 10*time.Second || j.deadline(dispatch.Sign).Sub(at) != 10*time.Second {
		t.Fatal("approval deadline")
	}
	j.source.Approval.Expires = at.Add(time.Hour).Unix()
	if j.deadline(dispatch.Submit).Sub(at) != time.Minute || j.deadline(dispatch.Sign).Sub(at) != time.Minute {
		t.Fatal("worker lease")
	}
	j.row.Checks = 1
	j.source.Approval.Expires = at.Add(-time.Hour).Unix()
	if j.deadline(dispatch.Lookup).Sub(at) != 2*time.Minute {
		t.Fatal("recovery depends on expired signing grant")
	}
}
