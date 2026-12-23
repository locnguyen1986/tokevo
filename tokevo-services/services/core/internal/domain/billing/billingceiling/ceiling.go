package billingceiling

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

const Scale = 12

var (
	maxRepresentableAmount = decimal.RequireFromString("999999999999.999999999999")
)

const defaultSafetyBP = int64(2500)

type Dialect string

const (
	DialectOpenAIChat        Dialect = "openai.chat"
	DialectAnthropicMessages Dialect = "anthropic.messages"
	DialectOpenAIResponses   Dialect = "openai.responses"
	DialectPassthrough       Dialect = "passthrough"
	DialectImages            Dialect = "openai.images"
	DialectRealtime          Dialect = "openai.realtime"
	DialectTranscription     Dialect = "openai.transcription"
	DialectWebTools          Dialect = "tokevo.web_tools"
)

func InjectedMaxOutputTokens(d Dialect) int64 {
	switch d {
	case DialectOpenAIChat, DialectOpenAIResponses, DialectAnthropicMessages, DialectRealtime:
		return 4096
	default:
		return 0
	}
}

func (d Dialect) CanInject() bool { return InjectedMaxOutputTokens(d) > 0 }

type Catalog struct {
	Lines []domainmodel.PriceLine

	MaxCompletionTokens int64

	ContextLength int64
}

type Units struct {
	InputBytes int64

	InputTokens int64

	MaxOutputTokens *int64

	Choices int64

	Images int64

	Requests int64

	WebSearches int64

	ReasoningUnits *int64

	AudioInputSeconds int64
}

type Config struct {
	OpaqueInputEnvelopeTokens int64

	InputSafetyBasisPoints int64
}

const NoInputSafetyMargin int64 = -1

func (c Config) safetyBP() int64 {
	switch {
	case c.InputSafetyBasisPoints < 0:
		return 0
	case c.InputSafetyBasisPoints == 0:
		return defaultSafetyBP
	default:
		return c.InputSafetyBasisPoints
	}
}

type Input struct {
	Dialect Dialect
	Catalog Catalog
	Units   Units
	Config  Config

	HoldFloor decimal.Decimal

	Ref *PriceRef
}

type PriceRef struct {
	OfferingID    uint  `json:"offering_id"`
	SellVersionID *uint `json:"sell_version_id,omitempty"`
	SellOverride  bool  `json:"sell_override,omitempty"`
	CostVersionID *uint `json:"cost_version_id,omitempty"`
}

type Outcome string

const (
	OutcomePriced Outcome = "priced"

	OutcomeFree Outcome = "free"

	OutcomeUnboundable Outcome = "unboundable"
)

type MaxOutputSource string

const (
	MaxOutputFromRequest     MaxOutputSource = "request"
	MaxOutputInjectedDefault MaxOutputSource = "injected_default"
	MaxOutputFromCatalogCap  MaxOutputSource = "catalog_max_completion_tokens"
	MaxOutputNotApplicable   MaxOutputSource = "not_applicable"
)

type Quote struct {
	Outcome Outcome

	Amount decimal.Decimal

	PricingVersion string

	Snapshot []byte

	EffectiveMaxOutputTokens int64
	MaxOutputSource          MaxOutputSource

	MustApplyMaxOutputTokens bool

	ClampedMaxOutputTokens bool

	EffectiveInputTokens int64

	ImagesPricedCount int64

	ChoicesPricedCount int64

	HoldRaisedFrom decimal.Decimal
	HoldRaised     bool

	Problem string

	pricedUnits Units
}

func (q Quote) Free() bool { return q.Outcome == OutcomeFree }

func (q Quote) ImagesPriced() int64 { return q.ImagesPricedCount }

func (q Quote) PricedUnits() Units { return q.pricedUnits }

func (q Quote) Boundable() bool { return q.Outcome != OutcomeUnboundable }

func (d Dialect) unitSet() map[domainmodel.PriceUnit]bool {
	tokens := map[domainmodel.PriceUnit]bool{
		domainmodel.Per1KPromptTokens:          true,
		domainmodel.Per1KCompletionTokens:      true,
		domainmodel.Per1KCacheCreationTokens:   true,
		domainmodel.Per1KCacheCreation1hTokens: true,
		domainmodel.Per1KCacheReadTokens:       true,
		domainmodel.PerRequest:                 true,
		domainmodel.PerWebSearch:               true,
		domainmodel.PerInternalReasoning:       true,
	}
	switch d {
	case DialectImages:
		return map[domainmodel.PriceUnit]bool{
			domainmodel.PerImage:   true,
			domainmodel.PerRequest: true,
		}
	case DialectTranscription:
		return map[domainmodel.PriceUnit]bool{
			domainmodel.Per1KAudioInputSeconds: true,
			domainmodel.PerRequest:             true,
		}
	case DialectWebTools:
		return map[domainmodel.PriceUnit]bool{
			domainmodel.PerWebSearch: true,
			domainmodel.PerRequest:   true,
		}
	case DialectRealtime:
		for _, u := range domainmodel.VoiceTokenUnits() {
			tokens[u] = true
		}
		return tokens
	default:
		return tokens
	}
}

