package model

import (
	"encoding/json"
	"testing"
)

func TestPriceNormalize(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{`{"free":false,"amount":null}`, `{"free":false,"amount":null}`},
		{`{"free":true,"amount":5,"advance":3}`, `{"free":true,"amount":null}`},
		{`{"free":false,"amount":12}`, `{"free":false,"amount":12}`},
		{`{"free":false,"amount":12,"advance":10,"door":14}`, `{"free":false,"amount":null,"advance":10,"door":14}`},
		{`{"free":false,"amount":null,"advance":11.34,"door":0}`, `{"free":false,"amount":null,"advance":11.34}`},
		{`{"free":false,"amount":null,"advance":0,"door":0}`, `{"free":true,"amount":null}`},
		{`{"free":false,"amount":null,"door":-1}`, `{"free":false,"amount":null}`},
	}
	for _, tt := range tests {
		// Arrange
		var p Price
		if err := json.Unmarshal([]byte(tt.in), &p); err != nil {
			t.Fatal(err)
		}

		// Act
		b, err := json.Marshal(p.Normalize())

		// Assert
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != tt.want {
			t.Errorf("Normalize(%s) = %s, want %s", tt.in, b, tt.want)
		}
	}
}
