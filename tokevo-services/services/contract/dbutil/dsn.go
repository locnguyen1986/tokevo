package dbutil

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var PgIdentRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var urlSchemes = []string{"postgres://", "postgresql://"}

const MaxIdentifierBytes = 63

func WithSearchPath(dsn, schema string) (string, error) {
	if strings.TrimSpace(dsn) == "" {
		return "", errors.New("dbutil: a DSN is required to bind a search_path")
	}
	if !PgIdentRE.MatchString(schema) {
		return "", fmt.Errorf(
			"dbutil: %q is not a Postgres identifier and cannot be a search_path schema", schema)
	}
	if len(schema) > MaxIdentifierBytes {
		return "", fmt.Errorf(
			"dbutil: schema %q is %d bytes; PostgreSQL truncates identifiers at %d and would "+
				"bind a different schema than the one configured", schema, len(schema), MaxIdentifierBytes)
	}
	option := `-c search_path="` + schema + `",public`

	switch {
	case hasURLScheme(dsn):
		return urlWithOptions(dsn, option)
	case hasAnyScheme(dsn):
		return "", fmt.Errorf(
			"dbutil: %s is not a Postgres DSN scheme; use postgres:// or postgresql://, "+
				"or the keyword form", schemeOf(dsn))
	default:
		return keywordWithOptions(dsn, option)
	}
}

func urlWithOptions(dsn, option string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) {
			return "", fmt.Errorf("dbutil: the Postgres URL DSN could not be parsed: %v", uerr.Err) //nolint:errorlint // the URL wrapper is deliberately not wrapped: it embeds the DSN password
		}
		return "", errors.New("dbutil: the Postgres URL DSN could not be parsed")
	}
	if u.Scheme == "" {
		return "", errors.New("dbutil: the Postgres URL DSN has no scheme")
	}

	segments := make([]string, 0, 8)
	replaced := false
	for _, seg := range strings.Split(u.RawQuery, "&") {
		if seg == "" {
			continue
		}
		rawKey, rawVal, hasVal := strings.Cut(seg, "=")
		key, kerr := url.QueryUnescape(rawKey)
		if kerr != nil {
			return "", fmt.Errorf("dbutil: the DSN carries an undecodable query parameter name: %w", kerr)
		}
		if key != "options" {
			segments = append(segments, seg)
			continue
		}
		existing := ""
		if hasVal {
			decoded, verr := url.QueryUnescape(rawVal)
			if verr != nil {
				return "", fmt.Errorf("dbutil: the DSN's options parameter is not decodable: %w", verr)
			}
			existing = decoded
		}
		segments = append(segments, "options="+escapeOption(mergeOptions(existing, option)))
		replaced = true
	}
	if !replaced {
		segments = append(segments, "options="+escapeOption(option))
	}
	u.RawQuery = strings.Join(segments, "&")
	return u.String(), nil
}

func escapeOption(v string) string {
	return strings.ReplaceAll(url.QueryEscape(v), "+", "%20")
}

type keywordPair struct {
	key   string
	value string
	raw   string
}

func keywordWithOptions(dsn, option string) (string, error) {
	pairs, err := parseKeywordDSN(dsn)
	if err != nil {
		return "", err
	}
	if len(pairs) == 0 {
		return "", errors.New("dbutil: the DSN is neither a Postgres URL nor a keyword connection string")
	}
	target := -1
	for i, p := range pairs {
		if p.key == "options" {
			target = i
		}
	}
	out := make([]string, 0, len(pairs)+1)
	for i, p := range pairs {
		if i == target {
			out = append(out, "options="+quoteKeywordValue(mergeOptions(p.value, option)))
			continue
		}
		out = append(out, p.raw)
	}
	if target < 0 {
		out = append(out, "options="+quoteKeywordValue(option))
	}
	return strings.Join(out, " "), nil
}

