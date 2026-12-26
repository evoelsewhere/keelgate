package agents

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
)

// What runs used of an environment's size, and the size that follows from it.

const (
	usageKeptFor = 30 * 24 * time.Hour
	// usageMinRuns is how many runs it takes before the figures say something.
	usageMinRuns = 5
	// usageHeadroom is the room a suggested size leaves above the highest use seen, in percent.
	usageHeadroom = 25
)

// ServiceUsage is what a service beside one sandbox used.
type ServiceUsage struct {
	Name       string `json:"name"`
	PeakBytes  int64  `json:"peak_bytes"`
	LimitBytes int64  `json:"limit_bytes"`
	OOM        bool   `json:"oom"`
}

// UsageRecord is what one removed sandbox and its services used.
type UsageRecord struct {
	TenantID      string
	EnvironmentID string
	RunID         string
	ContainerID   string
	PeakBytes     int64
	LimitBytes    int64
	CPU           time.Duration
	OOM           bool
	Ran           time.Duration
	Services      []ServiceUsage
}

// EnvironmentUsage is what the runs of an environment used in the last Days days.
type EnvironmentUsage struct {
	Runs int `json:"runs"`
	Days int `json:"days"`
	// PeakMemory is the highest memory of a sandbox, which counts the files it kept in memory.
	PeakMemory int64 `json:"peak_memory_bytes"`
	// CPUSeconds is the average CPU time of a run's sandboxes.
	CPUSeconds float64             `json:"cpu_seconds"`
	OOMRuns    int                 `json:"out_of_memory_runs"`
	Services   []ServiceUsageStats `json:"services"`
	Suggestion *SizeSuggestion     `json:"suggestion,omitempty"`
}

// ServiceUsageStats is what one service used across the runs.
type ServiceUsageStats struct {
	Name        string `json:"name"`
	PeakMemory  int64  `json:"peak_memory_bytes"`
	MemoryLimit int64  `json:"memory_limit_bytes"`
	OOMRuns     int    `json:"out_of_memory_runs"`
}

// SizeSuggestion is a preset that fits the runs better than the environment's size.
type SizeSuggestion struct {
	// Size is the preset's name: small, medium, large or x-large.
	Size   string `json:"size"`
	Memory string `json:"memory"`
	Reason string `json:"reason"`
}

