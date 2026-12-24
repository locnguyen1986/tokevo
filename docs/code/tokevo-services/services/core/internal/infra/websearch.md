# tokevo-services/services/core/internal/infra/websearch

## deepseek.go

### `DeepSeek`

DeepSeek is the adapter for DeepSeek's Search and Fetch APIs (https://api-docs.deepseek.com/api/search, /api/fetch):

```text
POST {base}/v1/tools/search  {"query","count","need_content","ori_question"}
POST {base}/v1/tools/fetch   {"url"} → {"title","content"} (Markdown)
```

Filters are search operators inside the query (site:, -site:, after:, before:), and the whole query is limited to 128 characters.

### `deepSeekBase`

deepSeekBase drops a trailing /v1 an operator may have pasted, so the paths below are never doubled.

### `DeepSeek.Search`

Search implements domain.Client.

### `DeepSeek.Fetch`

Fetch implements domain.Client.

## exa.go

### `Exa`

Exa is the adapter for Exa (https://docs.exa.ai/reference/search, /reference/get-contents):

```text
POST {base}/search    {"query","type","numResults","includeDomains",...,"contents"}
POST {base}/contents  {"urls":[url],"text":{"maxCharacters"}}
```

Field names are camelCase; the deleted pre-2026-09 client sent snake_case and must not be copied. Highlights are always requested so every result has a snippet; Exa bundles the contents of the first ten results into the search price, which is why an Exa provider's max_results is capped at ten.

### `exaSnippetChars`

exaSnippetChars bounds the highlight used as a snippet; exaContentChars bounds a search result's page text when include_content is set.

### `Exa.Search`

Search implements domain.Client.

### `Exa.Fetch`

Fetch implements domain.Client.

- `"text": map[string]int{"maxCharacters": req.MaxCharacters + 1},`: One character past the limit, so a page that was cut is reported as truncated.
- `for _, s := range answer.Statuses {`: A 200 can still carry a failed page in statuses[].

## hostguard.go

### `DNSHostGuard`

DNSHostGuard implements domain.HostGuard by resolving the host and refusing it when any address it resolves to is not public. The provider resolves the name again on its side; this check exists so that a fetch cannot name an internal host and learn from the answer whether it exists.

### `NewHostGuard`

NewHostGuard is the DI constructor.

### `DNSHostGuard.CheckHost`

CheckHost implements domain.HostGuard.

## http.go

Package websearch holds one adapter per web search provider kind (Serper, Exa, DeepSeek) behind domain/content/websearch.Client, and the DNS half of the fetch URL check.

### `searchTimeout`

searchTimeout and fetchTimeout bound one provider call. A live crawl is slower than a search.

### `maxResponseBytes`

maxResponseBytes bounds what is read from a provider.

### `Registry`

Registry maps provider kinds to adapters.

### `NewRegistry`

NewRegistry builds the three adapters on one HTTP client.

- `h := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastRespons...`: A redirect would carry the provider's key to another host.

### `Registry.ClientFor`

ClientFor implements domain.Clients.

### `postJSON`

postJSON sends body to url and returns the status and the response bytes. A transport failure is an upstream error; the status is the caller's to classify.

### `providerMessage`

providerMessage pulls a human message out of a provider error body, in the shapes the three providers use: {"error":{"message"}}, {"error":"..."} and {"message":"..."}. It is bounded and never includes the request.

### `classifyStatus`

classifyStatus turns a non-2xx provider answer into a domain error. fetch says whether the call was a page fetch, where a 403/404/422 is about the page rather than about us.

### `truncateRunes`

truncateRunes cuts s to at most n characters on a rune boundary.

### `clip`

clip cuts a page to max characters and reports whether it did.

### `options`

options checks provider_options against the keys an adapter accepts.

### `siteOperators`

siteOperators renders include/exclude domains as search operators, for the providers that take them inside the query (Serper, DeepSeek).

## serper.go

### `Serper`

Serper is the adapter for Serper's Google results (https://serper.dev):

```text
POST {base}/search            {"q","num","tbs","gl","hl","location","autocorrect","page"}
POST https://scrape.serper.dev {"url","includeMarkdown"} → {"text","markdown","metadata"}
```

Serper publishes no API reference. The search shape is the one every integration uses; the scrape shape is the one Tokevo's earlier client used. Serper fetch is therefore off by default on a new provider.

### `serperScrapeEndpoint`

serperScrapeEndpoint is Serper's scrape host for the public search host, and {base}/scrape for anything else (a proxy in front of Serper).

### `serperStatus`

serperStatus classifies a Serper error: it reports an exhausted balance as a 400 {"message":"Not enough credits"}, which is our problem, not the caller's.

### `Serper.Search`

Search implements domain.Client.

- `tbs := "cdr:1"`: Google's custom date range: cdr:1,cd_min:M/D/YYYY,cd_max:M/D/YYYY.

### `parseSerperDate`

parseSerperDate reads Google's absolute dates ("Mar 10, 2026"). Relative ones ("3 days ago") are not a publication date and are dropped.

### `Serper.Fetch`

Fetch implements domain.Client.
