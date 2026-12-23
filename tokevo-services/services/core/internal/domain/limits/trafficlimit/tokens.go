package trafficlimit

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"strings"
)

func TokenReservation(raw []byte) int64 {
	return planTokenReservation(raw).For(raw)
}

type ReservationPlan struct {
	kind                   reservationKind
	maximum, choices       int64
	echo, allowance        int64
	images, perImage, text int64
}

type reservationKind uint8

const (
	unboundedPlan reservationKind = iota
	outputBoundPlan
	systemOnePlan
	imagesPlan
	voicePlan
)

func (p ReservationPlan) For(body []byte) int64 {
	switch p.kind {
	case voicePlan:
		return 0
	case outputBoundPlan:
		if hasMultimodalMarker(body) {
			return -1
		}
		if p.maximum > (1_000_000_000-int64(len(body)))/p.choices {
			return -1
		}
		return int64(len(body)) + p.maximum*p.choices
	case systemOnePlan:
		if hasMultimodalMarker(body) {
			return -1
		}
		if p.echo > 1_000_000_000-int64(len(body))-p.allowance {
			return -1
		}
		return int64(len(body)) + p.echo + p.allowance
	case imagesPlan:
		return p.text + p.images*p.perImage
	default:
		return -1
	}
}

func planTokenReservation(raw []byte) ReservationPlan {
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		return ReservationPlan{}
	}
	for _, field := range []string{"previous_response_id", "conversation"} {
		if value, ok := body[field]; ok && string(value) != "null" && string(value) != "[]" {
			return ReservationPlan{}
		}
	}
	if value, ok := body["tools"]; ok && string(value) != "null" {
		var tools []map[string]json.RawMessage
		if json.Unmarshal(value, &tools) != nil {
			return ReservationPlan{}
		}
		for _, tool := range tools {
			var kind string
			_ = json.Unmarshal(tool["type"], &kind)
			if kind != "" && kind != "function" && kind != "custom" {
				return ReservationPlan{}
			}
		}
	}
	var maximum int64
	for _, field := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		if value, ok := body[field]; ok {
			var n int64
			if json.Unmarshal(value, &n) != nil || n <= 0 || n > 1_000_000_000 {
				return ReservationPlan{}
			}
			if n > maximum {
				maximum = n
			}
		}
	}
	if maximum == 0 {
		return ReservationPlan{}
	}
	choices := int64(1)
	if value, ok := body["n"]; ok {
		if json.Unmarshal(value, &choices) != nil || choices <= 0 || choices > 128 {
			return ReservationPlan{}
		}
	}
	return ReservationPlan{kind: outputBoundPlan, maximum: maximum, choices: choices}
}

func SystemOneTokenReservation(raw []byte) int64 {
	return planSystemOneReservation(raw).For(raw)
}

func planSystemOneReservation(raw []byte) ReservationPlan {
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		return ReservationPlan{}
	}
	questionsRaw, ok := body["questions"]
	if !ok {
		return ReservationPlan{}
	}
	var questions map[string]json.RawMessage
	if json.Unmarshal(questionsRaw, &questions) != nil || len(questions) == 0 {
		return ReservationPlan{}
	}
	const perQuestion = 64
	return ReservationPlan{kind: systemOnePlan, echo: 2 * int64(len(questionsRaw)), allowance: perQuestion * int64(len(questions))}
}

func hasMultimodalMarker(raw []byte) bool {
	for _, marker := range [][]byte{[]byte(`"image_url"`), []byte(`"input_image"`), []byte(`"input_audio"`), []byte(`"document"`)} {
		if bytes.Contains(raw, marker) {
			return true
		}
	}
	return false
}

const SystemOnePath = "/systemone"

const (
	ImagesGenerationsPath = "/images/generations"
	ImagesEditsPath       = "/images/edits"
)

const (
	TranscriptionPath = "/audio/transcriptions"
	SpeechPath        = "/audio/speech"
	RealtimePath      = "/realtime"
)

const (
	WebSearchPath = "/web_search"
	WebFetchPath  = "/web_fetch"
)

func IsWebToolPath(path string) bool {
	p := strings.TrimRight(path, "/")
	return strings.HasSuffix(p, WebSearchPath) || strings.HasSuffix(p, WebFetchPath)
}

func IsVoicePath(path string) bool {
	p := strings.TrimRight(path, "/")
	return strings.HasSuffix(p, TranscriptionPath) || strings.HasSuffix(p, SpeechPath) || strings.HasSuffix(p, RealtimePath) ||
		strings.HasSuffix(p, RealtimePath+"/calls")
}

func IsImagesPath(path string) bool {
	p := strings.TrimRight(path, "/")
	return strings.HasSuffix(p, ImagesGenerationsPath) || strings.HasSuffix(p, ImagesEditsPath)
}

