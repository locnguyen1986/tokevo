package guardrail

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	MaxTools         = 100
	MaxToolGlob      = 128
	MaxToolArguments = 10
	maxToolName      = 200
)

type ToolArgument struct {
	Name    string `json:"name,omitempty"`
	Pattern string `json:"pattern"`
}

type compiledArgument struct {
	name string
	re   *regexp.Regexp
}

type toolRule struct {
	*Rule
	tools     *regexp.Regexp
	arguments []compiledArgument
}

type toolCall struct {
	id   string
	name string
	args string
	text bool
	path string
}

func normalizeToolRule(r *Rule) error {
	r.Stage = StageOutput
	if r.Action == ActionMask || r.Action == ActionCloak {
		return invalid("a tool call is allowed, flagged or blocked")
	}
	if len(r.Tools) == 0 || len(r.Tools) > MaxTools {
		return invalid("between 1 and %d tool names", MaxTools)
	}
	for i, glob := range r.Tools {
		glob = strings.TrimSpace(glob)
		if glob == "" || len(glob) > MaxToolGlob {
			return invalid("a tool name is 1-%d characters", MaxToolGlob)
		}
		r.Tools[i] = glob
	}
	if len(r.Arguments) > MaxToolArguments {
		return invalid("at most %d argument conditions", MaxToolArguments)
	}
	for i := range r.Arguments {
		a := &r.Arguments[i]
		a.Name = strings.TrimSpace(a.Name)
		if len(a.Name) > MaxToolGlob {
			return invalid("an argument name is at most %d characters", MaxToolGlob)
		}
		if a.Name == "" && r.Action == ActionAllow {
			return invalid("an allow rule names the argument each pattern tests")
		}
		if err := checkPattern(a.Pattern); err != nil {
			return err
		}
	}
	return nil
}

func compileToolRule(r *Rule) (*toolRule, error) {
	globs := make([]string, len(r.Tools))
	for i, glob := range r.Tools {
		globs[i] = strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(regexp.QuoteMeta(glob))
	}
	tools, err := regexp.Compile(`(?is)^(?:` + strings.Join(globs, "|") + `)$`)
	if err != nil {
		return nil, invalid("tools: %v", err)
	}
	out := &toolRule{Rule: r, tools: tools}
	for _, a := range r.Arguments {
		re, err := regexp.Compile(a.Pattern)
		if err != nil {
			return nil, invalid("pattern %q: %v", a.Pattern, err)
		}
		out.arguments = append(out.arguments, compiledArgument{name: a.Name, re: re})
	}
	return out, nil
}

func (c *Compiled) evaluateTool(call toolCall, opt EvalOptions) []Match {
	if c == nil || len(c.tools) == 0 || call.name == "" {
		return nil
	}
	name := call.name
	if len(name) > maxToolName {
		name = name[:clampUTF8(name, maxToolName)]
	}
	var args *node
	if !call.text {
		args, _ = parseJSON([]byte(call.args))
	}
	var out []Match
	for _, r := range c.tools {
		if !r.tools.MatchString(call.name) {
			continue
		}
		value, ok := r.matches(call.args, args)
		if !ok {
			continue
		}
		action := r.Action
		if action == ActionBlock && opt.FlagOnly {
			action = ActionFlag
		}
		out = append(out, Match{RuleID: r.ID, RuleType: r.Type, Entity: name, Action: action, Stage: StageOutput,
			Path: call.path, Score: 1, value: value, span: -1})
		if r.Action != ActionFlag {
			break
		}
	}
	return out
}

func (r *toolRule) matches(text string, args *node) (string, bool) {
	first := ""
	for _, a := range r.arguments {
		value, ok := a.find(text, args, r.Action == ActionAllow)
		if !ok {
			return "", false
		}
		if first == "" {
			first = value
		}
	}
	return first, true
}