func Compute(in Input) Quote {
	safetyBP := in.Config.safetyBP()

	lines, problem := collapse(in.Catalog.Lines)
	if problem != "" {
		return unboundable(in, problem)
	}
	if len(lines) == 0 {
		return unboundable(in, "the price catalog carries no usable price line for this model, "+
			"so there is no rate to bound the request against")
	}

	consumable := in.Dialect.unitSet()

	if missing := missingRequiredUnits(in, lines); len(missing) > 0 {
		return unboundable(in, fmt.Sprintf(
			"the catalog does not price %s for this model, and a %s request consumes %s; an "+
				"absent price line is not a price of zero, so the cost cannot be bounded. A model "+
				"that is genuinely free carries explicit zero-valued lines",
			strings.Join(missing, " or "), in.Dialect, strings.Join(missing, " and ")))
	}

	if _, charged := lines[domainmodel.PerInternalReasoning]; charged && consumable[domainmodel.PerInternalReasoning] {
		if in.Units.ReasoningUnits == nil {
			return unboundable(in, "the catalog charges per internal-reasoning unit and this request "+
				"cannot bound how many it will use; AZ-27 refuses what cannot be bounded rather "+
				"than authorizing a guess")
		}
	}

	q := Quote{
		Amount:          decimal.Zero,
		MaxOutputSource: MaxOutputNotApplicable,
	}

	choices := in.Units.Choices
	if choices <= 0 {
		choices = 1
	}
	q.ChoicesPricedCount = choices

	if in.Dialect == DialectTranscription {
		return computeTranscription(in, lines, q)
	}
	if in.Dialect == DialectWebTools {
		return computeWebTools(in, lines, q)
	}
	if in.Dialect == DialectImages {
		if in.Units.Images <= 0 {
			return unboundable(in, "an image request must declare how many images it may produce; "+
				"an unbounded count is an unbounded cost")
		}
		q.ImagesPricedCount = in.Units.Images
	} else {
		bound := boundOutput(in)
		if !bound.OK {
			return unboundable(in, bound.Why)
		}
		q.EffectiveMaxOutputTokens = bound.Tokens
		q.MaxOutputSource = bound.Source
		q.MustApplyMaxOutputTokens = bound.MustSend
		q.ClampedMaxOutputTokens = bound.Clamped
	}

	inflatedInput, ok := inflateInput(in, safetyBP)
	if !ok {
		return unboundable(in, fmt.Sprintf(
			"the input reserve (estimate %d tokens, opaque body %d bytes, safety margin %d basis points) "+
				"cannot be represented as a non-negative 64-bit token count (AZ-27)",
			in.Units.InputTokens, in.Units.InputBytes, safetyBP))
	}
	q.EffectiveInputTokens = clampInputToContext(in, inflatedInput)

	total := decimal.Zero

	inputUnits := []domainmodel.PriceUnit{
		domainmodel.Per1KPromptTokens,
		domainmodel.Per1KCacheCreationTokens,
		domainmodel.Per1KCacheCreation1hTokens,
		domainmodel.Per1KCacheReadTokens,
	}
	if in.Dialect == DialectRealtime {
		inputUnits = append(inputUnits, domainmodel.Per1KAudioInputTokens, domainmodel.Per1KAudioCacheReadTokens,
			domainmodel.Per1KImageInputTokens, domainmodel.Per1KImageCacheReadTokens)
	}
	promptRate := maxRate(lines, inputUnits...)
	total = total.Add(price.Cost(domainmodel.Per1KPromptTokens, promptRate, q.EffectiveInputTokens))
	if in.Dialect == DialectRealtime {
		rate := maxRate(lines, domainmodel.Per1KCompletionTokens, domainmodel.Per1KAudioOutputTokens)
		total = total.Add(perThousandChoices(rate, q.EffectiveMaxOutputTokens, choices))
	} else if rate, ok := lines[domainmodel.Per1KCompletionTokens]; ok && consumable[domainmodel.Per1KCompletionTokens] {
		total = total.Add(perThousandChoices(rate, q.EffectiveMaxOutputTokens, choices))
	}
	if rate, ok := lines[domainmodel.PerRequest]; ok && consumable[domainmodel.PerRequest] {
		n := in.Units.Requests
		if n <= 0 {
			n = 1
		}
		total = total.Add(price.Cost(domainmodel.PerRequest, rate, n))
	}
	if rate, ok := lines[domainmodel.PerImage]; ok && consumable[domainmodel.PerImage] {
		total = total.Add(price.Cost(domainmodel.PerImage, rate, in.Units.Images))
	}
	if rate, ok := lines[domainmodel.PerWebSearch]; ok && consumable[domainmodel.PerWebSearch] {
		total = total.Add(price.Cost(domainmodel.PerWebSearch, rate, in.Units.WebSearches))
	}
	if rate, ok := lines[domainmodel.PerInternalReasoning]; ok && consumable[domainmodel.PerInternalReasoning] {
		total = total.Add(price.Cost(domainmodel.PerInternalReasoning, rate, *in.Units.ReasoningUnits))
	}

	q.Amount = atCanonicalScale(total)

	if q.Amount.GreaterThan(maxRepresentableAmount) {
		return unboundable(in, fmt.Sprintf(
			"this request's ceiling is %s, which exceeds the largest amount the billing wire "+
				"can carry (%s at the canonical numeric(24,%d) scale); an amount that cannot be "+
				"represented cannot bound anything, so AZ-27 refuses it rather than authorizing "+
				"a figure the hold cannot store",
			q.Amount.String(), maxRepresentableAmount.String(), Scale))
	}

	if q.Amount.IsZero() {
		q.Outcome = OutcomeFree
	} else {
		q.Outcome = OutcomePriced
	}
	q.raiseHold(in.HoldFloor)

	q.pricedUnits = Units{
		InputTokens:    inflatedInput,
		Choices:        choices,
		Images:         q.ImagesPricedCount,
		Requests:       in.Units.Requests,
		WebSearches:    in.Units.WebSearches,
		ReasoningUnits: in.Units.ReasoningUnits,
	}
	if q.EffectiveMaxOutputTokens > 0 {
		v := q.EffectiveMaxOutputTokens
		q.pricedUnits.MaxOutputTokens = &v
	}

	if q.Amount.GreaterThan(maxSettleableAmount) {
		return unboundable(in, fmt.Sprintf(
			"the computed ceiling of %s exceeds the largest amount a settlement can "+
				"represent (%s); authorizing it would create a hold that no settlement and "+
				"no finalizer could ever resolve", q.Amount, maxSettleableAmount))
	}

	q.PricingVersion = PricingVersionOf(in.Catalog.Lines)
	q.Snapshot = snapshotOf(in, safetyBP, q)
	return q
}

