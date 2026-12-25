package site

import (
	"path/filepath"
	"testing"

	"openlitfass/backend/internal/i18n"
	"openlitfass/backend/internal/model"
)

func TestPriceTextInBothLanguages(t *testing.T) {
	english, err := i18n.Load(filepath.Join("..", "..", "..", "web"), "en")
	if err != nil {
		t.Fatal(err)
	}
	f := func(v float64) *float64 { return &v }
	for name, tt := range map[string]struct {
		price  model.Price
		en, de string
	}{
		"free":   {model.Price{Free: true}, "Free", "Kostenlos"},
		"whole":  {model.Price{Amount: f(12)}, "€12", "12 €"},
		"cents":  {model.Price{Amount: f(12.5)}, "€12.50", "12,50 €"},
		"labels": {model.Price{Advance: f(11.34), Door: f(15)}, "Advance €11.34 · Door €15", "VVK 11,34 € · AK 15 €"},
	} {
		if got := priceText(tt.price, english); got != tt.en {
			t.Errorf("%s: English %q, want %q", name, got, tt.en)
		}
		if got := priceText(tt.price, german); got != tt.de {
			t.Errorf("%s: German %q, want %q", name, got, tt.de)
		}
	}
}
