package utils

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRepairDoubleEncodedUTF8(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "ascii untouched", in: "Berlin, Germany", want: "Berlin, Germany"},
		{name: "german umlaut", in: "MÃ¼nchen", want: "München"},
		{name: "already correct", in: "München", want: "München"},
		{name: "double mis-decode", in: "MÃƒÂ¼nchen", want: "München"},
		{name: "cp1252 range apostrophe", in: "Cologne â€“ hybrid", want: "Cologne – hybrid"},
		{name: "multiple accents", in: "ZÃ¼rich, Ã–sterreich, EspaÃ±a", want: "Zürich, Österreich, España"},
		{name: "correct accents untouched", in: "Zürich, Österreich, España", want: "Zürich, Österreich, España"},
		{name: "non latin untouched", in: "東京, 日本", want: "東京, 日本"},
		{name: "mixed scripts repaired", in: "MÃ¼nchen / 東京", want: "München / 東京"},
		{name: "remote marker", in: "Remote (Europe)", want: "Remote (Europe)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RepairDoubleEncodedUTF8(tc.in); got != tc.want {
				t.Fatalf("RepairDoubleEncodedUTF8(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRepairDoubleEncodedUTF8_idempotent(t *testing.T) {
	for _, in := range []string{"MÃ¼nchen", "München", "Berlin", "東京"} {
		once := RepairDoubleEncodedUTF8(in)
		if twice := RepairDoubleEncodedUTF8(once); twice != once {
			t.Fatalf("second pass over %q changed %q to %q", in, once, twice)
		}
	}
}

func TestRepairDoubleEncodedUTF8_feedsHiringScope(t *testing.T) {
	r := testCountriesResolver(t)
	countries, regions, joined := ParseHiringScope(r, RepairDoubleEncodedUTF8("MÃ¼nchen, Germany"))
	if len(countries) != 1 || countries[0] != "DE" {
		t.Fatalf("countries = %v, want [DE]", countries)
	}
	if len(regions) != 0 {
		t.Fatalf("regions = %v, want none", regions)
	}
	if joined != "München, Germany" {
		t.Fatalf("joined = %q, want %q", joined, "München, Germany")
	}
}

func testCountriesResolver(t *testing.T) *CountryResolver {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	f, err := os.Open(filepath.Join(repoRoot, "data", "countries.json"))
	if err != nil {
		t.Fatalf("open countries.json: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	r, err := LoadCountryResolver(f)
	if err != nil {
		t.Fatalf("load country resolver: %v", err)
	}
	return r
}
