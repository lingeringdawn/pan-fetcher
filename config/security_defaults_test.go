package config

import "testing"

func TestServerDomainDefaultsToLoopback(t *testing.T) {
	cfg := Resolve(CLIParams{}, nil, "", nil)
	if cfg.Server.Domain != "127.0.0.1" {
		t.Fatalf("default bind domain = %q, want 127.0.0.1", cfg.Server.Domain)
	}

	cfg = Resolve(CLIParams{Domain: "0.0.0.0", DomainSet: true}, nil, "", nil)
	if cfg.Server.Domain != "0.0.0.0" {
		t.Errorf("explicit CLI domain = %q, want 0.0.0.0", cfg.Server.Domain)
	}

	tomlCfg := &TOMLConfig{}
	tomlCfg.Server.Domain = "192.0.2.10"
	cfg = Resolve(CLIParams{}, tomlCfg, "", nil)
	if cfg.Server.Domain != "192.0.2.10" {
		t.Errorf("TOML domain = %q, want 192.0.2.10", cfg.Server.Domain)
	}
}