// summarizeUsage sums up the records of one environment. It returns nil for fewer runs than usageMinRuns.
func summarizeUsage(records []UsageRecord) *EnvironmentUsage {
	runs, oom := map[string]bool{}, map[string]bool{}
	services := map[string]*ServiceUsageStats{}
	serviceOOM := map[string]map[string]bool{}
	out := &EnvironmentUsage{Days: int(usageKeptFor / (24 * time.Hour)), Services: []ServiceUsageStats{}}
	var cpu time.Duration
	for _, r := range records {
		// A sandbox removed before it was read has no figures.
		if r.PeakBytes == 0 && !r.OOM {
			continue
		}
		runs[r.RunID] = true
		out.PeakMemory = max(out.PeakMemory, r.PeakBytes)
		cpu += r.CPU
		if r.OOM {
			oom[r.RunID] = true
		}
		for _, s := range r.Services {
			stats := services[s.Name]
			if stats == nil {
				stats = &ServiceUsageStats{Name: s.Name}
				services[s.Name], serviceOOM[s.Name] = stats, map[string]bool{}
			}
			stats.PeakMemory, stats.MemoryLimit = max(stats.PeakMemory, s.PeakBytes), max(stats.MemoryLimit, s.LimitBytes)
			if s.OOM {
				serviceOOM[s.Name][r.RunID] = true
			}
		}
	}
	if len(runs) < usageMinRuns {
		return nil
	}
	out.Runs, out.OOMRuns, out.CPUSeconds = len(runs), len(oom), float64(cpu.Milliseconds()/int64(len(runs)))/1000
	for name, stats := range services {
		stats.OOMRuns = len(serviceOOM[name])
		out.Services = append(out.Services, *stats)
	}
	slices.SortFunc(out.Services, func(a, b ServiceUsageStats) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// suggestSize names the preset that fits the runs better than size, or nil when size fits them. Runs out of memory ask
// for the next larger preset. Otherwise the smallest preset with room above the highest use is named, when it is below
// the size. presets are those that can be chosen here, smallest first.
func suggestSize(u *EnvironmentUsage, size EnvironmentSize, presets []SizePreset) *SizeSuggestion {
	current, err := quantity.Parse(size.Memory)
	if err != nil || u == nil || u.PeakMemory <= 0 {
		return nil
	}
	need := u.PeakMemory + u.PeakMemory*usageHeadroom/100
	for _, p := range presets {
		memory, err := quantity.Parse(p.Size.Memory)
		if err != nil || !p.Fits {
			continue
		}
		switch {
		case u.OOMRuns > 0 && memory > current:
			return &SizeSuggestion{Size: p.Name, Memory: p.Size.Memory, Reason: fmt.Sprintf(
				"%d of %d runs in %d days ran out of memory at %s.", u.OOMRuns, u.Runs, u.Days, gigabytes(current))}
		case u.OOMRuns == 0 && memory >= need:
			if memory >= current {
				return nil
			}
			return &SizeSuggestion{Size: p.Name, Memory: p.Size.Memory, Reason: fmt.Sprintf(
				"The %d runs in %d days used at most %s of %s. %s leaves room above that.",
				u.Runs, u.Days, gigabytes(u.PeakMemory), gigabytes(current), p.Label)}
		}
	}
	return nil
}

// usageReader reads what the sandboxes of environments used.
type usageReader interface {
	SandboxUsages(ctx context.Context, tenantID string, environmentIDs []string, since time.Time) ([]UsageRecord, error)
	// FailedSetups counts the failed setup results of each environment that has some, by its id.
	FailedSetups(ctx context.Context, tenantID string, environmentIDs []string) (map[string]int, error)
}

// SetUsageReader makes environments say what their runs used.
func (s *EnvironmentService) SetUsageReader(r usageReader) { s.usage = r }

// addUsage fills what runs used and how many setups failed. A failure leaves it out: the environment is still the answer.
func (s *EnvironmentService) addUsage(ctx context.Context, tenantID string, envs ...*Environment) {
	if s.usage == nil || len(envs) == 0 {
		return
	}
	ids := make([]string, len(envs))
	for i, e := range envs {
		ids[i] = e.ID
	}
	if failed, err := s.usage.FailedSetups(ctx, tenantID, ids); err != nil {
		s.logger.Warn(ctx, "counting failed setups failed", logging.Field{Key: "error", Value: err.Error()})
	} else {
		for _, e := range envs {
			e.FailedSetups = new(failed[e.ID])
		}
	}
	records, err := s.usage.SandboxUsages(ctx, tenantID, ids, time.Now().Add(-usageKeptFor))
	if err != nil {
		s.logger.Warn(ctx, "reading what runs used failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	byEnv := map[string][]UsageRecord{}
	for _, r := range records {
		byEnv[r.EnvironmentID] = append(byEnv[r.EnvironmentID], r)
	}
	presets := s.SizeReport().Presets
	for _, e := range envs {
		e.Usage = summarizeUsage(byEnv[e.ID])
		if e.Usage != nil {
			e.Usage.Suggestion = suggestSize(e.Usage, e.Size, presets)
		}
	}
}

// usageStore keeps what removed sandboxes used.
type usageStore interface {
	RecordSandboxUsage(ctx context.Context, u UsageRecord) error
}

// RecordUsage keeps what the runtime measured of each removed sandbox.
func (p *RuntimeProvisioner) RecordUsage(store usageStore, logger logging.Logger) {
	p.driver.SetUsageSink(func(ctx context.Context, u dockerruntime.SandboxUsage) {
		record := UsageRecord{
			TenantID: u.TenantID, EnvironmentID: u.EnvironmentID, RunID: u.RunID, ContainerID: u.ContainerID,
			PeakBytes: u.Sandbox.PeakBytes, LimitBytes: u.Sandbox.LimitBytes, CPU: u.Sandbox.CPUTime, OOM: u.Sandbox.OOM, Ran: u.Ran,
		}
		for _, s := range u.Services {
			record.Services = append(record.Services, ServiceUsage{
				Name: cmp.Or(s.Service, "service"), PeakBytes: s.PeakBytes, LimitBytes: s.LimitBytes, OOM: s.OOM,
			})
		}
		if err := store.RecordSandboxUsage(ctx, record); err != nil {
			logger.Warn(ctx, "recording what a sandbox used failed",
				logging.Field{Key: "run_id", Value: u.RunID}, logging.Field{Key: "error", Value: err.Error()})
		}
	})
}
