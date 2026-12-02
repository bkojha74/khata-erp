package ulid

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var (
	mu       sync.Mutex
	lastTime uint64
	lastRand [10]byte
)

// New generates a lexicographically sortable, globally unique 26-character ULID.
// Safe for concurrent use; preserves monotonicity within the same millisecond.
func New() string {
	return NewAt(time.Now().UTC())
}

// NewAt generates a ULID anchored at the supplied UTC timestamp.
func NewAt(t time.Time) string {
	ms := uint64(t.UnixMilli())

	mu.Lock()
	defer mu.Unlock()

	if ms == lastTime {
		incrementRand(&lastRand)
	} else {
		lastTime = ms
		if _, err := rand.Read(lastRand[:]); err != nil {
			// Fallback deterministic increment if OS entropy fails unexpectedly.
			binary.BigEndian.PutUint64(lastRand[:8], ms)
		}
	}

	var out [26]byte
	// Encode 48-bit timestamp into first 10 Crockford Base32 chars.
	out[0] = crockford[(ms>>45)&0x1F]
	out[1] = crockford[(ms>>40)&0x1F]
	out[2] = crockford[(ms>>35)&0x1F]
	out[3] = crockford[(ms>>30)&0x1F]
	out[4] = crockford[(ms>>25)&0x1F]
	out[5] = crockford[(ms>>20)&0x1F]
	out[6] = crockford[(ms>>15)&0x1F]
	out[7] = crockford[(ms>>10)&0x1F]
	out[8] = crockford[(ms>>5)&0x1F]
	out[9] = crockford[ms&0x1F]

	// Encode 80-bit randomness into remaining 16 chars.
	r := lastRand
	out[10] = crockford[(r[0]&0xF8)>>3]
	out[11] = crockford[((r[0]&0x07)<<2)|((r[1]&0xC0)>>6)]
	out[12] = crockford[(r[1]&0x3E)>>1]
	out[13] = crockford[((r[1]&0x01)<<4)|((r[2]&0xF0)>>4)]
	out[14] = crockford[((r[2]&0x0F)<<1)|((r[3]&0x80)>>7)]
	out[15] = crockford[(r[3]&0x7C)>>2]
	out[16] = crockford[((r[3]&0x03)<<3)|((r[4]&0xE0)>>5)]
	out[17] = crockford[r[4]&0x1F]
	out[18] = crockford[(r[5]&0xF8)>>3]
	out[19] = crockford[((r[5]&0x07)<<2)|((r[6]&0xC0)>>6)]
	out[20] = crockford[(r[6]&0x3E)>>1]
	out[21] = crockford[((r[6]&0x01)<<4)|((r[7]&0xF0)>>4)]
	out[22] = crockford[((r[7]&0x0F)<<1)|((r[8]&0x80)>>7)]
	out[23] = crockford[(r[8]&0x7C)>>2]
	out[24] = crockford[((r[8]&0x03)<<3)|((r[9]&0xE0)>>5)]
	out[25] = crockford[r[9]&0x1F]

	return string(out[:])
}

// Validate checks whether s is a syntactically valid 26-char Crockford Base32 ULID.
func Validate(s string) error {
	if len(s) != 26 {
		return fmt.Errorf("invalid ULID length: got %d, want 26", len(s))
	}
	if s[0] > '7' {
		return fmt.Errorf("invalid ULID timestamp overflow char: %c", s[0])
	}
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(crockford, rune(s[i])) {
			return fmt.Errorf("invalid ULID character %q at index %d", s[i], i)
		}
	}
	return nil
}

func incrementRand(r *[10]byte) {
	for i := len(r) - 1; i >= 0; i-- {
		r[i]++
		if r[i] != 0 {
			return
		}
	}
}
