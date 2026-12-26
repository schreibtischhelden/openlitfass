package commands

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"openlitfass/backend/internal/addresses"
)

func TestAddressIndex(t *testing.T) {
	t.Parallel()
	const house = `{"geometry":{"coordinates":[13.4,52.5]},"properties":{"addr:street":"Musterstraße","addr:housenumber":"4","addr:postcode":"99999"}}`
	path := filepath.Join(t.TempDir(), "addresses.json")
	var stdout, stderr bytes.Buffer

	code := AddressIndex([]string{"-out", path}, strings.NewReader(house), &stdout, &stderr)

	if code != 0 || !strings.Contains(stdout.String(), "1 streets, 1 house numbers") {
		t.Errorf("code %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
	x, err := addresses.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Find("Musterstraße 4, 99999 Musterstadt"); err != nil {
		t.Error("the written index does not find the house")
	}
	if code := AddressIndex([]string{"-out", path}, strings.NewReader(""), &stdout, &stderr); code != 1 || stderr.Len() == 0 {
		t.Errorf("without data: code %d, stderr %q", code, &stderr)
	}
}