var maxSettleableAmount = decimal.NewFromInt(math.MaxInt64).Div(decimal.New(1, 12))

func (q *Quote) raiseHold(floor decimal.Decimal) {
	if q.Outcome == OutcomeUnboundable || !floor.GreaterThan(q.Amount) {
		return
	}
	q.HoldRaisedFrom = q.Amount
	q.HoldRaised = true
	q.Amount = atCanonicalScale(floor)
	q.Outcome = OutcomePriced
}

func MaxSettleableAmount() decimal.Decimal { return maxSettleableAmount }

type outputBound struct {
	Tokens   int64
	Source   MaxOutputSource
	MustSend bool
	Clamped  bool
	OK       bool
	Why      string
}

func boundOutput(in Input) outputBound {
	catalogCap := in.Catalog.MaxCompletionTokens

	if in.Units.MaxOutputTokens != nil && *in.Units.MaxOutputTokens > 0 {
		bound := *in.Units.MaxOutputTokens
		if catalogCap > 0 && bound > catalogCap {
			return outputBound{Tokens: catalogCap, Source: MaxOutputFromCatalogCap,
				MustSend: true, Clamped: true, OK: true}
		}
		return outputBound{Tokens: bound, Source: MaxOutputFromRequest, OK: true}
	}

	if injected := InjectedMaxOutputTokens(in.Dialect); injected > 0 {
		bound, source := injected, MaxOutputInjectedDefault
		if catalogCap > 0 && bound > catalogCap {
			bound, source = catalogCap, MaxOutputFromCatalogCap
		}
		return outputBound{Tokens: bound, Source: source, MustSend: true, OK: true}
	}

	if catalogCap > 0 {
		return outputBound{Tokens: catalogCap, Source: MaxOutputFromCatalogCap, OK: true}
	}

	return outputBound{Source: MaxOutputNotApplicable, Why: "the request declares no output " +
		"limit, this route forwards bytes unchanged so none may be injected, and the catalog " +
		"declares no max_completion_tokens to clamp to; there is nothing left to bound the " +
		"cost with (AZ-27)"}
}

