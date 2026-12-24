package modelgate

import "bytes"

var modelKey = []byte("model")

func peekModel(raw []byte) (string, bool) {
	i := skipSpace(raw, 0)
	if i >= len(raw) || raw[i] != '{' {
		return "", false
	}
	var (
		model []byte
		found bool
	)
	for i++; ; {
		i = skipSpace(raw, i)
		if i >= len(raw) || raw[i] != '"' {
			return "", false
		}
		end, escaped := stringEnd(raw, i)
		if end < 0 || escaped {
			return "", false
		}
		key := raw[i+1 : end-1]
		i = skipSpace(raw, end)
		if i >= len(raw) || raw[i] != ':' {
			return "", false
		}
		i = skipSpace(raw, i+1)
		if i >= len(raw) {
			return "", false
		}
		if bytes.Equal(key, modelKey) {
			if raw[i] != '"' {
				return "", false
			}
			vend, vesc := stringEnd(raw, i)
			if vend < 0 || vesc {
				return "", false
			}
			model, found = raw[i+1:vend-1], true
			for _, b := range model {
				if b < 0x20 {
					return "", false
				}
			}
			i = vend
		} else {
			i = skipValue(raw, i)
			if i < 0 {
				return "", false
			}
		}
		i = skipSpace(raw, i)
		if i >= len(raw) {
			return "", false
		}
		if raw[i] == ',' {
			i++
			continue
		}
		if raw[i] != '}' {
			return "", false
		}
		i++
		break
	}
	if skipSpace(raw, i) != len(raw) || !found {
		return "", false
	}
	return string(model), true
}

func skipSpace(raw []byte, i int) int {
	for i < len(raw) {
		switch raw[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

func stringEnd(raw []byte, i int) (int, bool) {
	escaped := false
	j := i + 1
	for {
		k := bytes.IndexByte(raw[j:], '"')
		if k < 0 {
			return -1, escaped
		}
		q := j + k
		n := 0
		for p := q - 1; p > i && raw[p] == '\\'; p-- {
			n++
		}
		if !escaped && bytes.IndexByte(raw[j:q], '\\') >= 0 {
			escaped = true
		}
		if n%2 == 0 {
			return q + 1, escaped
		}
		j = q + 1
	}
}

func skipValue(raw []byte, i int) int {
	switch raw[i] {
	case '"':
		end, _ := stringEnd(raw, i)
		return end
	case '{', '[':
		depth := 0
		for i < len(raw) {
			switch raw[i] {
			case '"':
				end, _ := stringEnd(raw, i)
				if end < 0 {
					return -1
				}
				i = end
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return -1
	default:
		for i < len(raw) {
			switch raw[i] {
			case ',', '}', ']', ' ', '\t', '\n', '\r':
				return i
			}
			i++
		}
		return i
	}
}
