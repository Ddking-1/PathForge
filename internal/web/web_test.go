package web

import (
	"net/http/httptest"
	"testing"
)

func TestIsLoopback(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:54321", true},
		{"[::1]:8080", true},
		{"192.168.1.20:1234", false},
		{"10.0.0.5:80", false},
		{"", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "http://127.0.0.1/api/state", nil)
		r.RemoteAddr = c.addr
		if got := isLoopback(r); got != c.want {
			t.Errorf("%q: %v, várt: %v", c.addr, got, c.want)
		}
	}
}
