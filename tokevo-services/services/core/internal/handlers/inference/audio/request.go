package audio

import (
	"bytes"
	"errors"
	"io"
	"math"
	"mime/multipart"
	"strings"
)

const maxTextField = 64 << 10

const maxFileBytes = 26 << 20

type transcriptionRequest struct {
	Model          string
	ResponseFormat string
	Stream         bool
	Prompt         string
	File           []byte
}

func parseTranscriptionForm(raw []byte, boundary string) (transcriptionRequest, error) {
	if strings.TrimSpace(boundary) == "" {
		return transcriptionRequest{}, errors.New("multipart/form-data requires a boundary parameter")
	}
	reader := multipart.NewReader(bytes.NewReader(raw), boundary)
	var req transcriptionRequest
	seen := map[string]int{}
	files := 0
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return transcriptionRequest{}, errors.New("request body must be a multipart/form-data form")
		}
		name := part.FormName()
		if part.FileName() != "" || name == "file" {
			if files++; files > 1 {
				_ = part.Close()
				return transcriptionRequest{}, errors.New("the form must carry exactly one file")
			}
			file, err := io.ReadAll(io.LimitReader(part, maxFileBytes+1))
			_ = part.Close()
			if err != nil {
				return transcriptionRequest{}, errors.New("request body must be a multipart/form-data form")
			}
			req.File = file
			continue
		}
		value, err := io.ReadAll(io.LimitReader(part, maxTextField+1))
		_ = part.Close()
		if err != nil || len(value) > maxTextField {
			return transcriptionRequest{}, errors.New("a text field of the form is too large")
		}
		seen[name]++
		v := strings.TrimSpace(string(value))
		switch name {
		case "model":
			req.Model = v
		case "response_format":
			req.ResponseFormat = v
		case "stream":
			req.Stream = strings.EqualFold(v, "true")
		case "prompt":
			req.Prompt = string(value)
		}
	}
	if files != 1 {
		return transcriptionRequest{}, errors.New("the form must carry exactly one file")
	}
	if seen["model"] > 1 || seen["response_format"] > 1 || seen["prompt"] > 1 || seen["stream"] > 1 {
		return transcriptionRequest{}, errors.New("the form names model, response_format, prompt or stream more than once")
	}
	return req, nil
}

func durationBound(file []byte) int64 {
	d, ok := audioDuration(file)
	if !ok || d <= 0 || math.IsInf(d, 0) || math.IsNaN(d) {
		return 0
	}
	return int64(math.Ceil(d)) + 1
}
