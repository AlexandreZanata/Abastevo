package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

// Service is the owner and computer side of the helpdesk.
type Service struct {
	Store Store
	// Objects is nil while private storage is not configured; every route
	// then answers that the helpdesk is unavailable.
	Objects Objects
	// Secret signs capabilities; at least 32 bytes.
	Secret []byte
	// NewID mints the UUIDs of reports, messages and files.
	NewID func() (string, error)
	// Budget caps the bytes of all reports together; zero takes the default.
	Budget int64
	Clock  func() time.Time
}

// Available reports whether the module can serve.
func (s *Service) Available() bool {
	return s != nil && s.Store != nil && s.Objects != nil && s.NewID != nil && len(s.Secret) >= 32
}

func (s *Service) now() time.Time {
	now := time.Now()
	if s.Clock != nil {
		now = s.Clock()
	}
	// PostgreSQL keeps microseconds; a finer instant would not read back.
	return now.UTC().Truncate(time.Microsecond)
}

func (s *Service) budget() int64 {
	if s.Budget > 0 {
		return s.Budget
	}
	return domain.DefaultBudgetBytes
}

var uuidText = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// UUID returns the canonical form of a UUID written in either case.
func UUID(raw string) (string, bool) {
	lower := strings.ToLower(raw)
	return lower, uuidText.MatchString(lower)
}

// ReportInput is a new report as the client sent it.
type ReportInput struct {
	ClientToken string
	Category    string
	Subject     string
	Body        string
	AppVersion  string
	OSVersion   string
	DeviceModel string
	FileIDs     []string
}

// ReplyInput is a reply as the client sent it.
type ReplyInput struct {
	ClientToken string
	Body        string
	FileIDs     []string
}

