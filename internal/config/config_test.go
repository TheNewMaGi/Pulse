package config

import "testing"

func TestAddress(t *testing.T) {
	cases := []struct {
		bind string
		port int
		want string
		bad  bool
	}{
		{"0.0.0.0:8080", 0, "0.0.0.0:8080", false},
		{"0.0.0.0", 8090, "0.0.0.0:8090", false},
		{"127.0.0.1:9000", 8090, "127.0.0.1:8090", false},
		{" 0.0.0.0 ", 8090, "0.0.0.0:8090", false},
		{"::", 8090, "[::]:8090", false},
		{"0.0.0.0", 0, "", true},
		{"0.0.0.0", 70000, "", true},
	}
	for _, c := range cases {
		cfg := Default()
		cfg.Bind = c.bind
		cfg.Port = c.port
		cfg.PasswordHash = "x"
		err := cfg.check()
		if c.bad {
			if err == nil {
				t.Fatalf("bind=%q port=%d: want an error, got %q", c.bind, c.port, cfg.Bind)
			}
			continue
		}
		if err != nil {
			t.Fatalf("bind=%q port=%d: %v", c.bind, c.port, err)
		}
		if cfg.Bind != c.want {
			t.Fatalf("bind=%q port=%d: got %q, want %q", c.bind, c.port, cfg.Bind, c.want)
		}
	}
}

func TestAlertLimits(t *testing.T) {
	base := Default()
	base.PasswordHash = "x"
	if err := base.check(); err != nil {
		t.Fatalf("default config: %v", err)
	}
	if base.Alerts.CooldownMinutes != 30 {
		t.Fatalf("cooldown = %d, want 30", base.Alerts.CooldownMinutes)
	}

	bad := Default()
	bad.PasswordHash = "x"
	bad.Alerts.CPUPercent = 120
	if err := bad.check(); err == nil {
		t.Fatal("a limit above 100 must fail")
	}
}
