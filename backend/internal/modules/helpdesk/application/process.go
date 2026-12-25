package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	evidencemedia "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters/media"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

// orphanAfter is how long a processed object may exist before the sweep takes
// it for the leftover of a job that died. It outlives any one attempt.
const orphanAfter = time.Hour

// Processed describes what processing stored.
type Processed struct {
	Key            string
	Bytes          int64
	Width          int
	Height         int
	DurationMillis int64
}

// ProcessStore is what processing needs of the store.
type ProcessStore interface {
	FileByID(ctx context.Context, fileID string) (StoredFile, error)
	QueuePurge(ctx context.Context, key string, due time.Time) error
	// FinishReady keeps the object unless the file went away meanwhile.
	FinishReady(ctx context.Context, fileID string, done Processed) (bool, error)
	Refuse(ctx context.Context, fileID string) error
}

// Processor turns the received parts into the only bytes that are ever served,
// or refuses them (ADR-035).
type Processor struct {
	Store   ProcessStore
	Objects Objects
	Clock   func() time.Time
}

func (p Processor) now() time.Time {
	if p.Clock != nil {
		return p.Clock()
	}
	return time.Now()
}

// Process ends an uploaded file READY or REFUSED. An error means that nothing
// was decided and the work must run again.
func (p Processor) Process(ctx context.Context, fileID string) error {
	if p.Objects == nil {
		return ErrUnavailable
	}
	file, err := p.Store.FileByID(ctx, fileID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch file.State {
	case domain.Uploaded:
	case domain.Reserved:
		return nil
	default:
		p.dropParts(ctx, file)
		return nil
	}
	raw, complete, err := p.assemble(ctx, file)
	if err != nil {
		return err
	}
	var output []byte
	var done Processed
	if complete {
		output, done, complete = rewrite(file.Kind, raw)
	}
	if !complete {
		if err := p.Store.Refuse(ctx, file.ID); err != nil {
			return err
		}
		p.dropParts(ctx, file)
		return nil
	}
	contentType, extension := ContentType(file.Kind), ".jpg"
	if file.Kind == domain.Recording {
		extension = ".mp4"
	}
	name := make([]byte, 16)
	if _, err := rand.Read(name); err != nil {
		return fmt.Errorf("helpdesk: object name: %w", err)
	}
	done.Key = evidencestorage.HelpdeskPrefix + hex.EncodeToString(name) + extension
	done.Bytes = int64(len(output))
	// The key is queued before the object exists, so that a job that dies
	// between the two leaves nothing behind.
	if err := p.Store.QueuePurge(ctx, done.Key, p.now().Add(orphanAfter)); err != nil {
		return err
	}
	if err := p.Objects.Put(ctx, done.Key, contentType, output); err != nil {
		return fmt.Errorf("helpdesk: store processed file: %w", err)
	}
	kept, err := p.Store.FinishReady(ctx, file.ID, done)
	if err != nil {
		return err
	}
	if !kept {
		// The queued key removes it if this fails.
		_ = p.Objects.Delete(ctx, done.Key)
	}
	p.dropParts(ctx, file)
	return nil
}

// assemble joins the parts. It reports false when they are not the declared
// bytes, which no retry can change.
func (p Processor) assemble(ctx context.Context, file StoredFile) ([]byte, bool, error) {
	raw := make([]byte, 0, file.Declared)
	for index := range domain.PartCount(file.Declared) {
		length, _ := domain.PartLength(file.Declared, index)
		part, err := p.Objects.Part(ctx, file.ID, index, length)
		if errors.Is(err, ErrNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("helpdesk: read part: %w", err)
		}
		if int64(len(part)) != length {
			return nil, false, nil
		}
		raw = append(raw, part...)
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]) == file.SHA256, nil
}

// ContentType is the only media type a processed file is stored and served as.
func ContentType(kind domain.Kind) string {
	if kind == domain.Recording {
		return "video/mp4"
	}
	return "image/jpeg"
}

// rewrite applies the rule of the kind to hostile bytes. A parser that panics
// refuses the file like any other malformed input.
func rewrite(kind domain.Kind, raw []byte) (output []byte, done Processed, ok bool) {
	defer func() {
		if recover() != nil {
			output, done, ok = nil, Processed{}, false
		}
	}()
	switch kind {
	case domain.Picture:
		dims, err := evidencemedia.Inspect(raw)
		if err != nil {
			return nil, Processed{}, false
		}
		// The limits count a picture that is being processed as the largest one
		// a person may send, so the rewritten one stays within that.
		encoded, err := evidencemedia.SanitizeWithin(raw, domain.MaxPictureBytes)
		if err != nil {
			return nil, Processed{}, false
		}
		return encoded, Processed{Width: dims.Width, Height: dims.Height}, true
	case domain.Recording:
		recording, err := media.SanitizeRecording(raw)
		if err != nil {
			return nil, Processed{}, false
		}
		return raw, Processed{Width: recording.Width, Height: recording.Height, DurationMillis: recording.DurationMillis}, true
	}
	return nil, Processed{}, false
}

func (p Processor) dropParts(ctx context.Context, file StoredFile) {
	for index := range domain.PartCount(file.Declared) {
		// The storage expires leftover parts after a day.
		if p.Objects.DeletePart(ctx, file.ID, index) != nil {
			return
		}
	}
}
