package storage

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
)

func serviceOf(b *storagetest.Bucket) Service {
	return Service{Endpoint: b.URL, Bucket: storagetest.Name, Region: storagetest.Region,
		Credentials: Credentials{AccessKeyID: storagetest.AccessKey, SecretAccessKey: storagetest.SecretKey}}
}

func quickRetries(t *testing.T) {
	t.Helper()
	before := retryWaits
	retryWaits = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { retryWaits = before })
}

// filled starts a storage with one file under every prefix and more photos
// than one page or one round of the copy holds.
func filled(t *testing.T) *storagetest.Bucket {
	t.Helper()
	bucket := (&storagetest.Bucket{PageSize: 7}).Start(t)
	for _, prefix := range productPrefixes {
		bucket.StoreFile(prefix+"synthetic file", storagetest.File{Body: "content of " + prefix, Type: "application/pdf"})
	}
	for i := range 20 {
		bucket.Store(fmt.Sprintf("%sphoto-%02d.jpg", DriverPhotoPrefix, i), fmt.Sprintf("photo %d", i))
	}
	return bucket
}

func readOnly(t *testing.T, side string, b *storagetest.Bucket) {
	t.Helper()
	if puts, deletions := b.Requests(http.MethodPut), b.Requests(http.MethodDelete); puts+deletions != 0 {
		t.Errorf("the %s received %d writes and %d deletions", side, puts, deletions)
	}
}

func TestCopyMovesEveryFileAndCanBeRepeated(t *testing.T) {
	source, target := filled(t), (&storagetest.Bucket{PageSize: 5}).Start(t)
	ctx, from, to := context.Background(), serviceOf(source), serviceOf(target)

	// A dry run says what is missing and writes nowhere.
	report, err := Copy(ctx, from, to, true, nil)
	if total := report.Total(); err != nil || total != (CopyTally{Missing: 28}) || total.Complete() || len(target.Files()) != 0 {
		t.Fatalf("dry run: %+v, %v", total, err)
	}
	report, err = Copy(ctx, from, to, false, nil)
	total := report.Total()
	if err != nil || total.Copied != 28 || !total.Complete() || total.Bytes == 0 || !maps.Equal(source.Files(), target.Files()) {
		t.Fatalf("first copy: %+v, %v", total, err)
	}
	if line := report[DriverPhotoPrefix]; line.Copied != 21 || line.Bytes == 0 || report[HelpdeskPrefix].Copied != 1 || report[HelpdeskPartPrefix].Copied != 1 {
		t.Errorf("lines: %+v", report)
	}
	writes := target.Requests(http.MethodPut)
	report, err = Copy(ctx, from, to, false, nil)
	if again := report.Total(); err != nil || again.Equal != 28 || again.Copied != 0 || !again.Complete() || again.Bytes != total.Bytes || target.Requests(http.MethodPut) != writes {
		t.Errorf("second copy: %+v, %v", again, err)
	}
	readOnly(t, "source", source)

	// The way back is the same command in the other direction.
	old := (&storagetest.Bucket{}).Start(t)
	if report, err = Copy(ctx, to, serviceOf(old), false, nil); err != nil || report.Total().Copied != 28 || !maps.Equal(source.Files(), old.Files()) {
		t.Errorf("way back: %+v, %v", report.Total(), err)
	}
	if target.Requests(http.MethodDelete) != 0 || old.Requests(http.MethodDelete) != 0 {
		t.Error("a copy deleted a file")
	}
}

func TestCopyReportsWhatDiffersAndChangesNothingOfIt(t *testing.T) {
	source, target := filled(t), (&storagetest.Bucket{}).Start(t)
	ctx, from, to := context.Background(), serviceOf(source), serviceOf(target)
	target.Store("driver-photos/photo-03.jpg", "another photo")
	target.Store("driver-photos/removed-by-its-owner.jpg", "still here")
	target.Store("helpdesk/removed", "still here")
	var mu sync.Mutex
	var noted []string
	report, err := Copy(ctx, from, to, false, func(state, key string) { mu.Lock(); defer mu.Unlock(); noted = append(noted, state+" "+key) })
	if err != nil {
		t.Fatal(err)
	}
	if photos := report[DriverPhotoPrefix]; photos.Different != 1 || photos.Extra != 1 || photos.Copied != 20 || report[HelpdeskPrefix].Extra != 1 || report.Total().Complete() {
		t.Errorf("report: %+v", report)
	}
	want := []string{"different driver-photos/photo-03.jpg", "extra driver-photos/removed-by-its-owner.jpg", "extra helpdesk/removed"}
	if !slices.Equal(noted, want) {
		t.Errorf("noted %q", noted)
	}
	files := target.Files()
	if files["driver-photos/photo-03.jpg"].Body != "another photo" || files["helpdesk/removed"].Body != "still here" || target.Requests(http.MethodDelete) != 0 {
		t.Error("the copy replaced or deleted a file of the target")
	}
	readOnly(t, "source", source)
}

