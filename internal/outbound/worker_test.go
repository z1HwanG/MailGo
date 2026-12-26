package outbound

import "testing"

func TestNormalizeAddress(t *testing.T) {
	cases := map[string]string{
		"Alice <Alice@Example.com>":         "alice@example.com",
		`"ryan wong" <z1hwang@foxmail.com>`: "z1hwang@foxmail.com",
		"<mail@z1.cn.eu.org>":               "mail@z1.cn.eu.org",
		" bob@example.net ":                 "bob@example.net",
	}
	for in, want := range cases {
		got, err := normalizeAddress(in)
		if err != nil || got != want {
			t.Errorf("normalizeAddress(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "not-an-address", "a b@example.com"} {
		if _, err := normalizeAddress(bad); err == nil {
			t.Errorf("normalizeAddress(%q) should fail", bad)
		}
	}
}
