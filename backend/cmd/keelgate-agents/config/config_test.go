package agentsConfig

import (
	"errors"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
)

func TestBaseDefaults_NoLocalRegistry(t *testing.T) {
	cfg, err := config.LoadService[Config]("cmd/keelgate-agents", "production")
	if err != nil {
		t.Fatalf("load base config: %v", err)
	}
	if cfg.Agents.SessionManagerImage != "ghcr.io/evoelsewhere/keelgate-session-manager:latest" {
		t.Errorf("sessionManagerImage = %q, want the ghcr.io default", cfg.Agents.SessionManagerImage)
	}
	if cfg.Agents.SandboxImage != "ghcr.io/evoelsewhere/keelgate-sandbox-base:latest" {
		t.Errorf("sandboxImage = %q, want the ghcr.io default", cfg.Agents.SandboxImage)
	}
	if e := cfg.Agents.Environments; e.DefaultSize != (EnvironmentSize{CPU: "2", Memory: "4Gi", Disk: "10Gi"}) || e.MaxSize != (EnvironmentSize{}) {
		t.Errorf("environments = %+v, want the documented default size and an automatic maximum", e)
	}
}

// The base values describe a runtime the driver accepts: sizes nest, the subnet pool has room, and quantities parse.
func TestBaseDefaults_RuntimeValidates(t *testing.T) {
	cfg, err := config.LoadService[Config]("cmd/keelgate-agents", "production")
	if err != nil {
		t.Fatalf("load base config: %v", err)
	}
	if err := Validate(cfg); err != nil {
		t.Fatalf("Validate(base) = %v", err)
	}
	sm := cfg.Agents.SessionManager
	if sm.Memory != 1<<30 || sm.Reservation != 1<<30 || sm.WarmReservation != 128<<20 {
		t.Errorf("session-manager sizes = %d/%d/%d, want 1Gi, 1Gi and 128Mi parsed from the YAML", sm.Memory, sm.Reservation, sm.WarmReservation)
	}
	if a := cfg.Agents.Scheduling.StartingRunAllowance; a.ClaudeCode != 220<<20 || a.Evo != 60<<20 {
		t.Errorf("allowances = %+v, want 220Mi and 440Mi parsed from the YAML", a)
	}
	if got := cfg.Agents.Scheduling.HostMemoryBudget; got != (MemoryBudget{Auto: true}) {
		t.Errorf("hostMemoryBudget = %+v, want automatic by default", got)
	}
	if got := cfg.Runtime.TenantNetworkPrefix; got != "keelgate-t-" {
		t.Errorf("tenantNetworkPrefix = %q, want keelgate-t-", got)
	}
}

func TestValidate_Landlock(t *testing.T) {
	for mode, valid := range map[string]bool{"enforce": true, "bestEffort": true, "": true, "off": false} {
		cfg := validConfig()
		cfg.Agents.SessionManager.Landlock = mode
		if err := Validate(cfg); (err == nil) != valid {
			t.Errorf("Validate(landlock=%q) error = %v, want valid %v", mode, err, valid)
		}
	}
}

// Nothing is deleted by default, and a number of days that is too small stops the start.
func TestValidate_RunRecords(t *testing.T) {
	base, err := config.LoadService[Config]("cmd/keelgate-agents", "production")
	if err != nil {
		t.Fatalf("load base config: %v", err)
	}
	if base.RunRecords.KeptDays != nil {
		t.Errorf("runRecords.keptDays = %d by default, want none", *base.RunRecords.KeptDays)
	}
	for days, valid := range map[int]bool{0: true, 7: true, 3650: true, 6: false, -1: false, 3651: false} {
		cfg := validConfig()
		cfg.RunRecords.KeptDays = &days
		if err := Validate(cfg); (err == nil) != valid {
			t.Errorf("Validate(keptDays=%d) error = %v, want valid %v", days, err, valid)
		}
	}
}