func Estimator(path string) string {
	switch {
	case IsSystemOnePath(path):
		return "systemone"
	case IsImagesPath(path):
		return "images"
	case IsVoicePath(path):
		return "voice"
	case IsWebToolPath(path):
		return "web"
	default:
		return "tokens"
	}
}

func ImageOutputTokens(quality string) int64 {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "low":
		return 408
	case "medium":
		return 1584
	default:
		return 6240
	}
}

func PlanImagesReservation(raw []byte, boundary string) ReservationPlan {
	var req ImageRequest
	var ok bool
	if boundary != "" {
		req, ok = ParseMultipartImageRequest(raw, boundary)
	} else {
		req, ok = ParseImageRequest(raw)
	}
	if !ok {
		return ReservationPlan{}
	}
	return ReservationPlan{kind: imagesPlan, images: req.N, perImage: ImageOutputTokens(req.Quality), text: req.TextBytes}
}

type ImageRequest struct {
	Model     string
	N         int64
	Quality   string
	TextBytes int64
	Prompt    string
	Multipart bool
	Stream    bool
}

func ParseImageRequest(raw []byte) (ImageRequest, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	open, err := dec.Token()
	if err != nil {
		return ImageRequest{}, false
	}
	if d, ok := open.(json.Delim); !ok || d != '{' {
		return ImageRequest{}, false
	}
	req := ImageRequest{TextBytes: int64(len(raw))}
	var n int64
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return ImageRequest{}, false
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return ImageRequest{}, false
		}
		switch {
		case strings.EqualFold(key, "n"):
			count, ok := imageCount(value)
			if !ok {
				return ImageRequest{}, false
			}
			if count > n {
				n = count
			}
		case key == "model":
			_ = json.Unmarshal(value, &req.Model)
		case strings.EqualFold(key, "quality"):
			_ = json.Unmarshal(value, &req.Quality)
		case strings.EqualFold(key, "prompt"):
			_ = json.Unmarshal(value, &req.Prompt)
		case key == "stream":
			req.Stream = req.Stream || (string(value) != "false" && string(value) != "null")
		}
	}
	if closing, err := dec.Token(); err != nil {
		return ImageRequest{}, false
	} else if d, ok := closing.(json.Delim); !ok || d != '}' {
		return ImageRequest{}, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return ImageRequest{}, false
	}
	if n == 0 {
		n = 1
	}
	req.N = n
	return req, true
}

func imageCount(value json.RawMessage) (int64, bool) {
	trimmed := bytes.TrimSpace(value)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, true
	}
	if trimmed[0] == '"' {
		return 0, false
	}
	var count int64
	if json.Unmarshal(trimmed, &count) != nil || count <= 0 || count > 128 {
		return 0, false
	}
	return count, true
}

const MaxMultipartTextBytes = 1 << 20

func ParseMultipartImageRequest(raw []byte, boundary string) (ImageRequest, bool) {
	if strings.TrimSpace(boundary) == "" {
		return ImageRequest{}, false
	}
	reader := multipart.NewReader(bytes.NewReader(raw), boundary)
	req := ImageRequest{Multipart: true}
	parts := 0
	seen := map[string]int{}
	var n int64
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ImageRequest{}, false
		}
		parts++
		if part.FileName() != "" {
			_ = part.Close()
			continue
		}
		value, err := io.ReadAll(io.LimitReader(part, MaxMultipartTextBytes+1))
		_ = part.Close()
		if err != nil || len(value) > MaxMultipartTextBytes {
			return ImageRequest{}, false
		}
		req.TextBytes += int64(len(value))
		seen[part.FormName()]++
		switch part.FormName() {
		case "n":
			count, ok := imageCount(bytes.TrimSpace(value))
			if !ok || count == 0 {
				return ImageRequest{}, false
			}
			if count > n {
				n = count
			}
		case "quality":
			req.Quality = string(bytes.TrimSpace(value))
		case "model":
			req.Model = strings.TrimSpace(string(value))
		case "prompt":
			req.Prompt = string(value)
		case "stream":
			switch strings.ToLower(strings.TrimSpace(string(value))) {
			case "", "false", "0":
			default:
				req.Stream = true
			}
		}
	}
	if parts == 0 || seen["model"] > 1 || seen["prompt"] > 1 || seen["quality"] > 1 {
		return ImageRequest{}, false
	}
	if n == 0 {
		n = 1
	}
	req.N = n
	return req, true
}

func TokenReservationForDialect(path string, raw []byte) int64 {
	return PlanReservation(path, raw).For(raw)
}

func IsSystemOnePath(path string) bool {
	return strings.HasSuffix(strings.TrimRight(path, "/"), SystemOnePath)
}

func PlanReservation(path string, raw []byte) ReservationPlan {
	switch {
	case IsSystemOnePath(path):
		return planSystemOneReservation(raw)
	case IsImagesPath(path):
		return PlanImagesReservation(raw, "")
	case IsVoicePath(path), IsWebToolPath(path):
		return ReservationPlan{kind: voicePlan}
	default:
		return planTokenReservation(raw)
	}
}