func (a compiledArgument) find(text string, args *node, strict bool) (string, bool) {
	var values []string
	switch {
	case args == nil || args.kind != 'o':
		if strict {
			return "", false
		}
		values = []string{text}
		if args != nil {
			values = leaves(text, args, false)
		}
	case a.name == "":
		values = leaves(text, args, false)
	default:
		for i, k := range args.keys {
			if k == a.name {
				values = append(values, leaves(text, args.vals[i], strict)...)
			}
		}
	}
	first := ""
	for i, v := range values {
		found := a.re.FindString(v)
		matched := found != "" || a.re.MatchString(v)
		if matched && !strict {
			return found, true
		}
		if !matched && strict {
			return "", false
		}
		if i == 0 {
			first = found
		}
	}
	return first, strict && len(values) > 0
}

func leaves(text string, n *node, strict bool) []string {
	switch n.kind {
	case 's':
		return []string{n.str}
	case 'o', 'a':
		var out, words []string
		for _, v := range append(append([]*node(nil), n.vals...), n.items...) {
			part := leaves(text, v, strict)
			out = append(out, part...)
			if v.kind == 's' {
				words = append(words, v.str)
			}
		}
		if n.kind == 'a' && len(words) > 1 && !strict {
			out = append(out, strings.Join(words, " "))
		}
		if len(out) == 0 {
			return []string{text[n.start:n.end]}
		}
		return out
	default:
		return []string{text[n.start:n.end]}
	}
}

func decisive(ms []Match) *Match {
	for i := range ms {
		if ms[i].Action == ActionBlock {
			return &ms[i]
		}
	}
	return nil
}

func responseToolCalls(body []byte, root *node) []toolCall {
	var out []toolCall
	add := func(call toolCall, ok bool, path string) {
		if ok {
			call.path = path
			out = append(out, call)
		}
	}
	for i, choice := range root.get("choices").list() {
		at := "choices[" + strconv.Itoa(i) + "].message"
		msg := choice.get("message")
		for j, call := range msg.get("tool_calls").list() {
			c, ok := chatToolCall(call)
			add(c, ok, at+".tool_calls["+strconv.Itoa(j)+"]")
		}
		if fn := msg.get("function_call"); fn != nil {
			add(toolCall{name: fn.strOf("name"), args: fn.strOf("arguments")}, fn.kind == 'o', at+".function_call")
		}
	}
	for _, key := range []string{"content", "output"} {
		for i, item := range root.get(key).list() {
			c, ok := itemToolCall(body, item)
			add(c, ok, key+"["+strconv.Itoa(i)+"]")
		}
	}
	return out
}

func (n *node) list() []*node {
	if n == nil || n.kind != 'a' {
		return nil
	}
	return n.items
}

func chatToolCall(call *node) (toolCall, bool) {
	if custom := call.get("custom"); custom != nil {
		return toolCall{id: call.strOf("id"), name: custom.strOf("name"), args: custom.strOf("input"), text: true}, true
	}
	fn := call.get("function")
	return toolCall{id: call.strOf("id"), name: fn.strOf("name"), args: fn.strOf("arguments")}, fn != nil
}

func itemToolCall(data []byte, item *node) (toolCall, bool) {
	kind := item.strOf("type")
	call := toolCall{id: item.strOf("id"), name: item.strOf("name")}
	switch {
	case strings.HasSuffix(kind, "tool_use"):
		call.args = string(raw(data, item.get("input")))
	case kind == "custom_tool_call":
		call.args, call.text = item.strOf("input"), true
	case kind == "function_call" || kind == "mcp_call" || kind == "mcp_approval_request":
		call.args = item.strOf("arguments")
	case strings.HasSuffix(kind, "_call"):
		call.name = strings.TrimSuffix(kind, "_call")
		args := item
		for _, key := range []string{"action", "operation"} {
			if v := item.get(key); v != nil && v.kind == 'o' {
				args = v
				break
			}
		}
		call.args = string(raw(data, args))
	default:
		return toolCall{}, false
	}
	for _, key := range []string{"server_name", "server_label"} {
		if server := item.strOf(key); server != "" && call.name != "" {
			call.name = "mcp__" + server + "__" + call.name
		}
	}
	return call, true
}
