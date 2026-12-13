package config

import (
	"testing"
	"time"
)

func TestShutdownGrace(t *testing.T) {
	for _, tc := range []struct {
		env  string
		want time.Duration
	}{
		{"", 8 * time.Second},    // default: muat di bawah `docker stop` 10 detik
		{"60", 60 * time.Second}, // dinaikkan bersama stop_grace_period
		{"0", 0},                 // 0 = kiriman langsung dihentikan saat shutdown
		{"-5", 0},
		{"abc", 8 * time.Second},
	} {
		t.Setenv("SHUTDOWN_GRACE_SEC", tc.env)
		if got := Load().ShutdownGrace; got != tc.want {
			t.Errorf("SHUTDOWN_GRACE_SEC=%q: %v, mau %v", tc.env, got, tc.want)
		}
	}
}
