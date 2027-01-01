package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
)

func TestReviewDiagnostics(t *testing.T) {
	const id = "7b0e2a54-0000-4000-8000-000000002301"
	for _, v := range []any{
		DraftReview{DraftID: id, Facts: review.Facts{ProviderCity: "5107925"}},
		ServiceReview{DraftID: id, Amount: 12345},
	} {
		var output bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}}))
		log.Info("review", "record", v)
		for _, diagnostic := range []string{output.String(), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v)} {
			if !strings.Contains(diagnostic, "[private fiscal review]") || strings.Contains(diagnostic, id) || strings.Contains(diagnostic, "5107925") || strings.Contains(diagnostic, "12345") {
				t.Fatal("diagnostic disclosed private review")
			}
		}
		b, err := json.Marshal(v)
		if err != nil || !bytes.Contains(b, []byte(id)) {
			t.Fatal("redaction changed the private wire contract")
		}
	}
}