func TestValidate_Runtime(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"no network prefix": func(c *Config) { c.Runtime.TenantNetworkPrefix = "" },
		"bad subnet pool":   func(c *Config) { c.Runtime.SubnetPool = "not-a-prefix" },
		"ipv6 pool":         func(c *Config) { c.Runtime.SubnetPool = "fd00::/48" },
		"no room":           func(c *Config) { c.Runtime.SubnetBits = 16 },
		"subnet too small":  func(c *Config) { c.Runtime.SubnetBits = 30 },
		"warm above full":   func(c *Config) { c.Agents.SessionManager.WarmReservation = c.Agents.SessionManager.Reservation + 1 },
		"full above limit":  func(c *Config) { c.Agents.SessionManager.Reservation = c.Agents.SessionManager.Memory + 1 },
		"no warm":           func(c *Config) { c.Agents.SessionManager.WarmReservation = 0 },
		"negative budget":   func(c *Config) { c.Agents.Scheduling.HostMemoryBudget.Bytes = -1 },
		"bad cpu":           func(c *Config) { c.Agents.SessionManager.CPU = "lots" },
	} {
		cfg := validConfig()
		mutate(cfg)
		if err := Validate(cfg); err == nil {
			t.Errorf("%s: Validate passed, want an error", name)
		}
	}
}

// validConfig passes Validate, for tests that change one field.
func validConfig() *Config {
	cfg := &Config{}
	cfg.Runtime.TenantNetworkPrefix, cfg.Runtime.SubnetPool, cfg.Runtime.SubnetBits = "keelgate-t-", "172.30.0.0/16", 24
	cfg.Agents.SessionManager.Memory, cfg.Agents.SessionManager.Reservation, cfg.Agents.SessionManager.WarmReservation = 1<<30, 1<<30, 128<<20
	cfg.Agents.Scheduling.MinReplicas, cfg.Agents.Scheduling.MaxReplicas = 2, 10
	cfg.Agents.Scheduling.ScalerConcurrency = 4
	cfg.Agents.Scheduling.StartingRunAllowance = StartingRunAllowance{ClaudeCode: 220 << 20, Codex: 60 << 20, Evo: 60 << 20}
	return cfg
}

// maxReplicas below the floor of instances, or 0, would stop the scaler from adding one.
func TestValidate_MaxReplicas(t *testing.T) {
	for _, tc := range []struct {
		min, max int32
		valid    bool
	}{{2, 10, true}, {2, 2, true}, {0, 1, true}, {3, 2, false}, {0, 0, false}} {
		cfg := validConfig()
		cfg.Agents.Scheduling.MinReplicas, cfg.Agents.Scheduling.MaxReplicas = tc.min, tc.max
		if err := Validate(cfg); (err == nil) != tc.valid {
			t.Errorf("min %d max %d: Validate error = %v, want valid %v", tc.min, tc.max, err, tc.valid)
		}
	}
}

// A scaler concurrency below 1 would check no agent.
func TestValidate_ScalerConcurrency(t *testing.T) {
	for _, n := range []int{0, -1} {
		cfg := validConfig()
		cfg.Agents.Scheduling.ScalerConcurrency = n
		if err := Validate(cfg); !errors.Is(err, errScalerConcurrency) {
			t.Errorf("scalerConcurrency %d: Validate error = %v, want errScalerConcurrency", n, err)
		}
	}
}

// A negative idle threshold is refused, and zero turns the warm tier off.
func TestValidate_WarmAfter(t *testing.T) {
	cfg := validConfig()
	cfg.Agents.Scheduling.WarmAfterSecs = -1
	if err := Validate(cfg); !errors.Is(err, errWarmAfter) {
		t.Errorf("warmAfterSecs -1: Validate error = %v, want errWarmAfter", err)
	}
	cfg.Agents.Scheduling.WarmAfterSecs = 0
	if err := Validate(cfg); err != nil {
		t.Errorf("warmAfterSecs 0: Validate error = %v, want none", err)
	}
}

