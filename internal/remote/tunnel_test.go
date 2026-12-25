package remote

import "testing"

func TestParseTunnel(t *testing.T) {
	for spec, want := range map[string]Tunnel{
		"3306":          {"127.0.0.1:3306", "127.0.0.1:3306"},
		"13306:3306":    {"127.0.0.1:13306", "127.0.0.1:3306"},
		"13306:db:3306": {"127.0.0.1:13306", "db:3306"},
		"3000:[::1]:80": {"127.0.0.1:3000", "[::1]:80"},
	} {
		if got, err := ParseTunnel(spec); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", spec, got, err)
		}
	}
	for _, spec := range []string{"0", "65536", "invalid", "80::3306", "80:0", "80:db:bad"} {
		if _, err := ParseTunnel(spec); err == nil {
			t.Errorf("accepted %q", spec)
		}
	}
}
