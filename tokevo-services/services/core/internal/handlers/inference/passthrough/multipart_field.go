package passthrough

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"strings"
)

func RewriteMultipartField(raw []byte, boundary, name, value string) ([]byte, error) {
	if strings.TrimSpace(boundary) == "" {
		return nil, errors.New("multipart body has no Content-Type boundary")
	}
	delimiter := []byte("--" + boundary)
	fieldStart, fieldEnd := -1, -1
	pos := 0
	for {
		i := bytes.Index(raw[pos:], delimiter)
		if i < 0 {
			break
		}
		start := pos + i + len(delimiter)
		if bytes.HasPrefix(raw[start:], []byte("--")) {
			break
		}
		eol := bytes.IndexByte(raw[start:], '\n')
		if eol < 0 {
			return nil, errors.New("multipart body is truncated after a delimiter")
		}
		headerStart := start + eol + 1
		headerEnd, sep := indexHeaderEnd(raw[headerStart:])
		if headerEnd < 0 {
			return nil, errors.New("multipart part has no header terminator")
		}
		headers := raw[headerStart : headerStart+headerEnd]
		bodyStart := headerStart + headerEnd + sep
		next := indexNextDelimiter(raw[bodyStart:], delimiter)
		if next < 0 {
			return nil, errors.New("multipart part is not closed by a delimiter")
		}
		bodyEnd := bodyStart + next
		if isFieldPart(headers, name) {
			if fieldStart >= 0 {
				return nil, fmt.Errorf("multipart body has more than one %s field", name)
			}
			fieldStart, fieldEnd = bodyStart, bodyEnd
		}
		pos = bodyEnd
	}
	if fieldStart < 0 {
		return nil, fmt.Errorf("multipart body has no %s field", name)
	}
	if bytes.Equal(raw[fieldStart:fieldEnd], []byte(value)) {
		return raw, nil
	}
	out := make([]byte, 0, len(raw)-(fieldEnd-fieldStart)+len(value))
	out = append(out, raw[:fieldStart]...)
	out = append(out, value...)
	out = append(out, raw[fieldEnd:]...)
	return out, nil
}

func indexHeaderEnd(b []byte) (int, int) {
	if i := bytes.Index(b, []byte("\r\n\r\n")); i >= 0 {
		return i, 4
	}
	if i := bytes.Index(b, []byte("\n\n")); i >= 0 {
		return i, 2
	}
	return -1, 0
}

func indexNextDelimiter(b, delimiter []byte) int {
	crlf := bytes.Index(b, append([]byte("\r\n"), delimiter...))
	lf := bytes.Index(b, append([]byte("\n"), delimiter...))
	switch {
	case crlf >= 0 && (lf < 0 || crlf <= lf):
		return crlf
	case lf >= 0:
		return lf
	default:
		return -1
	}
}

func isFieldPart(headers []byte, name string) bool {
	for _, line := range strings.Split(string(headers), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "Content-Disposition") {
			continue
		}
		_, params, err := mime.ParseMediaType(strings.TrimSpace(value))
		if err == nil && params["name"] == name {
			return true
		}
	}
	return false
}