// A negative cold threshold is refused, and zero keeps every agent at its floor.
func TestValidate_ColdAfter(t *testing.T) {
	cfg := validConfig()
	cfg.Agents.Scheduling.ColdAfterSecs = -1
	if err := Validate(cfg); !errors.Is(err, errColdAfter) {
		t.Errorf("coldAfterSecs -1: Validate error = %v, want errColdAfter", err)
	}
	cfg.Agents.Scheduling.ColdAfterSecs = 0
	if err := Validate(cfg); err != nil {
		t.Errorf("coldAfterSecs 0: Validate error = %v, want none", err)
	}
}

// Every harness needs a positive allowance, or keelgate-agents does not start.
func TestValidate_StartingRunAllowance(t *testing.T) {
	for name, set := range map[string]func(*StartingRunAllowance){
		"codex missing":       func(a *StartingRunAllowance) { a.Codex = 0 },
		"evo missing":         func(a *StartingRunAllowance) { a.Evo = 0 },
		"claudeCode negative": func(a *StartingRunAllowance) { a.ClaudeCode = -1 },
	} {
		cfg := validConfig()
		set(&cfg.Agents.Scheduling.StartingRunAllowance)
		if err := Validate(cfg); err == nil {
			t.Errorf("%s: Validate passed, want an error", name)
		}
	}
	if err := Validate(validConfig()); err != nil {
		t.Errorf("Validate(valid) = %v", err)
	}
}

func TestValidate_PoolSize(t *testing.T) {
	for size, valid := range map[int32]bool{0: true, 2: true, -1: false} {
		cfg := validConfig()
		cfg.Agents.Pool.Size = size
		if err := Validate(cfg); (err == nil) != valid {
			t.Errorf("pool size %d: Validate error = %v, want valid %v", size, err, valid)
		}
	}
}

func TestValidateConsole(t *testing.T) {
	cfg, err := config.LoadService[Config]("cmd/keelgate-agents", "production")
	if err != nil {
		t.Fatalf("load base config: %v", err)
	}
	if ValidateConsole(cfg) == nil {
		t.Error("a start with no console address was accepted")
	}
	for value, valid := range map[string]bool{
		"https://keelgate.example.com": true, "http://localhost:3000": true, "http://keelgate.localhost": true,
		"": false, "http://keelgate.example.com": false, "https://keelgate.example.com/": false, "keelgate.example.com": false,
		"https://u@keelgate.example.com": false, "https://keelgate.example.com?x=1": false,
	} {
		cfg.Console.URL, cfg.Console.APIURL = value, "https://api.keelgate.example.com"
		if err := ValidateConsole(cfg); (err == nil) != valid {
			t.Errorf("ValidateConsole(url=%q) error = %v, want valid %v", value, err, valid)
		}
	}
	cfg.Console.URL, cfg.GitHub.APIURL = "https://keelgate.example.com", "not a url"
	if ValidateConsole(cfg) == nil {
		t.Error("a GitHub address that is no URL was accepted")
	}
}

func TestMCPServersPath(t *testing.T) {
	cfg := &Config{}
	cfg.Agents.ConnectionRegistryPath = "/etc/keelgate/registry/connections/connections.json"
	if got := cfg.MCPServersPath(); got != "/etc/keelgate/registry/mcp-servers/servers.json" {
		t.Errorf("MCPServersPath() = %q", got)
	}
}

func TestMemoryBudgetUnmarshal(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    MemoryBudget
		invalid bool
	}{
		{in: `"auto"`, want: MemoryBudget{Auto: true}},
		{in: `"6Gi"`, want: MemoryBudget{Bytes: 6 << 30}},
		{in: `0`, want: MemoryBudget{}},
		{in: `"automatic"`, invalid: true},
	} {
		var got MemoryBudget
		err := got.UnmarshalJSON([]byte(tc.in))
		if (err != nil) != tc.invalid || (!tc.invalid && got != tc.want) {
			t.Errorf("%s: got %+v, %v", tc.in, got, err)
		}
	}
}
