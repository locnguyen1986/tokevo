package sessionrouting

import (
	"container/list"
	"crypto/sha256"
	"sync"
	"time"
)

const (
	RepeatWindow   = 60 * time.Second
	RepeatCapacity = 10_000
)

func RepeatKey(session Key, promptID []byte) Key {
	h := sha256.New()
	h.Write(session[:])
	h.Write(promptID)
	var out Key
	copy(out[:], h.Sum(nil))
	return out
}

type RepeatDetector struct {
	mu       sync.Mutex
	window   time.Duration
	capacity int
	entries  map[Key]*list.Element
	order    *list.List
	now      func() time.Time
}

type repeatEntry struct {
	key  Key
	seen time.Time
}

func NewRepeatDetector(capacity int, window time.Duration) *RepeatDetector {
	if capacity <= 0 {
		capacity = RepeatCapacity
	}
	if window <= 0 {
		window = RepeatWindow
	}
	return &RepeatDetector{
		window:   window,
		capacity: capacity,
		entries:  make(map[Key]*list.Element, 1024),
		order:    list.New(),
		now:      time.Now,
	}
}

func (d *RepeatDetector) Seen(k Key) bool {
	if d == nil || k.IsZero() {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	if el, ok := d.entries[k]; ok {
		e := el.Value.(*repeatEntry)
		repeat := now.Sub(e.seen) <= d.window
		e.seen = now
		d.order.MoveToFront(el)
		return repeat
	}
	for d.order.Len() >= d.capacity {
		oldest := d.order.Back()
		d.order.Remove(oldest)
		delete(d.entries, oldest.Value.(*repeatEntry).key)
	}
	d.entries[k] = d.order.PushFront(&repeatEntry{key: k, seen: now})
	return false
}

func PromptDigest(raw []byte) ([]byte, bool) {
	var turns []byte
	var isInput bool
	ok := members(raw, func(key, val []byte) bool {
		switch string(key) {
		case `"messages"`:
			turns, isInput = val, false
		case `"input"`:
			turns, isInput = val, true
		}
		return true
	})
	if !ok || len(turns) == 0 {
		return nil, false
	}
	if isInput && turns[0] == '"' {
		sum := sha256.Sum256(turns)
		return sum[:], true
	}
	if turns[0] != '[' {
		return nil, false
	}
	var last []byte
	if !elements(turns, func(el []byte) bool {
		if len(el) > 0 && el[0] == '{' && roleIsUser(el) {
			last = el
		}
		return true
	}) || last == nil {
		return nil, false
	}
	sum := sha256.Sum256(last)
	return sum[:], true
}

func roleIsUser(obj []byte) bool {
	user := false
	members(obj, func(key, val []byte) bool {
		if string(key) == `"role"` {
			user = string(val) == `"user"`
		}
		return true
	})
	return user
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func skipSpace(b []byte, i int) int {
	for i < len(b) && isSpace(b[i]) {
		i++
	}
	return i
}

func skipString(b []byte, i int) int {
	for j := i + 1; j < len(b); j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return -1
}

func skipValue(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		return skipString(b, i)
	case '{', '[':
		depth := 0
		for j := i; j < len(b); j++ {
			switch b[j] {
			case '"':
				end := skipString(b, j)
				if end < 0 {
					return -1
				}
				j = end - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return -1
	default:
		j := i
		for j < len(b) && !isSpace(b[j]) && b[j] != ',' && b[j] != '}' && b[j] != ']' {
			j++
		}
		if j == i {
			return -1
		}
		return j
	}
}

func members(b []byte, fn func(key, val []byte) bool) bool {
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return false
	}
	i = skipSpace(b, i+1)
	if i < len(b) && b[i] == '}' {
		return true
	}
	for i < len(b) {
		if b[i] != '"' {
			return false
		}
		kEnd := skipString(b, i)
		if kEnd < 0 {
			return false
		}
		key := b[i:kEnd]
		i = skipSpace(b, kEnd)
		if i >= len(b) || b[i] != ':' {
			return false
		}
		i = skipSpace(b, i+1)
		vEnd := skipValue(b, i)
		if vEnd < 0 {
			return false
		}
		if !fn(key, b[i:vEnd]) {
			return true
		}
		i = skipSpace(b, vEnd)
		if i >= len(b) {
			return false
		}
		if b[i] == '}' {
			return true
		}
		if b[i] != ',' {
			return false
		}
		i = skipSpace(b, i+1)
	}
	return false
}

func elements(b []byte, fn func(val []byte) bool) bool {
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '[' {
		return false
	}
	i = skipSpace(b, i+1)
	if i < len(b) && b[i] == ']' {
		return true
	}
	for i < len(b) {
		end := skipValue(b, i)
		if end < 0 {
			return false
		}
		if !fn(b[i:end]) {
			return true
		}
		i = skipSpace(b, end)
		if i >= len(b) {
			return false
		}
		if b[i] == ']' {
			return true
		}
		if b[i] != ',' {
			return false
		}
		i = skipSpace(b, i+1)
	}
	return false
}