// What the last listing of both sides says counts, not what the copy began with.
func TestCopyNoticesASourceThatChangesMeanwhile(t *testing.T) {
	source, target := filled(t), (&storagetest.Bucket{}).Start(t)
	var reads atomic.Int32
	source.Before(func(r *http.Request) int {
		if strings.Contains(r.URL.Path, "/driver-photos/") && reads.Add(1) == 1 {
			source.Remove("driver-photos/photo-19.jpg") // listed, gone before it is read
			source.Remove("driver-photos/photo-00.jpg") // it is gone on both sides or only here
			source.Store("driver-photos/photo-new.jpg", "written during the copy")
			source.Store("helpdesk/synthetic file", "replaced during the copy")
		}
		return 0
	})
	target.Store("driver-photos/photo-19.jpg", "photo 19")
	report, err := Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if photos := report[DriverPhotoPrefix]; photos.Missing != 1 || photos.Extra < 1 || report[HelpdeskPrefix].Different != 1 {
		t.Errorf("report: %+v", report)
	}
	source.Before(nil)
	target.Remove("driver-photos/photo-19.jpg")
	target.Remove("driver-photos/photo-00.jpg")
	target.Remove("helpdesk/synthetic file")
	if report, err = Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil); err != nil || !report.Total().Complete() {
		t.Errorf("after the writes stopped: %+v, %v", report.Total(), err)
	}
}

func TestCopyWaitsForAServiceThatFailsForAMoment(t *testing.T) {
	quickRetries(t)
	source, target := filled(t), (&storagetest.Bucket{}).Start(t)
	// Every request fails twice: the first ones of a new pod are refused, a busy
	// service asks for patience and a connection breaks.
	fail := func(first, second int) func(*http.Request) int {
		var mu sync.Mutex
		seen := map[string]int{}
		return func(r *http.Request) int {
			mu.Lock()
			defer mu.Unlock()
			request := r.Method + r.URL.Path + r.URL.Query().Get("continuation-token")
			seen[request]++
			return []int{first, second, 0}[min(seen[request], 3)-1]
		}
	}
	source.Before(fail(-1, http.StatusInternalServerError))
	target.Before(fail(http.StatusServiceUnavailable, http.StatusTooManyRequests))
	report, err := Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil)
	if err != nil || !report.Total().Complete() || !maps.Equal(source.Files(), target.Files()) {
		t.Fatalf("%+v, %v", report.Total(), err)
	}
}

// AWS answers 409 to a conditional write that met another request for the same
// name, for example the first attempt that it is still working on, and asks to
// repeat it.
func TestCopyRepeatsAWriteThatMetAnother(t *testing.T) {
	quickRetries(t)
	source, target := filled(t), (&storagetest.Bucket{}).Start(t)
	var met atomic.Bool
	target.Before(func(r *http.Request) int {
		if r.Method == http.MethodPut && met.CompareAndSwap(false, true) {
			return http.StatusConflict
		}
		return 0
	})
	report, err := Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil)
	if err != nil || !report.Total().Complete() || !maps.Equal(source.Files(), target.Files()) {
		t.Fatalf("%+v, %v", report.Total(), err)
	}
}

