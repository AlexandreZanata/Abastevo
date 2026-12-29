package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// The protected approval pins the exact signing leaf across rotations.
// The batch also requires the independent BatchPolicy on every use.
func (w NFeWorker) checkedBatch(ctx context.Context, j nfeJob, signed []byte) (*nfe.Batch55, error) {
	pin, err := hex.DecodeString(j.source.Approval.LeafHash)
	if err != nil || len(pin) != sha256.Size || len(signed) > 16<<10 {
		return nil, app.ErrUnavailable
	}
	return nfe.NewBatch55(ctx, j.snapshot, uint64(j.source.Approval.Lot), signed, sha256.Sum256(signed), [32]byte(pin), w.Policy)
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
