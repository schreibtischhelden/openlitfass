package config

import (
	"strings"
	"testing"
)

func TestValidateAuthEnv(t *testing.T) {
	tests := []struct {
		name, env, url, wantErr string
	}{
		{"none", "", "http://musterstadt.test/feed", ""},
		{"valid", "OL_AUTH_VERANSTALTER_2", "https://musterstadt.test/feed", ""},
		{"other variable", "GITHUB_TOKEN", "https://musterstadt.test/feed", "must start with OL_AUTH_"},
		{"prefix only", "OL_AUTH_", "https://musterstadt.test/feed", "must start with OL_AUTH_"},
		{"lower case", "OL_AUTH_veranstalter", "https://musterstadt.test/feed", "must start with OL_AUTH_"},
		{"http url", "OL_AUTH_X", "http://musterstadt.test/feed", "only sent over https"},
		{"no url", "OL_AUTH_X", "", "only sent over https"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			err := ValidateAuthEnv(tt.env, tt.url)

			// Assert
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}
