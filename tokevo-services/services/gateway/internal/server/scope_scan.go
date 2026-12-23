package server

import (
	"encoding/json"
	"strconv"

	"tokevo/contract"
)

func scopeFromJSON(body []byte) (requestScope, bool) {
	if !json.Valid(body) {
		return requestScope{}, false
	}
	i := skipJSONSpace(body, 0)
	if body[i] != '{' {
		if body[i] == 'n' {
			return requestScope{Kind: contract.ScopeNone}, false
		}
		return requestScope{}, false
	}
	var values [len(scopeKeySpellings)][]byte
	if !scanTopLevel(body, i, func(key, value []byte) {
		if k := scopeKeyIndex(key); k >= 0 {
			values[k] = value
		}
	}) {
		return requestScope{}, false
	}
	first := func(from, to int) int64 {
		for k := from; k < to; k++ {
			if id := scopeValueInt64(values[k]); id != 0 {
				return id
			}
		}
		return 0
	}
	orgID := first(0, 4)
	teamID := first(4, 6)
	scope := requestScope{Kind: contract.ScopeNone, OrganizationID: orgID, ParentTeamID: teamID}
	switch {
	case teamID != 0:
		scope.Kind = contract.ScopeTeam
		scope.ID = teamID
	case orgID != 0:
		scope.Kind = contract.ScopeOrg
		scope.ID = orgID
	}
	return scope, scope.Kind != contract.ScopeNone || scope.OrganizationID != 0 || scope.ParentTeamID != 0
}

var scopeKeySpellings = [...]string{
	"organization_id", "organizationId", "org_id", "orgId",
	"team_id", "teamId",
}

func scopeKeyIndex(quoted []byte) int {
	raw := quoted[1 : len(quoted)-1]
	escaped := false
	for _, c := range raw {
		if c == '\\' {
			escaped = true
			break
		}
	}
	key := string(raw)
	if escaped {
		if json.Unmarshal(quoted, &key) != nil {
			return -1
		}
	}
	for k, s := range scopeKeySpellings {
		if key == s {
			return k
		}
	}
	return -1
}

func scopeValueInt64(value []byte) int64 {
	if len(value) == 0 {
		return 0
	}
	switch c := value[0]; {
	case c == '"':
		var s string
		if json.Unmarshal(value, &s) != nil {
			return 0
		}
		return parseInt64(s)
	case c == '-' || (c >= '0' && c <= '9'):
		v, err := strconv.ParseFloat(string(value), 64)
		if err != nil {
			return 0
		}
		if v == float64(int64(v)) {
			return int64(v)
		}
	}
	return 0
}

func skipJSONSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

func scanTopLevel(b []byte, i int, member func(key, value []byte)) bool {
	i = skipJSONSpace(b, i+1)
	for b[i] != '}' {
		kEnd := skipJSONString(b, i)
		key := b[i:kEnd]
		i = skipJSONSpace(b, kEnd)
		i = skipJSONSpace(b, i+1)
		vEnd, ok := skipJSONValue(b, i)
		if !ok {
			return false
		}
		member(key, b[i:vEnd])
		i = skipJSONSpace(b, vEnd)
		if b[i] == ',' {
			i = skipJSONSpace(b, i+1)
		}
	}
	return true
}

func skipJSONString(b []byte, i int) int {
	for j := i + 1; ; j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
}

func skipJSONValue(b []byte, i int) (int, bool) {
	depth := 0
	for {
		switch c := b[i]; {
		case c == '"':
			i = skipJSONString(b, i)
		case c == '{' || c == '[':
			depth++
			i++
		case c == '}' || c == ']':
			depth--
			i++
		case c == '-' || (c >= '0' && c <= '9'):
			end := i + 1
			exponent := false
			for end < len(b) {
				d := b[end]
				if d == 'e' || d == 'E' {
					exponent = true
				} else if (d < '0' || d > '9') && d != '.' && d != '+' && d != '-' {
					break
				}
				end++
			}
			if !numberFitsFloat64(b[i:end], exponent) {
				return 0, false
			}
			i = end
		case c == 't' || c == 'n':
			i += 4
		case c == 'f':
			i += 5
		default:
			i++
		}
		if depth == 0 {
			return i, true
		}
	}
}

func numberFitsFloat64(lit []byte, exponent bool) bool {
	if !exponent && len(lit) <= 300 {
		return true
	}
	_, err := strconv.ParseFloat(string(lit), 64)
	return err == nil
}
