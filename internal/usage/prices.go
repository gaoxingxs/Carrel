package usage

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
)

// Rates are USD per million tokens, matched by exact model identity. No
// network lookup or fuzzy model alias can silently invent a billable price.
type Rate struct{ Input, Output, CacheRead, CacheWrite float64 }
type Prices map[string]Rate

func (r Rate) Valid() bool {
	for _, v := range []float64{r.Input, r.Output, r.CacheRead, r.CacheWrite} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1e6 {
			return false
		}
	}
	return true
}
func (r Rate) Cost(t Tokens) float64 {
	return (float64(t.Input)*r.Input + float64(t.Output)*r.Output + float64(t.CacheRead)*r.CacheRead + float64(t.CacheWrite)*r.CacheWrite) / 1e6
}
func ReadPrices(path string) (Prices, error) {
	p := Prices{}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(b, &p); err != nil {
		return Prices{}, err
	}
	if p == nil {
		p = Prices{}
	}
	for _, r := range p {
		if !r.Valid() {
			return Prices{}, errors.New("invalid model price")
		}
	}
	return p, nil
}
func WritePrices(path string, p Prices) error {
	for _, r := range p {
		if !r.Valid() {
			return errors.New("invalid model price")
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "prices-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Price returns a new slice so a UI snapshot never shares mutable storage
// with a worker. Explicit local rates override a CLI's own estimate.
func Price(events []Event, prices Prices) []Event {
	priced := append([]Event(nil), events...)
	for j := range priced {
		if r, ok := prices[priced[j].Model]; ok {
			priced[j].Cost = r.Cost(priced[j].Tokens)
			priced[j].HasCost = true
		}
	}
	return priced
}
