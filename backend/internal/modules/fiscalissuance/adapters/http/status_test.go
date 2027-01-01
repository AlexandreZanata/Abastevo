package http

import (
	"context"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
)

type statusPort struct {
	app.Operations
	asked []string
}

func (s *statusPort) OperationStatus(_ context.Context, _ app.Principal, id string) (app.OperationStatus, error) {
	s.asked = append(s.asked, id)
	return app.OperationStatus{ID: id, State: app.OperationAbsent}, nil
}

func TestOperationStatusRequest(t *testing.T) {
	const id = "71d5d342-d450-464f-890a-52cefeac8223"
	port := new(statusPort)
	for _, raw := range []string{`{}`, `{"operation_id":""}`, `{"operation_id":null}`, `{"operation_id":1}`, `{"OPERATION_ID":"` + id + `"}`,
		`{"operation_id":"` + id + `","schema_version":1}`, `{"operation_id":"` + id + `","operation_id":"` + id + `"}`, `[]`} {
		if _, err := invoke(t.Context(), port, app.Principal{}, app.SignedRequest{Action: client.StatusAction, Body: []byte(raw)}, nil); err == nil || len(port.asked) != 0 {
			t.Error("accepted", raw)
		}
	}
	out, err := invoke(t.Context(), port, app.Principal{}, app.SignedRequest{Action: client.StatusAction, Body: []byte(`{"operation_id":"` + id + `"}`)}, nil)
	if err != nil || out.(app.OperationStatus).ID != id || len(port.asked) != 1 {
		t.Fatal(out, err)
	}
}
