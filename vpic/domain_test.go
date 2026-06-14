package vpic

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring (mint, body, resolve), which need no network.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "vpic" {
		t.Errorf("Scheme = %q, want vpic", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "vpic" {
		t.Errorf("Identity.Binary = %q, want vpic", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in      string
		wantTyp string
		wantID  string
	}{
		// Valid 17-char VIN (no I,O,Q)
		{"1FTFW1ET5DFA62984", "vin", "1FTFW1ET5DFA62984"},
		// lowercase VIN should be uppercased
		{"1ftfw1et5dfa62984", "vin", "1FTFW1ET5DFA62984"},
		// Make names
		{"ford", "make", "ford"},
		{"TOYOTA", "make", "toyota"},
		{"General Motors", "make", "general motors"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil {
			t.Errorf("Classify(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if typ != tc.wantTyp || id != tc.wantID {
			t.Errorf("Classify(%q) = (%q, %q), want (%q, %q)",
				tc.in, typ, id, tc.wantTyp, tc.wantID)
		}
	}
}

func TestLocate(t *testing.T) {
	cases := []struct {
		typ  string
		id   string
		want string
	}{
		{"vin", "1FTFW1ET5DFA62984", "https://" + Host + "/decoder/vehicle/index/1FTFW1ET5DFA62984"},
		{"make", "ford", BaseURL + "/api/vehicles/GetAllMakes?format=json"},
	}
	for _, tc := range cases {
		got, err := Domain{}.Locate(tc.typ, tc.id)
		if err != nil {
			t.Errorf("Locate(%q, %q) unexpected error: %v", tc.typ, tc.id, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Locate(%q, %q) = %q, want %q", tc.typ, tc.id, got, tc.want)
		}
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("Locate with unknown type should return error")
	}
}

func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	v := &VINDecode{VIN: "1FTFW1ET5DFA62984", Make: "FORD", Model: "F-150", ModelYear: "2013"}
	u, err := h.Mint(v)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if want := "vpic://vin/1FTFW1ET5DFA62984"; u.String() != want {
		t.Errorf("Mint = %q, want %q", u.String(), want)
	}
}
