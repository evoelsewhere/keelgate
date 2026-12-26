package agents

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// Sizes from the engine.

// autoMaxDisk is the largest disk without one set. The engine does not say how much disk it has.
const autoMaxDisk = "40Gi"

// fallbackMax is the largest size without one set, before the engine's figures are read.
var fallbackMax = EnvironmentSize{CPU: "2", Memory: "4Gi", Disk: "10Gi"}

// sizePreset is one size the console offers by name.
type sizePreset struct {
	name, label string
	size        EnvironmentSize
}

// sizePresets are the named sizes, smallest first.
var sizePresets = []sizePreset{
	{"small", "Small", EnvironmentSize{CPU: "1", Memory: "2Gi", Disk: "5Gi"}},
	{"medium", "Medium", EnvironmentSize{CPU: "2", Memory: "4Gi", Disk: "10Gi"}},
	{"large", "Large", EnvironmentSize{CPU: "4", Memory: "8Gi", Disk: "20Gi"}},
	{"x-large", "X-Large", EnvironmentSize{CPU: "8", Memory: "16Gi", Disk: "40Gi"}},
}

// ServerFigures is what the server can give sandboxes, as last read from the engine.
type ServerFigures struct {
	// CPUs and Memory are the engine's. Zero means they are not known.
	CPUs   int
	Memory int64
	// AgentMemory is the most memory agent and sandbox containers may hold together, and Used what they hold.
	AgentMemory int64
	Used        int64
	// AgentContainer is the memory of one agent container, which every run needs beside its sandbox.
	AgentContainer int64
	// DiskLimit is "enforced", "not_enforced" or "unknown".
	DiskLimit string
	// Holdings are the containers that hold memory, as read at ReadAt, which is zero before the first read.
	Holdings []dockerruntime.Holding
	ReadAt   time.Time
}

// Known reports whether the engine's figures were read.
func (f ServerFigures) Known() bool { return f.CPUs > 0 && f.Memory > 0 }

// largestCPU is the engine's CPUs in thousandths.
func (f ServerFigures) largestCPU() int64 { return int64(f.CPUs) * 1000 }

// largestMemory is the memory for agents less one agent container.
func (f ServerFigures) largestMemory() int64 { return max(0, f.AgentMemory-f.AgentContainer) }

// SizeDimensions marks dimensions of a size.
type SizeDimensions struct {
	CPU    bool `json:"cpu"`
	Memory bool `json:"memory"`
	Disk   bool `json:"disk"`
}

// ResolveSizes turns the sizes that are set into the ones in force: an empty maximum dimension is what the server can
// run, a maximum above the server is cut to it, and a default that does not fit is the largest preset that does.
func ResolveSizes(set EnvironmentSizes, server ServerFigures) EnvironmentSizes {
	out := set
	auto := fallbackMax
	if server.Known() {
		auto = EnvironmentSize{CPU: formatCPU(server.largestCPU()), Memory: formatBytes(server.largestMemory()), Disk: autoMaxDisk}
		out.Max.CPU = lower("cpu", set.Max.CPU, auto.CPU)
		out.Max.Memory = lower("memory", set.Max.Memory, auto.Memory)
	}
	out.Max = out.Max.withDefaults(auto)
	if set.Default.within(out.Max) == nil {
		return out
	}
	for _, p := range sizePresets {
		if p.size.within(out.Max) == nil {
			out.Default = p.size
		}
	}
	if out.Default.within(out.Max) != nil {
		out.Default = EnvironmentSize{
			CPU:    lower("cpu", out.Default.CPU, out.Max.CPU),
			Memory: lower("memory", out.Default.Memory, out.Max.Memory),
			Disk:   lower("disk", out.Default.Disk, out.Max.Disk),
		}
	}
	if out.Default.positive() != nil {
		// The agent's own container takes all of the memory. A sandbox of size zero would have no limit at all, so the
		// smallest preset stands, which a run refuses with the reason.
		out.Default = sizePresets[0].size
	}
	return out
}

// lower is the smaller of two quantities of a dimension, and b when a is empty or not a quantity.
func lower(dimension, a, b string) string {
	qa, errA := parseSize(dimension, a)
	qb, errB := parseSize(dimension, b)
	if errA != nil || (errB == nil && qa > qb) {
		return b
	}
	return a
}

// formatCPU writes thousandths of a CPU as a quantity.
func formatCPU(milli int64) string {
	if milli%1000 == 0 {
		return strconv.FormatInt(milli/1000, 10)
	}
	return strconv.FormatInt(milli, 10) + "m"
}

// formatBytes writes bytes as a quantity in whole GiB, or else in whole MiB.
func formatBytes(n int64) string {
	mib := n >> 20
	if mib > 0 && mib%1024 == 0 {
		return strconv.FormatInt(mib/1024, 10) + "Gi"
	}
	return strconv.FormatInt(mib, 10) + "Mi"
}

// gigabytes writes bytes for people, with at most one decimal.
func gigabytes(n int64) string {
	return strings.TrimSuffix(strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64), ".0") + " GB"
}

// Fit says whether an environment can run here.
type Fit struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

