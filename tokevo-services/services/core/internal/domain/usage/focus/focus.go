package focus

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/tokenusage"
)

const (
	Version = "1.5"

	ServiceProviderName = "Tokevo"
	ServiceName         = "Tokevo Inference"
	Currency            = "USD"
	UnitTokens          = "Tokens"
	UnitMillionTokens   = "1000000 Tokens"
	UnitRequests        = "Requests"
	UnitRecordedCost    = "US Dollars"
)

type Input struct {
	Day time.Time

	OrganizationPublicID string
	OrganizationName     string

	TeamID   int64
	TeamName string

	APIKeyID       string
	Model          string
	Provider       string
	OwnProviderKey bool
	Labels         []string

	Tokens       tokenusage.Tokens
	RequestCount int64
	Cost         decimal.Decimal
	Price        *tokenusage.ModelPrice
}

type Row struct {
	BillingAccountID, BillingAccountName, BillingAccountType string
	BillingPeriodStart, BillingPeriodEnd                     time.Time
	ChargePeriodStart, ChargePeriodEnd                       time.Time
	BilledCost, ListCost                                     decimal.Decimal
	ChargeDescription                                        string
	ConsumedQuantity                                         decimal.Decimal
	ConsumedUnit                                             string
	PricingQuantity                                          decimal.Decimal
	PricingUnit                                              string
	ListUnitPrice                                            decimal.Decimal
	HostProviderName, InvoiceIssuerName                      string
	ResourceID, SubAccountID, SubAccountName                 string
	SkuID, SkuMeter, SkuPriceID, SkuPriceDetails             string
	CredentialID, Tags                                       string
	RequestCount                                             string
}

type column struct {
	name  string
	kind  int
	value func(Row) string
}

const (
	plain = iota
	freeText
	jsonValue
)

func fixed(value string) func(Row) string { return func(Row) string { return value } }

func moment(at func(Row) time.Time) func(Row) string {
	return func(r Row) string { return at(r).Format(time.RFC3339) }
}

func amount(of func(Row) decimal.Decimal) func(Row) string {
	return func(r Row) string { return of(r).String() }
}

func whenSet(of func(Row) string, value string) func(Row) string {
	return func(r Row) string {
		if of(r) == "" {
			return ""
		}
		return value
	}
}

var (
	billed       = amount(func(r Row) decimal.Decimal { return r.BilledCost })
	list         = amount(func(r Row) decimal.Decimal { return r.ListCost })
	unitPrice    = amount(func(r Row) decimal.Decimal { return r.ListUnitPrice })
	resource     = func(r Row) string { return r.ResourceID }
	subAccount   = func(r Row) string { return r.SubAccountID }
	credentialID = func(r Row) string { return r.CredentialID }
)

var columns = []column{
	{"BillingAccountId", plain, func(r Row) string { return r.BillingAccountID }},
	{"BillingAccountName", freeText, func(r Row) string { return r.BillingAccountName }},
	{"BillingAccountType", plain, func(r Row) string { return r.BillingAccountType }},
	{"BillingCurrency", plain, fixed(Currency)},
	{"BillingPeriodStart", plain, moment(func(r Row) time.Time { return r.BillingPeriodStart })},
	{"BillingPeriodEnd", plain, moment(func(r Row) time.Time { return r.BillingPeriodEnd })},
	{"BilledCost", plain, billed},
	{"EffectiveCost", plain, billed},
	{"ListCost", plain, list},
	{"ContractedCost", plain, list},
	{"ChargeCategory", plain, fixed("Usage")},
	{"ChargeClass", plain, fixed("")},
	{"ChargeDescription", freeText, func(r Row) string { return r.ChargeDescription }},
	{"ChargeFrequency", plain, fixed("Usage-Based")},
	{"ChargePeriodStart", plain, moment(func(r Row) time.Time { return r.ChargePeriodStart })},
	{"ChargePeriodEnd", plain, moment(func(r Row) time.Time { return r.ChargePeriodEnd })},
	{"ConsumedQuantity", plain, amount(func(r Row) decimal.Decimal { return r.ConsumedQuantity })},
	{"ConsumedUnit", plain, func(r Row) string { return r.ConsumedUnit }},
	{"PricingQuantity", plain, amount(func(r Row) decimal.Decimal { return r.PricingQuantity })},
	{"PricingUnit", plain, func(r Row) string { return r.PricingUnit }},
	{"PricingCategory", plain, fixed("Standard")},
	{"ListUnitPrice", plain, unitPrice},
	{"ContractedUnitPrice", plain, unitPrice},
	{"ServiceProviderName", plain, fixed(ServiceProviderName)},
	{"HostProviderName", freeText, func(r Row) string { return r.HostProviderName }},
	{"InvoiceIssuerName", freeText, func(r Row) string { return r.InvoiceIssuerName }},
	{"ServiceCategory", plain, fixed("AI and Machine Learning")},
	{"ServiceSubcategory", plain, fixed("Generative AI")},
	{"ServiceName", plain, fixed(ServiceName)},
	{"ResourceId", freeText, resource},
	{"ResourceName", freeText, resource},
	{"ResourceType", plain, fixed("Model")},
	{"SubAccountId", plain, subAccount},
	{"SubAccountName", freeText, func(r Row) string { return r.SubAccountName }},
	{"SubAccountType", plain, whenSet(subAccount, "Team")},
	{"SkuId", freeText, func(r Row) string { return r.SkuID }},
	{"SkuMeter", plain, func(r Row) string { return r.SkuMeter }},
	{"SkuPriceId", freeText, func(r Row) string { return r.SkuPriceID }},
	{"SkuPriceDetails", jsonValue, func(r Row) string { return r.SkuPriceDetails }},
	{"CredentialId", plain, credentialID},
	{"PrincipalId", plain, fixed("")},
	{"RequesterDetails", jsonValue, whenSet(credentialID, `[{"key":"Credential","value":{"Type":"API Key"}}]`)},
	{"Tags", jsonValue, func(r Row) string { return r.Tags }},
	{"x_RequestCount", plain, func(r Row) string { return r.RequestCount }},
}