func fileIDs(raw []string) ([]string, bool) {
	if len(raw) > domain.MaxFilesPerMessage {
		return nil, false
	}
	ids := make([]string, 0, len(raw))
	for _, value := range raw {
		id, ok := UUID(value)
		if !ok || slices.Contains(ids, id) {
			return nil, false
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, true
}

// requestHash identifies what one send asked for, so that a repeated client
// token is told apart from a reused one.
func requestHash(parts ...any) []byte {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return sum[:]
}

func (s *Service) ids(count int) ([]string, error) {
	out := make([]string, count)
	for i := range out {
		id, err := s.NewID()
		if err != nil {
			return nil, ErrUnavailable
		}
		out[i] = id
	}
	return out, nil
}

// CreateReport opens a report with its first message.
func (s *Service) CreateReport(ctx context.Context, accountID string, in ReportInput) (Report, error) {
	token, tokenOK := UUID(in.ClientToken)
	category := domain.Category(in.Category)
	subject, errSubject := domain.CleanSubject(in.Subject)
	body, errBody := domain.CleanBody(in.Body)
	app, errApp := domain.CleanDiagnostic(in.AppVersion, domain.MaxAppVersion)
	system, errOS := domain.CleanDiagnostic(in.OSVersion, domain.MaxOSVersion)
	device, errDevice := domain.CleanDiagnostic(in.DeviceModel, domain.MaxDeviceModel)
	files, filesOK := fileIDs(in.FileIDs)
	if !tokenOK || !category.Valid() || !filesOK || errors.Join(errSubject, errBody, errApp, errOS, errDevice) != nil {
		return Report{}, ErrInvalid
	}
	ids, err := s.ids(3)
	if err != nil {
		return Report{}, err
	}
	return s.Store.CreateReport(ctx, NewReport{
		AccountID: accountID, ID: ids[0], MessageID: ids[1], MessageToken: ids[2], ClientToken: token,
		RequestHash: requestHash(category, subject, body, app, system, device, files),
		Category:    category, Subject: subject, Body: body,
		AppVersion: app, OSVersion: system, DeviceModel: device, FileIDs: files, Now: s.now(),
	})
}

// Reply adds the owner's message to a report.
func (s *Service) Reply(ctx context.Context, accountID, reportID string, in ReplyInput) (Report, error) {
	report, ok := UUID(reportID)
	if !ok {
		return Report{}, ErrNotFound
	}
	token, tokenOK := UUID(in.ClientToken)
	body, errBody := domain.CleanBody(in.Body)
	files, filesOK := fileIDs(in.FileIDs)
	if !tokenOK || !filesOK || errBody != nil {
		return Report{}, ErrInvalid
	}
	ids, err := s.ids(1)
	if err != nil {
		return Report{}, err
	}
	return s.Store.Reply(ctx, NewMessage{
		AccountID: accountID, ReportID: report, ID: ids[0], ClientToken: token,
		RequestHash: requestHash(report, body, files), Body: body, FileIDs: files, Now: s.now(),
	})
}

// List returns one newest-first page, the position of the next one and how
// many reports are not yet resolved.
func (s *Service) List(ctx context.Context, accountID string, after *Position, limit int) ([]Report, *Position, int, error) {
	reports, open, err := s.Store.ListReports(ctx, accountID, after, limit+1)
	if err != nil {
		return nil, nil, 0, err
	}
	var next *Position
	if len(reports) > limit {
		reports = reports[:limit]
		last := reports[limit-1]
		next = &Position{At: last.LastMessageAt, ID: last.ID}
	}
	return reports, next, open, nil
}

// Read returns one owned report and clears its unread mark.
func (s *Service) Read(ctx context.Context, accountID, reportID string) (Report, error) {
	id, ok := UUID(reportID)
	if !ok {
		return Report{}, ErrNotFound
	}
	return s.Store.ReadReport(ctx, accountID, id)
}

// Close ends one owned report for good.
func (s *Service) Close(ctx context.Context, accountID, reportID string) (Report, error) {
	id, ok := UUID(reportID)
	if !ok {
		return Report{}, ErrNotFound
	}
	return s.Store.CloseReport(ctx, accountID, id, s.now())
}

// Declaration is what a client says about a file before sending one byte.
type Declaration struct {
	ClientToken string
	Kind        string
	Bytes       int64
	SHA256      string
}

// Part is one slice of an upload. URL is empty when nothing may be sent.
type Part struct {
	Index    int
	Length   int64
	Received bool
	URL      string
}

// Upload is a reservation and the state of each of its parts.
type Upload struct {
	FileID    string
	State     domain.FileState
	ExpiresAt time.Time
	Parts     []Part
}

// Reserve declares an attachment. Repeating it answers the same file with
// fresh part addresses, so an interrupted upload resumes.
func (s *Service) Reserve(ctx context.Context, accountID string, d Declaration) (Upload, error) {
	token, tokenOK := UUID(d.ClientToken)
	kind := domain.Kind(d.Kind)
	if !tokenOK || d.Bytes < 1 {
		return Upload{}, ErrInvalid
	}
	switch err := domain.CheckDeclaration(kind, d.Bytes, d.SHA256); {
	case errors.Is(err, domain.ErrFileSize):
		return Upload{}, ErrTooLarge
	case err != nil:
		return Upload{}, ErrInvalid
	}
	ids, err := s.ids(1)
	if err != nil {
		return Upload{}, err
	}
	file, err := s.Store.ReserveFile(ctx, NewFile{
		AccountID: accountID, ID: ids[0], ClientToken: token, Kind: kind, Bytes: d.Bytes, SHA256: d.SHA256,
		Budget: s.budget(), Now: s.now(),
	})
	if err != nil {
		return Upload{}, err
	}
	expires := s.now().Add(domain.PartAddressLifetime).Truncate(time.Second)
	upload := Upload{FileID: file.ID, State: file.State, ExpiresAt: expires}
	for index := range domain.PartCount(file.Declared) {
		length, _ := domain.PartLength(file.Declared, index)
		part := Part{Index: index, Length: length, Received: file.Received(index)}
		if file.State == domain.Reserved && !part.Received {
			number := strconv.Itoa(index)
			part.URL = s.address("/v1/helpdesk/files/"+file.ID+"/parts/"+number, expires, partCapability, file.ID, number)
		}
		upload.Parts = append(upload.Parts, part)
	}
	return upload, nil
}

// PartTarget is what one part transfer must carry.
type PartTarget struct {
	// Account owns the file; it shares the places of uploads.
	Account  string
	FileID   string
	Index    int
	Length   int64
	Received bool
}

// Part checks a part capability before any byte is read.
func (s *Service) Part(ctx context.Context, fileID, index, expires, token string) (PartTarget, error) {
	if err := s.check(expires, token, partCapability, fileID, index); err != nil {
		return PartTarget{}, err
	}
	number, err := strconv.Atoi(index)
	if err != nil {
		return PartTarget{}, ErrNotFound
	}
	file, err := s.Store.FileByID(ctx, fileID)
	if err != nil {
		return PartTarget{}, err
	}
	length, ok := domain.PartLength(file.Declared, number)
	if !ok {
		return PartTarget{}, ErrNotFound
	}
	target := PartTarget{Account: file.AccountID, FileID: file.ID, Index: number, Length: length, Received: file.Received(number)}
	if !target.Received && (file.State != domain.Reserved || !file.HeldUntil.After(s.now())) {
		return PartTarget{}, ErrConflict
	}
	return target, nil
}

// StorePart keeps one part of the exact length.
func (s *Service) StorePart(ctx context.Context, target PartTarget, data []byte) error {
	if int64(len(data)) != target.Length {
		return ErrInvalid
	}
	if target.Received {
		return nil
	}
	if err := s.Objects.PutPart(ctx, target.FileID, target.Index, data); err != nil {
		return ErrUnavailable
	}
	return s.Store.MarkPart(ctx, target.FileID, target.Index, s.now())
}

// Complete queues processing once every part arrived.
func (s *Service) Complete(ctx context.Context, accountID, fileID string) (File, error) {
	id, ok := UUID(fileID)
	if !ok {
		return File{}, ErrNotFound
	}
	file, err := s.Store.CompleteFile(ctx, accountID, id, s.now())
	return file.File, err
}

// Status reads one owned file.
func (s *Service) Status(ctx context.Context, accountID, fileID string) (File, error) {
	id, ok := UUID(fileID)
	if !ok {
		return File{}, ErrNotFound
	}
	file, err := s.Store.OwnerFile(ctx, accountID, id)
	return file.File, err
}

// Link is a short address of one processed file on the API origin.
type Link struct {
	URL       string
	ExpiresAt time.Time
}

// Link gives the owner a short address of a processed file.
func (s *Service) Link(ctx context.Context, accountID, fileID string) (Link, error) {
	id, ok := UUID(fileID)
	if !ok {
		return Link{}, ErrNotFound
	}
	file, err := s.Store.OwnerFile(ctx, accountID, id)
	if err != nil {
		return Link{}, err
	}
	if file.State != domain.Ready {
		return Link{}, ErrNotFound
	}
	expires := s.now().Add(domain.LinkLifetime).Truncate(time.Second)
	return Link{URL: s.address("/v1/helpdesk/content/"+id, expires, contentCapability, id), ExpiresAt: expires}, nil
}

// AdminLink is the address of an opened file for one administrator. The
// caller has checked the permission and recorded the audit.
func (s *Service) AdminLink(fileID, actor string) Link {
	expires := s.now().Add(domain.LinkLifetime).Truncate(time.Second)
	return Link{URL: s.address("/v1/admin/helpdesk/files/"+fileID+"/content", expires,
		adminContentCapability, fileID, actor), ExpiresAt: expires}
}

// ThumbnailVariant names the small copy of a picture in its address.
const ThumbnailVariant = "thumbnail"

// ThumbnailAddress is the owner's short address of the small copy of a
// picture. The caller knows that the file is the owner's and has one.
func (s *Service) ThumbnailAddress(fileID string) string {
	expires := s.now().Add(domain.LinkLifetime).Truncate(time.Second)
	return s.address("/v1/helpdesk/content/"+fileID, expires, thumbnailCapability, fileID, ThumbnailVariant) +
		"&variant=" + ThumbnailVariant
}

// Content is one processed file that a capability allows to read.
type Content struct {
	Kind domain.Kind
	Size int64
	Key  string
	// Account owns the file; it shares the places of downloads.
	Account string
}

// Content serves the owner capability.
func (s *Service) Content(ctx context.Context, fileID, expires, token string) (Content, error) {
	if err := s.check(expires, token, contentCapability, fileID); err != nil {
		return Content{}, err
	}
	return s.content(ctx, fileID)
}

// ThumbnailContent serves the capability of the small copy of a picture.
func (s *Service) ThumbnailContent(ctx context.Context, fileID, expires, token string) (Content, error) {
	if err := s.check(expires, token, thumbnailCapability, fileID, ThumbnailVariant); err != nil {
		return Content{}, err
	}
	file, err := s.Store.FileByID(ctx, fileID)
	if err != nil {
		return Content{}, err
	}
	if file.State != domain.Ready || file.ThumbnailKey == "" {
		return Content{}, ErrNotFound
	}
	return Content{Kind: domain.Picture, Size: file.ThumbnailBytes, Key: file.ThumbnailKey, Account: file.AccountID}, nil
}

// AdminContent serves the capability bound to one administrator.
func (s *Service) AdminContent(ctx context.Context, fileID, actor, expires, token string) (Content, error) {
	if err := s.check(expires, token, adminContentCapability, fileID, actor); err != nil {
		return Content{}, err
	}
	return s.content(ctx, fileID)
}

func (s *Service) content(ctx context.Context, fileID string) (Content, error) {
	file, err := s.Store.FileByID(ctx, fileID)
	if err != nil {
		return Content{}, err
	}
	if file.State != domain.Ready {
		return Content{}, ErrNotFound
	}
	return Content{Kind: file.Kind, Size: file.Bytes, Key: file.FinalKey, Account: file.AccountID}, nil
}

// Open streams length bytes of the file from start, so that a request reads
// from storage only what it answers with.
func (s *Service) Open(ctx context.Context, c Content, start, length int64) (io.ReadCloser, error) {
	body, err := s.Objects.Open(ctx, c.Key, start, length, c.Size)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	return body, nil
}

func digest(purpose, value string) string {
	sum := sha256.Sum256([]byte(purpose + "\n" + value))
	return hex.EncodeToString(sum[:])
}

const (
	codePurpose    = "helpdesk-web-code"
	sessionPurpose = "helpdesk-web-session"
)

// newCode draws the code from an alphabet of 32 symbols, so that every byte
// maps to one without bias.
func newCode() (string, error) {
	raw := make([]byte, domain.CodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	for i, b := range raw {
		raw[i] = domain.CodeAlphabet[int(b)%len(domain.CodeAlphabet)]
	}
	return string(raw), nil
}

// CreateCode gives the account a new single-use code; the previous one stops
// working (B-BR-HELP-08).
func (s *Service) CreateCode(ctx context.Context, accountID, familyID string) (string, time.Time, error) {
	family, ok := UUID(familyID)
	if !ok {
		return "", time.Time{}, ErrAuth
	}
	now := s.now()
	expires := now.Add(domain.CodeLifetime).Truncate(time.Second)
	for range 2 {
		code, err := newCode()
		if err != nil {
			return "", time.Time{}, ErrUnavailable
		}
		err = s.Store.ReplaceCode(ctx, accountID, family, digest(codePurpose, code), now, expires)
		if errors.Is(err, ErrCollision) {
			continue
		}
		return code, expires, err
	}
	return "", time.Time{}, ErrUnavailable
}

// Session is a computer session; the token exists only in this value.
type Session struct {
	Token      string
	ExpiresAt  time.Time
	PublicName string
}

// OpenSession exchanges a code for a session. A wrong, used or expired code
// answers the same refusal.
func (s *Service) OpenSession(ctx context.Context, rawCode string) (Session, error) {
	code := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(rawCode))
	if len(code) != domain.CodeLength || strings.Trim(code, domain.CodeAlphabet) != "" {
		return Session{}, ErrAuth
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Session{}, ErrUnavailable
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	now := s.now()
	expires := now.Add(domain.SessionLifetime).Truncate(time.Second)
	name, err := s.Store.OpenSession(ctx, digest(codePurpose, code), digest(sessionPurpose, token), now, expires)
	if err != nil {
		return Session{}, err
	}
	return Session{Token: token, ExpiresAt: expires, PublicName: name}, nil
}

// SessionAccount resolves a helpdesk token.
func (s *Service) SessionAccount(ctx context.Context, token string) (string, error) {
	return s.Store.SessionAccount(ctx, digest(sessionPurpose, token), s.now())
}

// EndSession forgets a helpdesk token; an unknown one is already forgotten.
func (s *Service) EndSession(ctx context.Context, token string) error {
	return s.Store.EndSession(ctx, digest(sessionPurpose, token))
}