func parseKeywordDSN(dsn string) ([]keywordPair, error) {
	var (
		pairs []keywordPair
		i     int
		n     = len(dsn)
	)
	for {
		for i < n && isSpace(dsn[i]) {
			i++
		}
		if i >= n {
			return pairs, nil
		}
		start := i
		for i < n && !isSpace(dsn[i]) && dsn[i] != '=' {
			i++
		}
		key := dsn[start:i]
		if key == "" {
			return nil, fmt.Errorf("dbutil: the keyword-form DSN has an empty keyword at offset %d", start)
		}
		for i < n && isSpace(dsn[i]) {
			i++
		}
		if i >= n || dsn[i] != '=' {
			return nil, fmt.Errorf(
				"dbutil: the keyword-form DSN keyword %q has no '=' value; a bare word is not a DSN", key)
		}
		i++
		for i < n && isSpace(dsn[i]) {
			i++
		}
		value, next, verr := parseKeywordValue(dsn, i)
		if verr != nil {
			return nil, verr
		}
		pairs = append(pairs, keywordPair{key: key, value: value, raw: strings.TrimSpace(dsn[start:next])})
		i = next
	}
}

func parseKeywordValue(dsn string, i int) (string, int, error) {
	var b strings.Builder
	n := len(dsn)
	if i < n && dsn[i] == '\'' {
		i++
		for {
			if i >= n {
				return "", 0, errors.New(
					"dbutil: the keyword-form DSN has an unterminated quoted value")
			}
			switch dsn[i] {
			case '\\':
				if i+1 >= n {
					return "", 0, errors.New(
						"dbutil: the keyword-form DSN ends in a trailing backslash escape")
				}
				b.WriteByte(dsn[i+1])
				i += 2
			case '\'':
				return b.String(), i + 1, nil
			default:
				b.WriteByte(dsn[i])
				i++
			}
		}
	}
	for i < n && !isSpace(dsn[i]) {
		if dsn[i] == '\\' {
			if i+1 >= n {
				return "", 0, errors.New(
					"dbutil: the keyword-form DSN ends in a trailing backslash escape")
			}
			b.WriteByte(dsn[i+1])
			i += 2
			continue
		}
		b.WriteByte(dsn[i])
		i++
	}
	return b.String(), i, nil
}

func quoteKeywordValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t\r\n'\\") {
		return v
	}
	var b strings.Builder
	b.WriteByte('\'')
	for i := 0; i < len(v); i++ {
		if v[i] == '\'' || v[i] == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(v[i])
	}
	b.WriteByte('\'')
	return b.String()
}

func mergeOptions(existing, option string) string {
	kept := stripSearchPathOption(existing)
	if kept == "" {
		return option
	}
	return kept + " " + option
}

func stripSearchPathOption(opts string) string {
	tokens := optionTokens(opts)
	out := make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		if tokens[i] == "-c" && i+1 < len(tokens) && strings.HasPrefix(tokens[i+1], "search_path=") {
			i++
			continue
		}
		if strings.HasPrefix(tokens[i], "-csearch_path=") {
			continue
		}
		out = append(out, tokens[i])
	}
	return strings.Join(out, " ")
}

func optionTokens(opts string) []string {
	var (
		tokens []string
		cur    strings.Builder
	)
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(opts); i++ {
		switch {
		case opts[i] == '\\' && i+1 < len(opts):
			cur.WriteByte(opts[i])
			cur.WriteByte(opts[i+1])
			i++
		case isSpace(opts[i]):
			flush()
		default:
			cur.WriteByte(opts[i])
		}
	}
	flush()
	return tokens
}

func hasURLScheme(dsn string) bool {
	lower := strings.ToLower(dsn)
	for _, s := range urlSchemes {
		if strings.HasPrefix(lower, s) {
			return true
		}
	}
	return false
}

func hasAnyScheme(dsn string) bool { return schemeOf(dsn) != "" }

func schemeOf(dsn string) string {
	idx := strings.Index(dsn, "://")
	if idx <= 0 {
		return ""
	}
	for i := 0; i < idx; i++ {
		c := dsn[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '+', c == '-', c == '.':
		default:
			return ""
		}
	}
	return dsn[:idx]
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f'
}