func TestCopyStopsAndContinuesLater(t *testing.T) {
	quickRetries(t)
	source, target := filled(t), (&storagetest.Bucket{}).Start(t)
	from, to := serviceOf(source), serviceOf(target)
	var writes atomic.Int32
	// The service ends for good after some files.
	target.Before(func(r *http.Request) int {
		if r.Method == http.MethodPut && writes.Add(1) > 10 {
			return http.StatusServiceUnavailable
		}
		return 0
	})
	report, err := Copy(context.Background(), from, to, false, nil)
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusServiceUnavailable || report.Total().Complete() && report.Total().Copied == 28 {
		t.Fatalf("a dead service: %+v, %v", report.Total(), err)
	}
	if asked := writes.Load(); asked > 10+copyLanes*6 {
		t.Errorf("%d writes were sent to a dead service", asked)
	}
	// The operator, or the deadline of the Job, ends it.
	writes.Store(0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	target.Before(func(r *http.Request) int {
		if r.Method == http.MethodPut && writes.Add(1) == 5 {
			cancel()
		}
		return 0
	})
	if _, err = Copy(ctx, from, to, false, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("an interrupted copy: %v", err)
	}
	target.Before(nil)
	if done := len(target.Files()); done < 10 || done == 28 {
		t.Fatalf("%d files were copied before the interruption", done)
	}
	report, err = Copy(context.Background(), from, to, false, nil)
	if total := report.Total(); err != nil || !total.Complete() || total.Equal < 10 || total.Copied == 0 || !maps.Equal(source.Files(), target.Files()) {
		t.Fatalf("continued: %+v, %v", total, err)
	}
	readOnly(t, "source", source)
}

func TestCopyInterruptedDuringAListingSaysSo(t *testing.T) {
	quickRetries(t)
	for _, side := range []string{"source", "target"} {
		t.Run(side, func(t *testing.T) {
			source, target := filled(t), (&storagetest.Bucket{}).Start(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			map[string]*storagetest.Bucket{"source": source, "target": target}[side].Before(func(*http.Request) int {
				cancel()
				return 0
			})
			// "Transport unavailable" would send the operator to look at a healthy service.
			if _, err := Copy(ctx, serviceOf(source), serviceOf(target), false, nil); !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted during the listing of the %s: %v", side, err)
			}
		})
	}
}

func TestCopyStopsAtOnceWhenWaitingDoesNotHelp(t *testing.T) {
	retryWaits = []time.Duration{time.Hour}
	t.Cleanup(func() { retryWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} })
	for name, tc := range map[string]struct {
		source, target func(*storagetest.Bucket)
		status         int
	}{
		"a key that may not write": {target: func(b *storagetest.Bucket) {
			b.Before(func(r *http.Request) int {
				if r.Method == http.MethodPut {
					return http.StatusForbidden
				}
				return 0
			})
		}, status: http.StatusForbidden},
		"a key that may not list":                             {target: func(b *storagetest.Bucket) { b.HidesAbsence = true }, status: http.StatusForbidden},
		"a service without conditional writes":                {target: func(b *storagetest.Bucket) { b.Condition = http.StatusNotImplemented }, status: http.StatusNotImplemented},
		"a file that the product does not know at the source": {source: func(b *storagetest.Bucket) { b.Store("backup/database", "x") }},
		"a file that the product does not know at the target": {target: func(b *storagetest.Bucket) { b.Store("backup/database", "x") }},
		"a file larger than any of the product":               {source: func(b *storagetest.Bucket) { b.Store("driver-photos/large", strings.Repeat("x", MaxFileBytes+1)) }},
	} {
		t.Run(name, func(t *testing.T) {
			source, target := filled(t), (&storagetest.Bucket{}).Start(t)
			if tc.source != nil {
				tc.source(source)
			}
			if tc.target != nil {
				tc.target(target)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, err := Copy(ctx, serviceOf(source), serviceOf(target), false, nil)
			if ctx.Err() != nil {
				t.Fatal("it waited")
			}
			var status *StatusError
			if err == nil || tc.status != 0 && (!errors.As(err, &status) || status.Status != tc.status) {
				t.Fatal(err)
			}
			if strings.Contains(err.Error(), "synthetic file") || strings.Contains(err.Error(), "database") || strings.Contains(err.Error(), "Signature") {
				t.Errorf("the error names a file or an address: %v", err)
			}
			readOnly(t, "source", source)
		})
	}
	source := filled(t)
	if _, err := Copy(context.Background(), serviceOf(source), serviceOf(source), false, nil); err == nil || source.Requests(http.MethodGet) != 0 {
		t.Error("a storage was copied onto itself")
	}
}

func TestCopyReadsBackWhatTheServiceStored(t *testing.T) {
	source, target := filled(t), (&storagetest.Bucket{Alters: true}).Start(t)
	report, err := Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil)
	if total := report.Total(); err != nil || total.Different != 28 || total.Copied != 0 {
		t.Fatalf("a service that changes the bytes: %+v, %v", total, err)
	}
	// It overwrites instead of refusing: the first content must survive the copy.
	source, target = filled(t), (&storagetest.Bucket{}).Start(t)
	target.Store("driver-photos/photo-03.jpg", "another photo")
	if _, err = Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil); err != nil || target.Requests(http.MethodPut) != 27 {
		t.Errorf("%d writes, %v", target.Requests(http.MethodPut), err)
	}
}

func TestCopyMovesAFewFilesAtATime(t *testing.T) {
	source, target := filled(t), (&storagetest.Bucket{}).Start(t)
	var now, most atomic.Int32
	target.Before(func(r *http.Request) int {
		if r.Method == http.MethodPut {
			n := now.Add(1)
			defer now.Add(-1)
			for {
				seen := most.Load()
				if n <= seen || most.CompareAndSwap(seen, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		return 0
	})
	if _, err := Copy(context.Background(), serviceOf(source), serviceOf(target), false, nil); err != nil || most.Load() > 8 || most.Load() < 2 {
		t.Errorf("%d at a time, %v", most.Load(), err)
	}
}
