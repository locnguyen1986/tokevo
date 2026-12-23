package websearch

import (
	"context"
	"net/http"
	"strings"
	"time"

	domain "tokevo/core/internal/domain/content/websearch"
)

type Exa struct {
	http *http.Client
}

const (
	exaSnippetChars = 300
	exaContentChars = 5000
)

type exaContents struct {
	Text       any `json:"text,omitempty"`
	Highlights any `json:"highlights,omitempty"`
}

type exaSearchBody struct {
	Query              string      `json:"query"`
	Type               string      `json:"type,omitempty"`
	NumResults         int         `json:"numResults"`
	IncludeDomains     []string    `json:"includeDomains,omitempty"`
	ExcludeDomains     []string    `json:"excludeDomains,omitempty"`
	StartPublishedDate string      `json:"startPublishedDate,omitempty"`
	EndPublishedDate   string      `json:"endPublishedDate,omitempty"`
	Category           string      `json:"category,omitempty"`
	Contents           exaContents `json:"contents"`
}

type exaResult struct {
	Title         *string  `json:"title"`
	URL           string   `json:"url"`
	PublishedDate *string  `json:"publishedDate"`
	Text          string   `json:"text"`
	Highlights    []string `json:"highlights"`
	Summary       string   `json:"summary"`
}

type exaStatus struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  *struct {
		Tag            string `json:"tag"`
		HTTPStatusCode int    `json:"httpStatusCode"`
	} `json:"error"`
}

func exaHeaders(key string) map[string]string { return map[string]string{"x-api-key": key} }

func (e *Exa) Search(ctx context.Context, ep domain.Endpoint, req domain.SearchQuery) (*domain.SearchResults, error) {
	if err := options(req.ProviderOptions, "category"); err != nil {
		return nil, err
	}
	body := exaSearchBody{
		Query:          req.Query,
		Type:           req.Mode,
		NumResults:     req.MaxResults,
		IncludeDomains: req.IncludeDomains,
		ExcludeDomains: req.ExcludeDomains,
		Contents:       exaContents{Highlights: map[string]int{"maxCharacters": exaSnippetChars}},
	}
	if req.IncludeContent {
		body.Contents.Text = map[string]int{"maxCharacters": exaContentChars}
	}
	if req.PublishedAfter != nil {
		body.StartPublishedDate = req.PublishedAfter.Format(time.RFC3339)
	}
	if req.PublishedBefore != nil {
		body.EndPublishedDate = req.PublishedBefore.Format(time.RFC3339)
	}
	if c, ok, err := stringOption(req.ProviderOptions, "category"); err != nil {
		return nil, err
	} else if ok {
		body.Category = c
	}
	status, raw, err := postJSON(ctx, e.http, searchTimeout, endpoint(ep.BaseURL, "/search"), exaHeaders(ep.APIKey), body)
	if err != nil {
		return nil, err
	}
	if status/100 != 2 {
		return nil, classifyStatus(status, raw, false)
	}
	var answer struct {
		Results []exaResult `json:"results"`
	}
	if err := decode(raw, &answer, "Exa"); err != nil {
		return nil, err
	}
	out := &domain.SearchResults{Results: make([]domain.Result, 0, len(answer.Results))}
	for _, r := range answer.Results {
		if r.URL == "" {
			continue
		}
		res := domain.Result{URL: r.URL}
		if r.Title != nil {
			res.Title = *r.Title
		}
		switch {
		case len(r.Highlights) > 0:
			res.Snippet = truncateRunes(strings.TrimSpace(r.Highlights[0]), exaSnippetChars)
		case r.Summary != "":
			res.Snippet = truncateRunes(r.Summary, exaSnippetChars)
		default:
			res.Snippet = truncateRunes(strings.TrimSpace(r.Text), exaSnippetChars)
		}
		if req.IncludeContent && r.Text != "" {
			c := r.Text
			res.Content = &c
		}
		if r.PublishedDate != nil {
			if t, err := time.Parse(time.RFC3339, *r.PublishedDate); err == nil {
				t = t.UTC()
				res.PublishedAt = &t
			}
		}
		out.Results = append(out.Results, res)
	}
	return out, nil
}

func (e *Exa) Fetch(ctx context.Context, ep domain.Endpoint, req domain.FetchQuery) (*domain.FetchedPage, error) {
	body := map[string]any{
		"urls": []string{req.URL},
		"text": map[string]int{"maxCharacters": req.MaxCharacters + 1},
	}
	status, raw, err := postJSON(ctx, e.http, fetchTimeout, endpoint(ep.BaseURL, "/contents"), exaHeaders(ep.APIKey), body)
	if err != nil {
		return nil, err
	}
	if status/100 != 2 {
		return nil, classifyStatus(status, raw, true)
	}
	var answer struct {
		Results  []exaResult `json:"results"`
		Statuses []exaStatus `json:"statuses"`
	}
	if err := decode(raw, &answer, "Exa"); err != nil {
		return nil, err
	}
	for _, s := range answer.Statuses {
		if s.Status == "error" {
			reason := "the page could not be crawled"
			code := status
			if s.Error != nil {
				if s.Error.Tag != "" {
					reason += " (" + s.Error.Tag + ")"
				}
				if s.Error.HTTPStatusCode > 0 {
					code = s.Error.HTTPStatusCode
				}
			}
			return nil, domain.Errorf(domain.KindFetchFailed, code, "%s", reason)
		}
	}
	if len(answer.Results) == 0 || strings.TrimSpace(answer.Results[0].Text) == "" {
		return nil, domain.Errorf(domain.KindFetchFailed, status, "the page had no readable content")
	}
	r := answer.Results[0]
	content, truncated := clip(r.Text, req.MaxCharacters)
	out := &domain.FetchedPage{URL: req.URL, Content: content, Truncated: truncated}
	if r.Title != nil {
		out.Title = *r.Title
	}
	return out, nil
}
