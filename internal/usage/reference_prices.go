package usage

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
)

// Offline copy of agy-zh-pack/data/prices.json (MIT, ncdeng). These are
// reference estimates, not verified current prices or subscription charges.
//
//go:embed antigravity_prices.json
var referencePricesJSON []byte

type referenceTier struct {
	Until time.Time
	Rate  Rate
}
type referenceModel struct {
	ID    string
	Tiers []referenceTier
}

var referenceModels, ReferencePriceDate = loadReferencePrices()

func loadReferencePrices() ([]referenceModel, string) {
	var raw struct {
		Updated string
		Models  map[string]struct{ T [][]json.RawMessage }
	}
	if json.Unmarshal(bytes.TrimPrefix(referencePricesJSON, []byte{0xef, 0xbb, 0xbf}), &raw) != nil {
		return nil, ""
	}
	pt, _ := time.LoadLocation("America/Los_Angeles")
	var models []referenceModel
	for id, m := range raw.Models {
		model := referenceModel{ID: strings.ReplaceAll(id, ".", "-")}
		for _, row := range m.T {
			if len(row) != 2 {
				continue
			}
			var until string
			_ = json.Unmarshal(row[0], &until)
			var r struct {
				Input  float64  `json:"in"`
				Output float64  `json:"out"`
				Read   float64  `json:"cache"`
				Write  *float64 `json:"cw"`
			}
			if json.Unmarshal(row[1], &r) != nil {
				continue
			}
			rate := Rate{Input: r.Input, Output: r.Output, CacheRead: r.Read, CacheWrite: r.Input}
			if r.Write != nil {
				rate.CacheWrite = *r.Write
			}
			end, _ := time.ParseInLocation("2006-01-02", until, pt)
			if rate.Valid() {
				model.Tiers = append(model.Tiers, referenceTier{end, rate})
			}
		}
		models = append(models, model)
	}
	slices.SortFunc(models, func(a, b referenceModel) int { return len(b.ID) - len(a.ID) })
	return models, raw.Updated
}

func AntigravityRate(e Event, prices Prices) (Rate, bool) {
	if r, ok := prices[e.Model]; ok {
		return r, true
	}
	name := strings.ToLower(e.Model)
	// Explicit aliases from the reference, not general fuzzy pricing.
	switch {
	case strings.Contains(name, "orchestrator-neon"):
		name = "gemini-4-neon"
	case strings.Contains(name, "orchestrator-argon"):
		name = "gemini-4-argon"
	case strings.Contains(name, "orchestrator"):
		name = "gemini-4-carbon"
	case strings.Contains(name, "flash-worker"):
		name = "gemini-4-hydrogen"
	}
	name = strings.ReplaceAll(name, ".", "-")
	for _, m := range referenceModels {
		if name != m.ID && !strings.HasPrefix(name, m.ID+"-") {
			continue
		}
		suffix := strings.TrimPrefix(name, m.ID)
		if len(suffix) > 1 && suffix[1] >= '0' && suffix[1] <= '9' {
			continue
		} // 5 is not 5.5
		for _, tier := range m.Tiers {
			if tier.Until.IsZero() || e.Time.Before(tier.Until) {
				return tier.Rate, true
			}
		}
	}
	return Rate{}, false
}
func PriceAntigravity(events []Event, prices Prices) []Event {
	out := slices.Clone(events)
	for i, e := range out {
		if r, ok := AntigravityRate(e, prices); ok {
			out[i].Cost = r.Cost(e.Tokens)
			out[i].HasCost = true
		}
	}
	return out
}
