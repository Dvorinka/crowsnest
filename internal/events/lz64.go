package events

import (
	"errors"
	"unicode/utf16"
)

// lz-string 1.4.x base64 alphabet: PostHog compresses browser payloads with
// LZString.compressToBase64 and sends compression=lz64.
const lz64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

var errLZ64 = errors.New("invalid lz64 payload")

type lz64Bits struct {
	values []int
	pos    int // next 6-bit value
	bit    int // next bit inside values[pos], 0 = MSB (bit 5)
}

func newLZ64Bits(input string) (*lz64Bits, error) {
	values := make([]int, len(input))
	for i := 0; i < len(input); i++ {
		idx := -1
		for j := 0; j < len(lz64Alphabet); j++ {
			if lz64Alphabet[j] == input[i] {
				idx = j
				break
			}
		}
		if idx < 0 {
			return nil, errLZ64
		}
		values[i] = idx
	}
	return &lz64Bits{values: values}, nil
}

func (r *lz64Bits) readBits(n int) (int, bool) {
	out := 0
	for i := 0; i < n; i++ {
		if r.pos >= len(r.values) {
			return 0, false
		}
		b := (r.values[r.pos] >> (5 - r.bit)) & 1
		out |= b << i
		r.bit++
		if r.bit == 6 {
			r.bit = 0
			r.pos++
		}
	}
	return out, true
}

// decompressLZ64 decodes an lz-string base64 compressed UTF-16 stream into
// UTF-8 bytes, refusing output over maxBytes.
func decompressLZ64(input string, maxBytes int) ([]byte, error) {
	if input == "" || maxBytes <= 0 {
		return nil, errLZ64
	}
	r, err := newLZ64Bits(input)
	if err != nil {
		return nil, err
	}
	dict := map[int][]uint16{}
	enlargeIn, dictSize, numBits := 4, 4, 3
	result := make([]uint16, 0, 64)
	readLiteral := func() ([]uint16, bool, error) {
		code, ok := r.readBits(2)
		if !ok {
			return nil, false, errLZ64
		}
		var v int
		switch code {
		case 0:
			v, ok = r.readBits(8)
		case 1:
			v, ok = r.readBits(16)
		case 2:
			return nil, true, nil
		default:
			return nil, false, errLZ64
		}
		if !ok {
			return nil, false, errLZ64
		}
		return []uint16{uint16(v)}, false, nil
	}
	appendResult := func(entry []uint16) error {
		if len(result)+len(entry) > maxBytes {
			return ErrTooLarge
		}
		result = append(result, entry...)
		return nil
	}
	w, end, err := readLiteral()
	if err != nil {
		return nil, err
	}
	if end {
		return []byte{}, nil
	}
	dict[3] = w
	if err := appendResult(w); err != nil {
		return nil, err
	}
	grow := func() error {
		if enlargeIn == 0 {
			enlargeIn = 1 << numBits
			numBits++
			if numBits > 24 {
				return errLZ64
			}
		}
		return nil
	}
	for {
		code, ok := r.readBits(numBits)
		if !ok {
			return nil, errLZ64
		}
		switch code {
		case 0, 1:
			bits := 8
			if code == 1 {
				bits = 16
			}
			v, ok := r.readBits(bits)
			if !ok {
				return nil, errLZ64
			}
			dict[dictSize] = []uint16{uint16(v)}
			code = dictSize
			dictSize++
			enlargeIn--
		case 2:
			raw := []byte(string(utf16.Decode(result)))
			if len(raw) > maxBytes {
				return nil, ErrTooLarge
			}
			return raw, nil
		}
		if err := grow(); err != nil {
			return nil, err
		}
		entry, exists := dict[code]
		if !exists {
			if code != dictSize {
				return nil, errLZ64
			}
			entry = append(append([]uint16{}, w...), w[0])
		}
		if err := appendResult(entry); err != nil {
			return nil, err
		}
		dict[dictSize] = append(append([]uint16{}, w...), entry[0])
		dictSize++
		enlargeIn--
		w = entry
		if err := grow(); err != nil {
			return nil, err
		}
	}
}
