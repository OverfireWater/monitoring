package httpapi_test

import (
	"testing"

	"monitoring/backend/internal/httpapi"
)

func TestMaskIP(t *testing.T) {
	cases := []struct{ in, want string }{
		{"192.168.1.10", "192.168.*.*"},
		{"203.0.113.11", "203.0.*.*"},
		{"10.0.0.7", "10.0.*.*"},
		{"::1", "0000:0000::/32"},
		{"2001:db8::1", "2001:0db8::/32"},
		{"", "-"},
		{"not-an-ip", "invalid"},
	}
	for _, c := range cases {
		if got := httpapi.MaskIP(c.in); got != c.want {
			t.Fatalf("MaskIP(%q)=%q，期望 %q", c.in, got, c.want)
		}
	}
}

func TestValidForwardedFor(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", true},
		{"203.0.113.1", true},
		{"203.0.113.1, 198.51.100.2", true},
		{"2001:db8::1", true},
		{"999.1.1.1", false},
		{"203.0.113.1, bad", false},
		{"not-an-ip", false},
	}
	for _, c := range cases {
		if got := httpapi.ValidForwardedFor(c.in); got != c.want {
			t.Fatalf("ValidForwardedFor(%q)=%v，期望 %v", c.in, got, c.want)
		}
	}
}
