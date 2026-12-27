package storage

import (
	"context"
	"encoding/xml"
	"errors"
	"strings"
)

const (
	// maxListPage bounds one page of a listing: a thousand keys at their
	// longest, with what the service says about each one.
	maxListPage = 4 << 20
	// maxListed bounds the memory of a whole listing.
	maxListed = 500_000
)

var errBadListing = errors.New("storage: the service sent a listing that makes no sense")

// Object is one file of a listing.
type Object struct {
	Key  string
	Size int64
	ETag string
}

type listPage struct {
	XMLName               xml.Name `xml:"ListBucketResult"`
	IsTruncated           bool
	NextContinuationToken string
	Contents              []Object
}

// List returns every file under a prefix, page by page (ListObjectsV2). An
// empty prefix lists the whole bucket.
func (s Service) List(ctx context.Context, prefix string) ([]Object, error) {
	var listed []Object
	parameters := map[string]string{"list-type": "2", "prefix": prefix}
	for {
		address, err := s.sign(httpMethodGet, "", "", parameters)
		if err != nil {
			return nil, err
		}
		var raw []byte
		err = patiently(ctx, func() (err error) { raw, err = Get(ctx, s.Client, address, maxListPage); return err })
		if err != nil {
			return nil, err
		}
		var page listPage
		if xml.Unmarshal(raw, &page) != nil {
			return nil, errBadListing
		}
		for _, object := range page.Contents {
			if !strings.HasPrefix(object.Key, prefix) {
				return nil, errBadListing
			}
		}
		if listed = append(listed, page.Contents...); len(listed) > maxListed {
			return nil, errors.New("storage: more files than one listing can hold")
		}
		if !page.IsTruncated {
			return listed, nil
		}
		next := page.NextContinuationToken
		if next == "" || next == parameters["continuation-token"] {
			return nil, errBadListing
		}
		parameters["continuation-token"] = next
	}
}
