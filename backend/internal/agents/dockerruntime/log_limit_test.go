package dockerruntime

import (
	"testing"

	"github.com/moby/moby/api/types/container"
)

// Docker keeps every line of a container for as long as it lives, unless its log has a size.
func TestAgentAndSandboxLogsAreBounded(t *testing.T) {
	d, _, _ := newTestDriver(t, nil)
	for name, spec := range map[string]ContainerSpec{
		"agent":   d.sessionManagerSpec("abc"),
		"sandbox": d.sandboxSpec(sandboxRequest("host"), "kg-i-abc"),
	} {
		_, host, _ := containerConfigs(spec)
		if log := host.LogConfig; log.Type != "json-file" || log.Config["max-size"] != "10485760" || log.Config["max-file"] != "2" {
			t.Errorf("the %s container's log = %+v, want 2 files of 10 MB", name, log)
		}
	}
}

func TestLogLimitLeavesAnotherDriverOfTheEngineAlone(t *testing.T) {
	bounded := container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "1", "max-file": "2"}}
	for driver, want := range map[string]string{"": "json-file", "json-file": "json-file", "local": "local", "journald": "", "syslog": ""} {
		got := logConfigFor(driver, bounded)
		if got.Type != want || (want == "") != (got.Config == nil) {
			t.Errorf("driver %q: log = %+v, want type %q", driver, got, want)
		}
	}
	if got := logConfigFor("local", container.LogConfig{}); got.Type != "" {
		t.Errorf("a container without a limit got %+v", got)
	}
}