// fitOf checks a size, with the memory of its software, against the largest size. A limit equal to what the server has
// is named as the server's, and any other as the largest size.
func fitOf(size EnvironmentSize, software int64, inForce EnvironmentSizes, server ServerFigures) Fit {
	var reasons []string
	if want, limit, ok := over("cpu", size.CPU, 0, inForce.Max.CPU); ok {
		where := "the largest size is " + formatCPU(limit)
		if server.Known() && limit == server.largestCPU() {
			where = "this server has " + formatCPU(limit)
		}
		reasons = append(reasons, fmt.Sprintf("Needs %s CPUs, and %s.", formatCPU(want), where))
	}
	if want, limit, ok := over("memory", size.Memory, software, inForce.Max.Memory); ok {
		where := "the largest size is "
		if server.Known() && limit == server.largestMemory()>>20<<20 {
			where = "the largest size on this server is "
		}
		what := "memory"
		if software > 0 {
			what = "memory with its software"
		}
		reasons = append(reasons, fmt.Sprintf("Needs %s of %s, and %s%s.", gigabytes(want), what, where, gigabytes(limit)))
	}
	if want, limit, ok := over("disk", size.Disk, 0, inForce.Max.Disk); ok {
		reasons = append(reasons, fmt.Sprintf("Needs %s of disk, and the largest size is %s.", gigabytes(want), gigabytes(limit)))
	}
	return Fit{OK: len(reasons) == 0, Reason: strings.Join(reasons, " ")}
}

// over reports a dimension of a size, plus extra, above its limit. A value or a limit that is no quantity is not over.
func over(dimension, value string, extra int64, limit string) (want, most int64, ok bool) {
	want, errWant := parseSize(dimension, value)
	most, errMost := parseSize(dimension, limit)
	if errWant != nil || errMost != nil {
		return 0, 0, false
	}
	want += extra
	return want, most, want > most
}

// serverFit checks only what the server itself cannot run, whatever an administrator set.
func serverFit(size EnvironmentSize, software int64, server ServerFigures) Fit {
	if !server.Known() {
		return Fit{OK: true}
	}
	hard := EnvironmentSizes{Max: EnvironmentSize{CPU: formatCPU(server.largestCPU()), Memory: formatBytes(server.largestMemory())}}
	return fitOf(size, software, hard, server)
}

// SizePreset is a named size and whether it can be chosen here.
type SizePreset struct {
	Name  string          `json:"name"`
	Label string          `json:"label"`
	Size  EnvironmentSize `json:"size"`
	Fits  bool            `json:"fits"`
	// Reason says why it does not fit.
	Reason string `json:"reason"`
	// AtOnce is how many sandboxes of this size fit at the same time, each with its agent container. Zero when the
	// server's figures are not known or it does not fit.
	AtOnce int `json:"at_once"`
}

// ServerReport is what the server has, in bytes.
type ServerReport struct {
	Known          bool   `json:"known"`
	CPUs           int    `json:"cpus"`
	Memory         int64  `json:"memory_bytes"`
	AgentMemory    int64  `json:"agent_memory_bytes"`
	FreeMemory     int64  `json:"free_memory_bytes"`
	AgentContainer int64  `json:"agent_container_bytes"`
	DiskLimit      string `json:"disk_limit"`
}

// SizeReport is what GET /api/v1/environment-sizes answers: the sizes in force, and what they come from.
type SizeReport struct {
	EnvironmentSizes
	// Automatic marks the dimensions of the largest size that follow the server.
	Automatic SizeDimensions `json:"automatic"`
	Presets   []SizePreset   `json:"presets"`
	Server    ServerReport   `json:"server"`
}

// sizeReport builds the report from the sizes that are set and the server's figures.
func sizeReport(set EnvironmentSizes, server ServerFigures) SizeReport {
	inForce := ResolveSizes(set, server)
	follows := func(dimension, chosen, effective string) bool {
		a, errA := parseSize(dimension, chosen)
		b, errB := parseSize(dimension, effective)
		return errA != nil || errB != nil || a != b
	}
	out := SizeReport{
		EnvironmentSizes: inForce,
		Automatic: SizeDimensions{
			CPU:    follows("cpu", set.Max.CPU, inForce.Max.CPU),
			Memory: follows("memory", set.Max.Memory, inForce.Max.Memory),
			Disk:   set.Max.Disk == "",
		},
		Server: ServerReport{
			Known: server.Known(), CPUs: server.CPUs, Memory: server.Memory, AgentMemory: server.AgentMemory,
			FreeMemory: max(0, server.AgentMemory-server.Used), AgentContainer: server.AgentContainer, DiskLimit: server.DiskLimit,
		},
	}
	if out.Server.DiskLimit == "" {
		out.Server.DiskLimit = "unknown"
	}
	for _, p := range sizePresets {
		fit := fitOf(p.size, 0, inForce, server)
		preset := SizePreset{Name: p.name, Label: p.label, Size: p.size, Fits: fit.OK, Reason: fit.Reason}
		if memory, err := quantity.Parse(p.size.Memory); err == nil && fit.OK && server.Known() {
			preset.AtOnce = int(server.AgentMemory / (memory + server.AgentContainer))
		}
		out.Presets = append(out.Presets, preset)
	}
	return out
}