func Columns() []string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = c.name
	}
	return out
}

func (r Row) Record() []string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = c.value(r)
		if c.kind == freeText {
			out[i] = textCell(out[i])
		}
	}
	return out
}

func (r Row) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	separator := byte('{')
	for _, c := range columns {
		out.WriteByte(separator)
		separator = ','
		fmt.Fprintf(&out, "%q:", c.name)
		value := c.value(r)
		switch {
		case value == "":
			out.WriteString("null")
		case c.kind == jsonValue:
			out.WriteString(value)
		default:
			quoted, err := json.Marshal(value)
			if err != nil {
				return nil, err
			}
			out.Write(quoted)
		}
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func textCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func Build(inputs []Input) []Row {
	rows := make([]Row, 0, 2*len(inputs))
	for _, in := range inputs {
		rows = append(rows, in.rows()...)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if !a.ChargePeriodStart.Equal(b.ChargePeriodStart) {
			return a.ChargePeriodStart.Before(b.ChargePeriodStart)
		}
		for _, pair := range [][2]string{{a.BillingAccountID, b.BillingAccountID}, {a.SubAccountID, b.SubAccountID}, {a.ResourceID, b.ResourceID}, {a.CredentialID, b.CredentialID}} {
			if pair[0] != pair[1] {
				return pair[0] < pair[1]
			}
		}
		return false
	})
	return rows
}

type meter struct {
	sku, name string
	tokens    int
	unit      decimal.Decimal
	details   map[string]string
}

func (in Input) meters() []meter {
	if in.Price == nil {
		return nil
	}
	p := *in.Price
	fiveMinutes, oneHour := tokenusage.CacheCreationSplit(in.Tokens.CacheCreation, in.Tokens.CacheCreation1h)
	oneHourPrice := p.CacheCreationPrice
	if p.CacheCreation1hPrice != nil {
		oneHourPrice = *p.CacheCreation1hPrice
	}
	all := []meter{
		{"input", "Input Tokens", in.Tokens.Prompt, p.PromptPrice, map[string]string{"TokenDirection": "Input", "TokenCacheAction": "Uncached"}},
		{"cache-read", "Cache Read Input Tokens", in.Tokens.CacheRead, p.CacheReadPrice, map[string]string{"TokenDirection": "Input", "TokenCacheAction": "Read"}},
		{"cache-write", "Cache Write Input Tokens", fiveMinutes, p.CacheCreationPrice, map[string]string{"TokenDirection": "Input", "TokenCacheAction": "Write"}},
		{"cache-write-1h", "Cache Write Input Tokens", oneHour, oneHourPrice, map[string]string{"TokenDirection": "Input", "TokenCacheAction": "Write", "x_CacheLifetime": "1 Hour"}},
		{"output", "Output Tokens", in.Tokens.Completion, p.CompletionPrice, map[string]string{"TokenDirection": "Output"}},
	}
	used := all[:0]
	for _, m := range all {
		if m.tokens > 0 {
			used = append(used, m)
		}
	}
	return used
}

