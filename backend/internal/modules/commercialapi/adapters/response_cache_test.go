package adapters

import (
	"bytes"
	"io"
	"sync"
	"testing"
	"time"
)

func TestResponseCacheReadOwnership(t *testing.T) {
	c := NewResponseCache(1, 1024, time.Minute, nil)
	original := []byte("original")
	tag := c.Put("key", original)
	original[0] = 'X'
	mutable, got, ok := c.Get("key")
	if !ok || got != tag || string(mutable) != "original" {
		t.Fatal("cached input changed")
	}
	mutable[0] = 'Y'
	read, got, ok := c.Open("key")
	if !ok || got != tag {
		t.Fatal("missing read")
	}
	first, err := read.ReadByte()
	if err != nil || first != 'o' {
		t.Fatal("copy changed stored data")
	}
	other, _, _ := c.Open("key")
	c.Put("key", []byte("replacement"))
	c.Put("different", []byte("evict"))
	c.Clear()
	if _, _, ok := c.Open("key"); ok {
		t.Fatal("cleared item still cached")
	}
	var dst bytes.Buffer
	if _, err := read.WriteTo(&dst); err != nil || dst.String() != "riginal" {
		t.Fatal("in-flight read changed")
	}
	dst.Reset()
	if _, err := other.WriteTo(&dst); err != nil || dst.String() != "original" {
		t.Fatal("read cursors are not independent")
	}
}

func TestResponseCacheOpenDuringReplacement(t *testing.T) {
	c := NewResponseCache(2, 1<<20, time.Minute, nil)
	bodies := [][]byte{bytes.Repeat([]byte("a"), 4096), bytes.Repeat([]byte("b"), 8192)}
	tags := []string{c.Put("key", bodies[0]), c.Put("key", bodies[1])}
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			var dst bytes.Buffer
			for range 256 {
				body, tag, ok := c.Open("key")
				if !ok {
					continue
				}
				dst.Reset()
				if _, err := body.WriteTo(&dst); err != nil {
					t.Error(err)
					return
				}
				if !(tag == tags[0] && bytes.Equal(dst.Bytes(), bodies[0]) || tag == tags[1] && bytes.Equal(dst.Bytes(), bodies[1])) {
					t.Error("mismatched body and ETag")
					return
				}
			}
		})
	}
	for i := range 256 {
		if i%7 == 0 {
			c.Clear()
		}
		c.Put("key", bodies[i%2])
	}
	group.Wait()
}

func TestResponseCacheOpenDoesNotAllocate(t *testing.T) {
	c := NewResponseCache(2, 1<<20, time.Minute, nil)
	c.Put("key", make([]byte, 64<<10))
	allocations := testing.AllocsPerRun(100, func() {
		body, _, ok := c.Open("key")
		if !ok {
			panic("missing hit")
		}
		if n, err := body.WriteTo(io.Discard); err != nil || n != 64<<10 {
			panic("short write")
		}
	})
	if allocations != 0 {
		t.Fatalf("allocations per hit: %v", allocations)
	}
}
