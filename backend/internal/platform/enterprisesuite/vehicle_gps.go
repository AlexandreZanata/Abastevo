package enterprisesuite

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	billpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	connectorpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/adapters"
	connector "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trippg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

var errVehicleGPS = errors.New("vehicle GPS delivery not confirmed")

type vehicleGPSConfig struct {
	Purpose      string `json:"purpose"`
	Organization string `json:"organization_id"`
	Connection   string `json:"connection_id"`
	Approval     string `json:"approval_id"`
	Revision     int64  `json:"approval_revision"`
	Provider     string `json:"provider_code"`
	Asset        string `json:"asset_id"`
	Credential   string `json:"credential_ref"`
	KeyHex       string `json:"key_hex"`
	Database     struct {
		User     string `json:"user"`
		Password string `json:"password"`
		Name     string `json:"name"`
		Port     uint16 `json:"port"`
	} `json:"database"`
	key [32]byte
}

func (vehicleGPSConfig) String() string   { return "[private vehicle GPS configuration]" }
func (vehicleGPSConfig) GoString() string { return "[private vehicle GPS configuration]" }

func readVehicleGPSConfig(path string) (*vehicleGPSConfig, error) {
	const maxConfig = 16 << 10
	if !filepath.IsAbs(path) {
		return nil, errVehicleGPS
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfig {
		return nil, errVehicleGPS
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errVehicleGPS
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || (opened.Mode() != 0600 && opened.Mode() != 0400) {
		return nil, errVehicleGPS
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	defer clear(raw)
	var cfg vehicleGPSConfig
	if err != nil || len(raw) > maxConfig || httpapi.DecodeJSON(raw, &cfg) != nil ||
		cfg.Purpose != "vehicle-gps-v2" || cfg.Revision < 1 || cfg.Provider == "" ||
		!audit.ValidID(cfg.Organization) || !audit.ValidID(cfg.Connection) || !audit.ValidID(cfg.Approval) ||
		!audit.ValidID(cfg.Asset) || !audit.ValidID(cfg.Credential) || len(cfg.KeyHex) != 64 ||
		cfg.Database.User == "" || cfg.Database.Password == "" || cfg.Database.Port == 0 ||
		cfg.Database.Name == "" || strings.ContainsAny(cfg.Database.Name, "/\\") {
		return nil, errVehicleGPS
	}
	if _, err := hex.Decode(cfg.key[:], []byte(cfg.KeyHex)); err != nil || cfg.key == [32]byte{} {
		return nil, errVehicleGPS
	}
	cfg.KeyHex = ""
	return &cfg, nil
}

// The first line is the tag. Every byte after LF belongs to the signed body,
// including whitespace and any trailing newline emitted by the bridge.
func readVehicleGPSBatch(input io.Reader) (string, []byte, error) {
	const maxWire = 65 + orgapi.MaxBodyBytes
	wire, err := io.ReadAll(io.LimitReader(input, maxWire+1))
	if err != nil || len(wire) <= 65 || len(wire) > maxWire || wire[64] != '\n' {
		return "", nil, errVehicleGPS
	}
	tag := string(wire[:64])
	if _, err := hex.DecodeString(tag); err != nil {
		return "", nil, errVehicleGPS
	}
	return tag, wire[65:], nil
}

// IngestVehicleGPS consumes one local delivery. Only the installed binding
// chooses its scope, never the input. The result says whether it was a replay.
// The command has no quality-only credentials or public transport.
func IngestVehicleGPS(ctx context.Context, path string, input io.Reader) (bool, error) {
	// A libpq service or options file must not override the private binding.
	if input == nil || os.Getenv("PGSERVICE") != "" || os.Getenv("PGOPTIONS") != "" || os.Getenv("PGPASSWORD") != "" {
		return false, errVehicleGPS
	}
	tag, body, err := readVehicleGPSBatch(input)
	if err != nil {
		return false, errVehicleGPS
	}
	defer clear(body)
	cfg, err := readVehicleGPSConfig(path)
	if err != nil {
		return false, errVehicleGPS
	}
	defer clear(cfg.key[:])
	org, err := kernel.ParseOrgID(cfg.Organization)
	if err != nil {
		return false, errVehicleGPS
	}
	scope, err := kernel.NewOrgScope(org)
	if err != nil {
		return false, errVehicleGPS
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	db := cfg.Database
	dsn := url.URL{Scheme: "postgres", Host: "127.0.0.1:" + strconv.Itoa(int(db.Port)), User: url.UserPassword(db.User, db.Password), Path: "/" + db.Name, RawQuery: "sslmode=disable"}
	pool, err := database.Open(ctx, dsn.String(), database.CounterOptions())
	if err != nil {
		return false, errVehicleGPS
	}
	defer pool.Close()
	caps, err := capability.NewCatalog(CapabilityCodes())
	if err != nil {
		return false, errVehicleGPS
	}
	flags := cappg.NewStore(pool.Underlying(), caps, nil)
	flags.PlanWrites = billpg.EntitlementStore{Pool: pool.Underlying(), Capabilities: caps, Now: time.Now}
	service := connectorpg.Telematics{
		Access:   connectorpg.Access{Pool: pool.Underlying(), Flags: flags},
		Tracking: &trackingpg.Store{}, Trips: &trippg.Store{},
		VehicleGPS: func(_ context.Context, current kernel.OrgScope, approval connector.Approval) ([]byte, error) {
			if current != scope || approval.Kind != connector.Telematics || approval.ID != cfg.Approval ||
				approval.Revision != cfg.Revision || approval.Provider != cfg.Provider || approval.Resource != cfg.Asset ||
				approval.Credential.Reference() != cfg.Credential {
				return nil, connector.ErrDenied
			}
			return cfg.key[:], nil
		},
	}
	receipt, err := service.Accept(ctx, scope, cfg.Connection, body, tag)
	if err != nil {
		return false, errVehicleGPS
	}
	return receipt.Replayed, nil
}