func inflateInput(in Input, safetyBP int64) (int64, bool) {
	tokens := in.Units.InputTokens
	if tokens < 0 {
		tokens = 0
	}
	if in.Units.InputBytes < 0 {
		return 0, false
	}
	if in.Units.InputBytes > 0 {
		envelope := in.Config.inputEnvelopeTokens(in.Units.InputBytes)
		if envelope < 0 {
			return 0, false
		}
		tokens = max(tokens, in.Units.InputBytes)
		if tokens > math.MaxInt64-envelope {
			return 0, false
		}
		tokens += envelope
	}
	if safetyBP <= 0 {
		return tokens, true
	}
	if tokens == 0 {
		return 0, true
	}

	margin := decimal.NewFromInt(tokens).
		Mul(decimal.NewFromInt(safetyBP)).
		Shift(-4).
		Ceil()
	if margin.GreaterThan(decimal.NewFromInt(math.MaxInt64 - tokens)) {
		return 0, false
	}
	return tokens + margin.IntPart(), true
}

func clampInputToContext(in Input, inflated int64) int64 {
	if in.Catalog.ContextLength > 0 && inflated > in.Catalog.ContextLength {
		return in.Catalog.ContextLength
	}
	return inflated
}

func missingRequiredUnits(in Input, lines map[domainmodel.PriceUnit]domainmodel.MicroUSD) []string {
	has := func(units ...domainmodel.PriceUnit) bool {
		for _, u := range units {
			if _, ok := lines[u]; ok {
				return true
			}
		}
		return false
	}

	var missing []string
	switch in.Dialect {
	case DialectWebTools:
		if !has(domainmodel.PerWebSearch, domainmodel.PerRequest) {
			missing = append(missing, string(domainmodel.PerWebSearch)+" or "+string(domainmodel.PerRequest))
		}
		return missing
	case DialectTranscription:
		if !has(domainmodel.Per1KAudioInputSeconds) {
			missing = append(missing, string(domainmodel.Per1KAudioInputSeconds))
		}
		return missing
	case DialectRealtime:
		for _, u := range []domainmodel.PriceUnit{domainmodel.Per1KPromptTokens, domainmodel.Per1KCompletionTokens,
			domainmodel.Per1KAudioInputTokens, domainmodel.Per1KAudioOutputTokens} {
			if !has(u) {
				missing = append(missing, string(u))
			}
		}
		return missing
	default:
	}
	if in.Dialect == DialectImages {
		if !has(domainmodel.PerImage, domainmodel.PerRequest) {
			missing = append(missing, string(domainmodel.PerImage))
		}
		return missing
	}

	if (in.Units.InputTokens > 0 || in.Units.InputBytes > 0) && !has(
		domainmodel.Per1KPromptTokens,
		domainmodel.Per1KCacheCreationTokens,
		domainmodel.Per1KCacheCreation1hTokens,
		domainmodel.Per1KCacheReadTokens) {
		missing = append(missing, string(domainmodel.Per1KPromptTokens))
	}
	if !has(domainmodel.Per1KCompletionTokens) {
		missing = append(missing, string(domainmodel.Per1KCompletionTokens))
	}
	return missing
}

func collapse(lines []domainmodel.PriceLine) (map[domainmodel.PriceUnit]domainmodel.MicroUSD, string) {
	out := map[domainmodel.PriceUnit]domainmodel.MicroUSD{}
	for _, l := range lines {
		if refusal := domainmodel.PriceLineRefusal(l); refusal != "" {
			return nil, refusal
		}
		out[l.Unit], _ = price.Line(lines, l.Unit)
	}
	return out, ""
}

func maxRate(lines map[domainmodel.PriceUnit]domainmodel.MicroUSD, units ...domainmodel.PriceUnit) domainmodel.MicroUSD {
	var best domainmodel.MicroUSD
	for _, u := range units {
		best = max(best, lines[u])
	}
	return best
}

func atCanonicalScale(d decimal.Decimal) decimal.Decimal {
	rounded, err := decimal.NewFromString(d.RoundCeil(Scale).StringFixed(Scale))
	if err != nil {
		return d.RoundCeil(Scale)
	}
	return rounded
}

func perThousandChoices(microPer1K domainmodel.MicroUSD, tokens, choices int64) decimal.Decimal {
	if tokens <= 0 || choices <= 0 {
		return decimal.Zero
	}
	return price.Cost(domainmodel.Per1KCompletionTokens, microPer1K, tokens).Mul(decimal.NewFromInt(choices))
}