func (in Input) rows() []Row {
	base := in.base()
	million := decimal.NewFromInt(1_000_000)
	rows := []Row{}
	total, largest := decimal.Zero, 0
	for _, m := range in.meters() {
		row := base
		row.ConsumedQuantity, row.ConsumedUnit = decimal.NewFromInt(int64(m.tokens)), UnitTokens
		row.PricingQuantity, row.PricingUnit = row.ConsumedQuantity.Div(million), UnitMillionTokens
		row.ListUnitPrice = m.unit.Mul(million)
		row.ListCost = row.ListUnitPrice.Mul(row.PricingQuantity)
		row.BilledCost = row.ListCost
		row.SkuID, row.SkuMeter = in.Model+":"+m.sku, m.name
		row.SkuPriceID = row.SkuID + "@" + row.ListUnitPrice.String()
		m.details["ModelId"] = in.Model
		row.SkuPriceDetails = object(m.details)
		row.ChargeDescription = fmt.Sprintf("%s, %s via %s", m.name, in.Model, base.HostProviderName)
		rows = append(rows, row)
		total = total.Add(row.ListCost)
		if row.ListCost.GreaterThan(rows[largest].ListCost) {
			largest = len(rows) - 1
		}
	}
	if len(rows) == 0 {
		rows = append(rows, in.recordedCost(base))
	} else {
		rows[largest].BilledCost = rows[largest].BilledCost.Add(in.Cost.Sub(total))
	}
	rows[0].RequestCount = fmt.Sprint(in.RequestCount)
	return rows
}

func (in Input) recordedCost(row Row) Row {
	t := in.Tokens
	row.ConsumedQuantity, row.ConsumedUnit = decimal.NewFromInt(int64(t.Prompt)+int64(t.Completion)+int64(t.CacheRead)+int64(t.CacheCreation)), UnitTokens
	if row.ConsumedQuantity.IsZero() {
		row.ConsumedQuantity, row.ConsumedUnit = decimal.NewFromInt(in.RequestCount), UnitRequests
	}
	row.PricingQuantity, row.PricingUnit, row.ListUnitPrice = in.Cost, UnitRecordedCost, decimal.NewFromInt(1)
	row.BilledCost, row.ListCost = in.Cost, in.Cost
	row.SkuID, row.SkuMeter = in.Model+":usage", "Model Usage"
	row.SkuPriceID = row.SkuID
	row.SkuPriceDetails = object(map[string]string{"ModelId": in.Model})
	row.ChargeDescription = fmt.Sprintf("Model usage at its recorded cost, %s via %s", in.Model, row.HostProviderName)
	return row
}

func (in Input) base() Row {
	day := in.Day.UTC().Truncate(24 * time.Hour)
	month := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	row := Row{
		BillingAccountID: in.OrganizationPublicID, BillingAccountName: in.OrganizationName, BillingAccountType: "Organization",
		BillingPeriodStart: month, BillingPeriodEnd: month.AddDate(0, 1, 0),
		ChargePeriodStart: day, ChargePeriodEnd: day.Add(24 * time.Hour),
		HostProviderName: in.Provider, InvoiceIssuerName: ServiceProviderName,
		ResourceID: in.Model, CredentialID: in.APIKeyID,
	}
	if row.BillingAccountID == "" {
		row.BillingAccountID, row.BillingAccountName, row.BillingAccountType = "unattributed", "Unattributed (no organization)", "Unattributed"
	}
	if row.HostProviderName == "" {
		row.HostProviderName = ServiceProviderName
	}
	if in.OwnProviderKey {
		row.InvoiceIssuerName = row.HostProviderName
	}
	if in.TeamID > 0 {
		row.SubAccountID, row.SubAccountName = fmt.Sprintf("team_%d", in.TeamID), in.TeamName
	}
	if len(in.Labels) > 0 {
		labels := make(map[string]bool, len(in.Labels))
		for _, label := range in.Labels {
			labels[label] = true
		}
		row.Tags = object(labels)
	}
	return row
}

func object[V any](values map[string]V) string {
	out, _ := json.Marshal(values)
	return string(out)
}

func WriteCSV(w io.Writer, rows []Row) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(Columns()); err != nil {
		return err
	}
	for _, r := range rows {
		if err := cw.Write(r.Record()); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func Filename(start, end time.Time, ext string) string {
	return fmt.Sprintf("tokevo-focus-%s_%s.%s",
		start.UTC().Format("2006-01-02"),
		end.UTC().Add(-time.Second).Format("2006-01-02"),
		strings.TrimPrefix(ext, "."))
}
