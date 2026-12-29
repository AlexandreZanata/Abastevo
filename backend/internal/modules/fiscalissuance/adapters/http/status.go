package http

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

type operationRead struct {
	OperationID string `json:"operation_id"`
}

func (in *operationRead) UnmarshalJSON(raw []byte) error {
	type plain operationRead
	var v plain
	if httpapi.DecodeJSON(raw, &v) != nil || checkFields(raw, false, "operation_id") != nil {
		return orgapi.Malformed
	}
	*in = operationRead(v)
	return nil
}