func unboundable(in Input, problem string) Quote {
	return Quote{
		Outcome:         OutcomeUnboundable,
		Amount:          decimal.Zero,
		PricingVersion:  PricingVersionOf(in.Catalog.Lines),
		MaxOutputSource: MaxOutputNotApplicable,
		Problem:         problem,
	}
}

func PricingVersionOf(lines []domainmodel.PriceLine) string {
	return "pv1-" + domainmodel.PricingHash(lines)
}

type lineDTO struct {
	Unit     string `json:"unit"`
	Amount   int64  `json:"amount_micro_usd"`
	Currency string `json:"currency"`
}

func canonicalLines(lines []domainmodel.PriceLine) []lineDTO {
	out := make([]lineDTO, 0, len(lines))
	for _, l := range lines {
		cur := l.Currency
		if cur == "" {
			cur = "USD"
		}
		out = append(out, lineDTO{Unit: string(l.Unit), Amount: int64(l.Amount), Currency: cur})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Unit != out[j].Unit {
			return out[i].Unit < out[j].Unit
		}
		if out[i].Amount != out[j].Amount {
			return out[i].Amount < out[j].Amount
		}
		return out[i].Currency < out[j].Currency
	})
	return out
}

const snapshotVersion = 1

type snapshotDTO struct {
	Version        int       `json:"v"`
	PricingVersion string    `json:"pricing_version"`
	Lines          []lineDTO `json:"lines"`
	Bound          boundDTO  `json:"bound"`
	Amount         string    `json:"amount"`
	Outcome        string    `json:"outcome"`
	ServingAmount  string    `json:"serving_amount,omitempty"`
	PriceRef       *PriceRef `json:"price_ref,omitempty"`
}

type boundDTO struct {
	Dialect             string `json:"dialect"`
	InputBytes          int64  `json:"input_bytes,omitempty"`
	InputEnvelopeTokens int64  `json:"input_envelope_tokens,omitempty"`
	InputTokensEstimate int64  `json:"input_tokens_estimate"`
	InputTokensPriced   int64  `json:"input_tokens_priced"`
	InputSafetyBP       int64  `json:"input_safety_basis_points"`
	ContextLength       int64  `json:"context_length,omitempty"`
	MaxOutputTokens     int64  `json:"max_output_tokens"`
	MaxOutputSource     string `json:"max_output_source"`
	MaxOutputClamped    bool   `json:"max_output_clamped"`
	CatalogMaxOutput    int64  `json:"catalog_max_completion_tokens,omitempty"`
	Images              int64  `json:"images,omitempty"`
	Choices             int64  `json:"choices"`
	Requests            int64  `json:"requests"`
	WebSearches         int64  `json:"web_searches,omitempty"`
	ReasoningUnits      *int64 `json:"reasoning_units,omitempty"`
	AudioInputSeconds   int64  `json:"audio_input_seconds,omitempty"`
}

func snapshotOf(in Input, safetyBP int64, q Quote) []byte {
	requests := in.Units.Requests
	if requests <= 0 {
		requests = 1
	}
	snap := snapshotDTO{
		Version:        snapshotVersion,
		PricingVersion: q.PricingVersion,
		Lines:          canonicalLines(in.Catalog.Lines),
		Bound: boundDTO{
			Dialect:             string(in.Dialect),
			InputBytes:          in.Units.InputBytes,
			InputEnvelopeTokens: in.Config.inputEnvelopeTokens(in.Units.InputBytes),
			InputTokensEstimate: in.Units.InputTokens,
			InputTokensPriced:   q.EffectiveInputTokens,
			InputSafetyBP:       safetyBP,
			ContextLength:       in.Catalog.ContextLength,
			MaxOutputTokens:     q.EffectiveMaxOutputTokens,
			MaxOutputSource:     string(q.MaxOutputSource),
			MaxOutputClamped:    q.ClampedMaxOutputTokens,
			CatalogMaxOutput:    in.Catalog.MaxCompletionTokens,
			Images:              q.ImagesPricedCount,
			Choices:             q.ChoicesPricedCount,
			Requests:            requests,
			WebSearches:         in.Units.WebSearches,
			ReasoningUnits:      in.Units.ReasoningUnits,
			AudioInputSeconds:   in.Units.AudioInputSeconds,
		},
		Amount:   q.Amount.StringFixed(Scale),
		Outcome:  string(q.Outcome),
		PriceRef: in.Ref,
	}
	if q.HoldRaised {
		snap.ServingAmount = q.HoldRaisedFrom.StringFixed(Scale)
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return raw
}
