package media

import "encoding/binary"

// Descriptor tags of an esds box (ISO 14496-1).
const (
	esTag            = 3
	decoderTag       = 4
	specificTag      = 5
	decoderFixedSize = 13 // object type, stream type, buffer and bit rates
)

// aacTypes are the audio object types of ISO 14496-3 that are AAC.
var aacTypes = map[uint32]bool{1: true, 2: true, 3: true, 4: true, 6: true, 17: true, 19: true, 20: true, 23: true, 39: true}

// readDescriptor reads the header of the descriptor that p starts with and returns
// what follows the header, with the length of the content. The length takes
// one to four bytes of seven bits and stays inside p.
func readDescriptor(p []byte, tag byte) (after []byte, length int, ok bool) {
	if len(p) < 2 || p[0] != tag {
		return nil, 0, false
	}
	for i := 1; i <= 4 && i < len(p); i++ {
		length = length<<7 | int(p[i]&0x7f)
		if p[i] < 0x80 {
			after = p[i+1:]
			return after, length, length <= len(after)
		}
	}
	return nil, 0, false
}

// describesAAC reads the payload of an esds box: version and flags, then an ES
// descriptor that holds the decoder configuration. Anything missing, short or
// unusual is not AAC.
//
// Players read each descriptor where the fields before it end, whatever length
// its parent declares, so it is read the same way here.
func describesAAC(p []byte) bool {
	if len(p) < 4 || binary.BigEndian.Uint32(p) != 0 {
		return false
	}
	// The stream number and the flags. The flags announce a dependency, an
	// address or a clock; no recorder writes any of them.
	es, length, ok := readDescriptor(p[4:], esTag)
	if !ok || length < 3 || es[2]&0xe0 != 0 {
		return false
	}
	config, length, ok := readDescriptor(es[3:], decoderTag)
	if !ok || length < decoderFixedSize {
		return false
	}
	object := config[0]
	mpeg2 := object >= 0x66 && object <= 0x68
	if object != 0x40 && !mpeg2 {
		return false
	}
	next := config[decoderFixedSize:]
	// MPEG-2 AAC is named by its object type alone.
	if mpeg2 && (len(next) == 0 || next[0] != specificTag) {
		return true
	}
	specific, length, ok := readDescriptor(next, specificTag)
	return ok && aacConfig(specific[:length])
}

// aacConfig reads the start of an AudioSpecificConfig, which may name another
// audio than the object type does, such as layer 3.
func aacConfig(p []byte) bool {
	r := &bitReader{p: p}
	kind := r.objectType()
	r.frequency()
	r.read(4) // channels
	// HE-AAC names the type that it extends after a second frequency.
	if kind == 5 || kind == 29 {
		r.frequency()
		kind = r.objectType()
	}
	return !r.short && aacTypes[kind]
}

// bitReader reads single bits. Reading past the end marks it short.
type bitReader struct {
	p     []byte
	at    int
	short bool
}

func (r *bitReader) read(n int) (value uint32) {
	for range n {
		if r.at >= 8*len(r.p) {
			r.short = true
			return 0
		}
		value = value<<1 | uint32(r.p[r.at/8]>>(7-r.at%8)&1)
		r.at++
	}
	return value
}

func (r *bitReader) objectType() uint32 {
	if kind := r.read(5); kind != 31 {
		return kind
	}
	return 32 + r.read(6)
}

func (r *bitReader) frequency() {
	if r.read(4) == 15 {
		r.read(24)
	}
}
