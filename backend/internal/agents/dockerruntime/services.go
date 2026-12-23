package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// A service runs beside a sandbox, in the sandbox's network namespace
// (docs/adr/2026-12-23-environment-software-and-sizes.md, D2 and D3). It has no address of its own, no registry row
// and no memory label: the sandbox's container holds the memory of both.

// KindService labels a service container. It is not a registry kind.
const KindService Kind = "service"

// kindProbe labels the throwaway container that waits for a service on the sandbox's localhost.
const kindProbe Kind = "probe"

// Labels of services.
const (
	// LabelSandboxRun names the run whose sandbox a service or a probe belongs to.
	LabelSandboxRun = "keelgate.sandbox-run"
	// LabelService names the service a container runs.
	LabelService = "keelgate.service"
	// LabelServices lists on a sandbox the services it was created with, each with the memory limit its sandbox was
	// counted with, as "name=bytes" separated by commas.
	LabelServices = "keelgate.services"
	// LabelSoftware records on a sandbox the software it was created with, as the caller wrote it.
	LabelSoftware = "keelgate.software"
)

const (
	servicePrefix = "kg-svc-"
	// servicePidsLimit caps the processes and threads of a service. Java servers need many.
	servicePidsLimit = 2048
	// probeSlice is how long one probe container waits before the driver looks at the service again.
	probeSlice = 5 * time.Second
	// DefaultServiceStartWait bounds the wait for a service that names none.
	DefaultServiceStartWait = 90 * time.Second
	serviceStopGrace        = 5 * time.Second
	// serviceLogBytes bounds what the host keeps of a service's output, which the agent's own calls can fill.
	serviceLogBytes = 10 << 20
)

// ServiceSpec is one service beside a sandbox.
type ServiceSpec struct {
	// Name is the service's key, such as "postgresql" or "custom/search".
	Name string
	// Image is the reference to run, pinned by digest.
	Image string
	// Auths are the registry credentials to pull it with, as EnsureImage takes them.
	Auths      []string
	User       string
	Entrypoint []string
	Command    []string
	// Env returns the container's environment, given the sandbox's password. Nil gives none.
	Env func(password string) []string
	// Volumes are folders that get an anonymous volume, and Tmpfs folders that get memory.
	Volumes []string
	Tmpfs   []string
	// Ports are every port the service listens on, on 127.0.0.1.
	Ports  []int
	Memory int64
	// StartWait bounds the wait for the ports to answer.
	StartWait time.Duration
}

// ServiceProblem is a service that does not run, or one that was started again, with a reason for the agent. A
// reason holds no address: anyone who can read the run reads it.
type ServiceProblem struct {
	Name      string
	Reason    string
	Restarted bool
}

// errServiceRefused reports a service that answers on the sandbox's own address.
var errServiceRefused = errors.New("it also answers on the network address of the sandbox, where other containers could reach it, so it was refused")

// exposedError is a service with a socket that other containers could reach, whatever its declared ports are.
type exposedError struct {
	protocol string
	port     int
}

func (e *exposedError) Error() string {
	return fmt.Sprintf("it listens on %s port %d outside 127.0.0.1, where other containers could reach it, so it was refused", e.protocol, e.port)
}

// ServiceContainerName names the container of a run's service.
func ServiceContainerName(runID, service string) string {
	return servicePrefix + runID + "-" + strings.ReplaceAll(service, "/", "-")
}

// serviceMemory sums the limits of the services.
func serviceMemory(services []ServiceSpec) int64 {
	var total int64
	for _, s := range services {
		total += s.Memory
	}
	return total
}

// serviceRecord is what a sandbox records of its services in LabelServices.
func serviceRecord(services []ServiceSpec) string {
	entries := make([]string, len(services))
	for i, s := range services {
		entries[i] = s.Name + "=" + strconv.FormatInt(s.Memory, 10)
	}
	return strings.Join(entries, ",")
}

// recordedServices are those of services the sandbox was created with, each with the memory it was counted with: one
// added to the environment since then waits for a new sandbox, and so does a raised limit.
func recordedServices(record string, services []ServiceSpec) []ServiceSpec {
	counted := map[string]int64{}
	for entry := range strings.SplitSeq(record, ",") {
		name, memory, _ := strings.Cut(entry, "=")
		if n, err := strconv.ParseInt(memory, 10, 64); err == nil {
			counted[name] = n
		}
	}
	var out []ServiceSpec
	for _, s := range services {
		if memory, ok := counted[s.Name]; ok {
			s.Memory = memory
			out = append(out, s)
		}
	}
	return out
}

