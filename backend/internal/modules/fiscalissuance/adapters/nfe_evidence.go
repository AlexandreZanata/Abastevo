package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// The protected approval pins the exact signing leaf across rotations.
// The batch also requires the independent BatchPolicy on every use.
func (w NFeWorker) checkedBatch(ctx context.Context, j nfeJob, signed []byte) (*nfe.Batch55, error) {
	pin, err := hex.DecodeString(j.source.Approval.LeafHash)
	if err != nil || len(pin) != sha256.Size || len(signed) > 16<<10 {
		return nil, app.ErrUnavailable
	}
	admit := nfe.NewBatch55
	if j.snapshot.Model == "65" {
		admit = nfe.NewBatch65
	}
	return admit(ctx, j.snapshot, uint64(j.source.Approval.Lot), signed, sha256.Sum256(signed), [32]byte(pin), w.Policy)
}

const receiptHeader = 1 + sha256.Size + 4

// Version 1 preserves the SOAP capture and nfeProc together. Only a
// verified lookup carries a transport pin. The row's check count selects
// the expected route independently of the protected receipt.
func nfeReceipt(ctx context.Context, b *nfe.Batch55, lookup bool, pin [32]byte, soap []byte) []byte {
	if lookup != (pin != [32]byte{}) || len(soap) == 0 || len(soap) > 1<<20-receiptHeader {
		return nil
	}
	var archive nfe.Archive55
	var err error
	if lookup {
		archive, err = b.MatchLookup(ctx, soap, pin)
	} else {
		archive, err = b.Match(ctx, soap)
	}
	if err != nil || len(archive.Processed) == 0 || receiptHeader+len(soap)+len(archive.Processed) > 1<<20 {
		return nil
	}
	dst := make([]byte, receiptHeader, receiptHeader+len(soap)+len(archive.Processed))
	dst[0] = 1
	copy(dst[1:], pin[:])
	binary.BigEndian.PutUint32(dst[1+sha256.Size:], uint32(len(soap)))
	dst = append(dst, archive.Protocol.XML...)
	return append(dst, archive.Processed...)
}

func validNFeReceipt(ctx context.Context, b *nfe.Batch55, lookup bool, raw []byte) bool {
	if len(raw) <= receiptHeader || len(raw) > 1<<20 || raw[0] != 1 {
		return false
	}
	n := binary.BigEndian.Uint32(raw[1+sha256.Size : receiptHeader])
	if n == 0 || n >= uint32(len(raw)-receiptHeader) {
		return false
	}
	rebuilt := nfeReceipt(ctx, b, lookup, [32]byte(raw[1:]), raw[receiptHeader:receiptHeader+int(n)])
	return bytes.Equal(rebuilt, raw)
}

func nfeEvidenceKind(stage dispatch.State) string {
	switch stage {
	case dispatch.Matched, dispatch.Rejected:
		return string(stage)
	case dispatch.Uncertain:
		return "OBSERVED"
	}
	return ""
}

// The row's check count selects the expected route for each kind.
func validNFeEvidence(ctx context.Context, j nfeJob, stage dispatch.State, raw []byte) bool {
	lookup := j.row.Checks > 0
	switch stage {
	case dispatch.Matched:
		return validNFeReceipt(ctx, j.batch, lookup, raw)
	case dispatch.Rejected:
		_, soap, ok := openNFeReply(raw)
		return ok && !lookup && bytes.Equal(nfeRefusal(ctx, j.batch, soap), raw)
	case dispatch.Uncertain:
		pin, soap, ok := openNFeReply(raw)
		return ok && bytes.Equal(nfeObservation(j.snapshot.AccessKey(), lookup, pin, soap), raw)
	}
	return false
}

const replyHeader = 1 + sha256.Size

// Version 2 holds one original SOAP reply that produced no nfeProc, after
// the transport pin of a lookup or zeros (B-BR-FIS-121 and 125).
func nfeReply(pin [32]byte, soap []byte) []byte {
	if len(soap) == 0 || len(soap) > 1<<20-replyHeader {
		return nil
	}
	return append(append([]byte{2}, pin[:]...), soap...)
}

func openNFeReply(raw []byte) (pin [32]byte, soap []byte, ok bool) {
	if len(raw) <= replyHeader || len(raw) > 1<<20 || raw[0] != 2 {
		return pin, nil, false
	}
	return [32]byte(raw[1:replyHeader]), raw[replyHeader:], true
}

func nfeRefusal(ctx context.Context, b *nfe.Batch55, soap []byte) []byte {
	if _, err := b.Refused(ctx, soap); err != nil {
		return nil
	}
	return nfeReply([32]byte{}, soap)
}

func nfeObservation(key string, lookup bool, pin [32]byte, soap []byte) []byte {
	if _, ok := nfe.Observe55(soap, key, lookup); !ok || lookup != (pin != [32]byte{}) {
		return nil
	}
	return nfeReply(pin, soap)
}