// sandboxNet is the sandbox a service joins.
type sandboxNet struct {
	tenantID, runID string
	sandbox         ContainerInfo
	addr            netip.Addr
	password        string
	probeImage      string
	user            string
	nanoCPUs        int64
	// port is where sandbox-exec listens, and fresh reports a sandbox that has run no command yet.
	port  int
	fresh bool
	// disk is the environment's disk size, which also limits each volume of a service where the engine can.
	disk int64
}

// noOwner is an owner whose sockets are not looked for.
const noOwner = "-"

// owner is the user whose sockets in the sandbox's network namespace are the service's. When the commands of the agent
// run as the same user, their servers cannot be told from the service's, and only its declared ports are checked.
func (net sandboxNet) owner(s ServiceSpec) string {
	uid, _, _ := strings.Cut(s.User, ":")
	agent, _, _ := strings.Cut(net.user, ":")
	if uid == "" || uid == agent && !net.fresh {
		return noOwner
	}
	return uid
}

// pullImages brings the images to the host before a sandbox is created, so that no sandbox stands waiting for a
// download. A pull outlives a request that gives up, and its failure shows when the image is used.
func (d *Driver) pullImages(ctx context.Context, images map[string][]string) error {
	var missing []string
	for ref, auths := range images {
		held, err := d.ImageOnHost(ctx, ref)
		if err != nil {
			return err
		}
		if !held {
			d.PrefetchImage(ctx, ref, auths)
			missing = append(missing, ref)
		}
	}
	errs := make([]error, len(missing))
	var wg sync.WaitGroup
	for i, ref := range missing {
		wg.Go(func() { errs[i] = d.waitPull(ctx, ref) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// runServices brings up the services of a sandbox: it creates those that do not exist, starts those that stopped and
// checks those that run. Each service that does not run is named in the result and removed, so the next provision
// tries it again. A service never fails the sandbox.
func (d *Driver) runServices(ctx context.Context, net sandboxNet, services []ServiceSpec) []ServiceProblem {
	problems := make([]*ServiceProblem, len(services))
	var wg sync.WaitGroup
	for i, s := range services {
		wg.Go(func() { problems[i] = d.runService(ctx, net, s) })
	}
	wg.Wait()
	var out []ServiceProblem
	for _, p := range problems {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// runService returns nil for a service that started as asked or runs already.
func (d *Driver) runService(ctx context.Context, net sandboxNet, s ServiceSpec) *ServiceProblem {
	ctx, span := tracer.Start(observability.WithRun(observability.WithTenant(ctx, net.tenantID), net.runID), "dockerruntime.Driver.service")
	defer span.End()
	name := ServiceContainerName(net.runID, s.Name)
	fields := []logging.Field{{Key: "run_id", Value: net.runID}, {Key: "service", Value: s.Name}}

	info, err := d.engine.InspectContainer(ctx, name)
	// restarted is why a service that ran before is started again.
	restarted := ""
	switch {
	case errors.Is(err, ErrNotFound):
		if !net.fresh {
			restarted = "it was not running"
		}
		err = d.createService(ctx, net, s)
	case err != nil:
	case info.Running && !stopped(info):
		if err = d.checkExposure(ctx, net, s); err == nil {
			return nil
		}
	default:
		if info.OOMKilled {
			d.noteOOM(info.ID)
		}
		restarted = stoppedReason(info, s.Memory)
		err = d.startService(ctx, net, name)
	}
	if err == nil {
		err = d.waitService(ctx, net, s, name)
	}
	if err == nil {
		if restarted == "" {
			d.logger.Info(ctx, "service started", fields...)
			return nil
		}
		d.logger.Warn(ctx, "service started again", append(fields, logging.Field{Key: "reason", Value: restarted})...)
		return &ServiceProblem{Name: s.Name, Reason: restarted, Restarted: true}
	}
	observability.RecordFailure(span, err, errSpanService)
	d.logger.Error(ctx, "service did not start", append(fields, logging.Field{Key: "error", Value: err.Error()})...)
	if rmErr := d.removeService(context.WithoutCancel(ctx), name); rmErr != nil {
		d.logger.Warn(ctx, "remove service failed", append(fields, logging.Field{Key: "error", Value: rmErr.Error()})...)
	}
	reason := serviceReason(err)
	if restarted != "" && !net.fresh {
		reason = restarted + ", and then " + reason
	}
	return &ServiceProblem{Name: s.Name, Reason: reason}
}

// createService creates and starts the container of a service. Another provision of the run may have just done it.
func (d *Driver) createService(ctx context.Context, net sandboxNet, s ServiceSpec) error {
	if err := d.engine.EnsureImage(ctx, s.Image, s.Auths...); err != nil {
		return &imageError{err}
	}
	unlock := d.lockRun(net.runID)
	defer unlock()
	if err := d.sandboxStillRuns(ctx, net); err != nil {
		return err
	}
	var env []string
	if s.Env != nil {
		env = s.Env(net.password)
	}
	var size int64
	if d.quota.Load() && !d.noQuota.Load() {
		size = net.disk
	}
	var mounts []Mount
	for _, dir := range s.Volumes {
		mounts = append(mounts, Mount{Target: dir, Size: size})
	}
	for _, dir := range s.Tmpfs {
		mounts = append(mounts, Mount{Target: dir, Tmpfs: true, TmpfsMode: 0o1777})
	}
	name := ServiceContainerName(net.runID, s.Name)
	_, err := d.engine.CreateContainer(ctx, ContainerSpec{
		Name: name, Image: s.Image, Entrypoint: s.Entrypoint, Command: s.Command, Env: env, User: s.User,
		Labels: map[string]string{
			LabelManaged: "true", LabelTenant: net.tenantID, LabelKind: string(KindService),
			LabelSandboxRun: net.runID, LabelService: s.Name,
		},
		NetworkOf: net.sandbox.ID, Mounts: mounts,
		Memory: s.Memory, MemoryReservation: s.Memory, NanoCPUs: net.nanoCPUs, PidsLimit: servicePidsLimit,
		ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"}, Init: true,
		StopTimeout: serviceStopGrace, LogBytes: serviceLogBytes,
	})
	if err != nil && !errors.Is(err, ErrExists) {
		return fmt.Errorf("create container %s: %w", name, err)
	}
	if err = d.engine.StartContainer(ctx, name); err != nil {
		return fmt.Errorf("start container %s: %w", name, err)
	}
	return nil
}

func (d *Driver) startService(ctx context.Context, net sandboxNet, name string) error {
	unlock := d.lockRun(net.runID)
	defer unlock()
	if err := d.sandboxStillRuns(ctx, net); err != nil {
		return err
	}
	if err := d.engine.StartContainer(ctx, name); err != nil {
		return fmt.Errorf("start container %s: %w", name, err)
	}
	return nil
}

// sandboxStillRuns refuses a service for a sandbox that was removed meanwhile. The caller holds the run's lock,
// which a removal holds too.
func (d *Driver) sandboxStillRuns(ctx context.Context, net sandboxNet) error {
	info, err := d.engine.InspectContainer(ctx, net.sandbox.ID)
	if err != nil {
		return fmt.Errorf("inspect sandbox %s: %w", net.sandbox.ID, err)
	}
	if !sandboxLive(info) {
		return fmt.Errorf("%w: sandbox %s is not running", ErrSandboxUnusable, info.ID)
	}
	return nil
}

// probeScript watches a service from inside the sandbox's network namespace. $1 is how many seconds, $2 the folder of the
// kernel's socket tables, $3 the user that owns the service's sockets, $4 a port to pass over and the rest the ports to
// wait for. It exits 4 and names the socket when the service listens outside the loopback, 0 when every port accepts a
// connection on it, and 3 when the time is over. A UDP socket on an ephemeral port is a client's, such as a resolver's.
const probeScript = `end=$((SECONDS+$1)) tables=$2 owner=$3 pass=$4; shift 4
low=32768; read -r low _ 2>/dev/null </proc/sys/net/ipv4/ip_local_port_range
exposed() {
  for table in tcp tcp6 udp udp6; do
    [ -r "$tables/$table" ] || continue
    while read -r _ at _ state _ _ _ uid _; do
      [ "$uid" = "$owner" ] || continue
      case $table$state in tcp0A|tcp60A|udp07|udp607) ;; *) continue ;; esac
      case ${at%:*} in ??????7F|00000000000000000000000001000000|0000000000000000FFFF0000??????7F) continue ;; esac
      port=$((16#${at##*:}))
      [ $port = "$pass" ] && continue
      case $table in udp*) [ $port -ge $low ] && continue ;; esac
      echo "${table%6} $port"
      return 0
    done <"$tables/$table"
  done
  return 1
}
while :; do
  ok=1
  for p in "$@"; do (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null || ok=0; done
  exposed && exit 4
  [ $ok = 1 ] && exit 0
  [ $SECONDS -ge $end ] && exit 3
  sleep 0.3
done`

// The exit codes of probeScript.
const (
	probeAnswers = 0
	probeSilent  = 3
	probeExposed = 4
)

// socketTables is where the kernel lists the sockets of a process's network namespace.
const socketTables = "/proc/net"

// probeService runs probeScript for a slice of time, from a throwaway container in the sandbox's network namespace. It
// returns the script's exit code, and an exposedError for a socket that others could reach.
func (d *Driver) probeService(ctx context.Context, net sandboxNet, s ServiceSpec, slice time.Duration) (int, error) {
	key, err := newKey()
	if err != nil {
		return 0, err
	}
	args := []string{strconv.Itoa(int(slice / time.Second)), socketTables, net.owner(s), strconv.Itoa(net.port)}
	for _, p := range s.Ports {
		args = append(args, strconv.Itoa(p))
	}
	res, err := d.engine.RunOnce(ctx, ContainerSpec{
		Name: "kg-probe-" + net.runID + "-" + key, Image: net.probeImage, User: net.user,
		Entrypoint: []string{"/bin/bash", "-c", probeScript, "probe"}, Command: args,
		NetworkOf: net.sandbox.ID, Memory: 64 << 20, ReadOnlyRootfs: true, CapDrop: []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"}, Remove: true,
		Labels: map[string]string{LabelManaged: "true", LabelTenant: net.tenantID, LabelKind: string(kindProbe), LabelSandboxRun: net.runID},
	})
	if err != nil {
		return 0, fmt.Errorf("probe: %w", err)
	}
	if res.ExitCode == probeExposed {
		protocol, port, _ := strings.Cut(strings.TrimSpace(res.Output), " ")
		n, _ := strconv.Atoi(port)
		return res.ExitCode, &exposedError{protocol: protocol, port: n}
	}
	return res.ExitCode, nil
}

// checkExposure refuses a running service that others can reach by now. A look that the engine refuses proves nothing
// and is logged.
func (d *Driver) checkExposure(ctx context.Context, net sandboxNet, s ServiceSpec) error {
	if _, err := d.probeService(ctx, net, s, 0); err != nil {
		if _, exposed := errors.AsType[*exposedError](err); exposed {
			return err
		}
		d.logger.Warn(ctx, "look at a running service failed", logging.Field{Key: "service", Value: s.Name}, fieldError(err))
	}
	if d.answersOutside(ctx, net.addr, s.Ports) {
		return errServiceRefused
	}
	return nil
}

// waitService waits until every port of the service answers on the sandbox's localhost. All the while, and once more when
// they answer, it proves that no other container can reach the service, on any port.
func (d *Driver) waitService(ctx context.Context, net sandboxNet, s ServiceSpec, name string) error {
	wait := s.StartWait
	if wait <= 0 {
		wait = DefaultServiceStartWait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		info, err := d.engine.InspectContainer(ctx, name)
		if err != nil {
			return d.waitErr(ctx, s, err)
		}
		if stopped(info) {
			return &StoppedError{Info: info}
		}
		code, err := d.probeService(ctx, net, s, probeSlice)
		if err != nil {
			return d.waitErr(ctx, s, err)
		}
		switch code {
		case probeAnswers:
			if d.answersOutside(ctx, net.addr, s.Ports) {
				return errServiceRefused
			}
			return nil
		case probeSilent:
		default:
			return fmt.Errorf("probe: exit %d", code)
		}
		if ctx.Err() != nil {
			return d.waitErr(ctx, s, ctx.Err())
		}
	}
}

// waitErr names the ports when the wait ran out, and keeps any other error.
func (d *Driver) waitErr(ctx context.Context, s ServiceSpec, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &slowError{port: s.Ports[0], err: err}
	}
	return err
}

// answersOutside reports that a port of the service is reachable from another container: keelgate-agents, which
// dials the sandbox's address on the tenant network.
func (d *Driver) answersOutside(ctx context.Context, addr netip.Addr, ports []int) bool {
	return slices.ContainsFunc(ports, func(p int) bool { return d.probe(ctx, addr, p) })
}

type imageError struct{ err error }

func (e *imageError) Error() string { return "pull the image: " + e.err.Error() }
func (e *imageError) Unwrap() error { return e.err }

type slowError struct {
	port int
	err  error
}

func (e *slowError) Error() string {
	return fmt.Sprintf("no answer on localhost:%d in time: %v", e.port, e.err)
}
func (e *slowError) Unwrap() error { return e.err }

// serviceReason says in one line why a service did not start, without the engine's own messages, which may name
// hosts and addresses.
func serviceReason(err error) string {
	var (
		exited *StoppedError
		slow   *slowError
		image  *imageError
		open   *exposedError
	)
	switch {
	case errors.As(err, &open):
		return open.Error()
	case errors.Is(err, errServiceRefused):
		return errServiceRefused.Error()
	case errors.As(err, &exited):
		return stoppedReason(exited.Info, exited.Info.Memory)
	case errors.As(err, &slow):
		return fmt.Sprintf("it did not answer on localhost:%d in time", slow.port)
	case errors.As(err, &image):
		return "its image could not be downloaded"
	}
	return "the server could not start it"
}

func stoppedReason(info ContainerInfo, limit int64) string {
	if info.OOMKilled {
		return fmt.Sprintf("it ran out of memory at its %d MiB limit", limit>>20)
	}
	return fmt.Sprintf("it stopped with exit code %d", info.ExitCode)
}

// removeService removes a service's container with its anonymous volumes.
func (d *Driver) removeService(ctx context.Context, id string) error {
	if err := d.engine.RemoveContainer(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("remove service %s: %w", id, err)
	}
	return nil
}

// removeServices removes the services of the run's sandbox. The caller holds the run's lock.
func (d *Driver) removeServices(ctx context.Context, tenantID, runID string) error {
	infos, err := d.engine.ListContainers(ctx, map[string]string{
		LabelManaged: "true", LabelTenant: tenantID, LabelKind: string(KindService), LabelSandboxRun: runID,
	})
	if err != nil {
		return fmt.Errorf("list the services of run %s: %w", runID, err)
	}
	var errs []error
	for _, c := range infos {
		errs = append(errs, d.removeService(ctx, c.ID))
	}
	return errors.Join(errs...)
}

// orphanServices are the service containers among infos whose run has no sandbox container among them.
func orphanServices(infos []ContainerInfo, keep func(ContainerInfo) bool) []ContainerInfo {
	sandboxes := map[string]bool{}
	for _, c := range infos {
		if c.Labels[LabelKind] == string(KindSandbox) && keep(c) {
			sandboxes[c.Labels[LabelRun]] = true
		}
	}
	var out []ContainerInfo
	for _, c := range infos {
		if c.Labels[LabelKind] == string(KindService) && !sandboxes[c.Labels[LabelSandboxRun]] {
			out = append(out, c)
		}
	}
	return out
}

// helperGrace is how long a throwaway container can work: longer than the longest timeout of one.
const helperGrace = time.Hour

// strayHelpers are the throwaway containers among infos that the engine refused to remove after their work. One would
// keep the volume it mounts.
func strayHelpers(infos []ContainerInfo, now time.Time) []ContainerInfo {
	return slices.DeleteFunc(slices.Clone(infos), func(c ContainerInfo) bool {
		switch Kind(c.Labels[LabelKind]) {
		case KindPool, KindAgent, KindSandbox, KindService:
			return true
		}
		return now.Sub(c.CreatedAt) < helperGrace
	})
}

// sweepServices removes the services whose sandbox container is gone, however it went, and stray helpers.
func (d *Driver) sweepServices(ctx context.Context, tenantID string) error {
	labels := map[string]string{LabelManaged: "true"}
	if tenantID != "" {
		labels[LabelTenant] = tenantID
	}
	// One listing holds both, and a service is only ever created while its sandbox exists.
	infos, err := d.engine.ListContainers(ctx, labels)
	if err != nil {
		return fmt.Errorf("list containers for the service sweep: %w", err)
	}
	var errs []error
	for _, c := range orphanServices(infos, func(ContainerInfo) bool { return true }) {
		d.logger.Warn(ctx, "removing a service whose sandbox is gone", fieldInstance(c.ID))
		errs = append(errs, d.removeService(ctx, c.ID))
	}
	for _, c := range strayHelpers(infos, d.now()) {
		d.logger.Warn(ctx, "removing a throwaway container that was left", fieldInstance(c.ID))
		if err := d.engine.RemoveContainer(ctx, c.ID); err != nil && !errors.Is(err, ErrNotFound) {
			errs = append(errs, fmt.Errorf("remove %s: %w", c.Name, err))
		}
	}
	return errors.Join(errs...)
}

// runLock is the lock of one run, held around every change to its services.
type runLock struct {
	mu      sync.Mutex
	holders int
}

// lockRun locks the run and returns how to unlock it.
func (d *Driver) lockRun(runID string) (unlock func()) {
	d.mu.Lock()
	l := d.runLocks[runID]
	if l == nil {
		l = &runLock{}
		d.runLocks[runID] = l
	}
	l.holders++
	d.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		d.mu.Lock()
		defer d.mu.Unlock()
		if l.holders--; l.holders == 0 {
			delete(d.runLocks, runID)
		}
	}
}
