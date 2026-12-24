package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

// seedEnvironments gives the agent "bot" the environments go (default) and node
// and seeds its run "run-1". Each environment has its own valid SandboxImage.
func seedEnvironments(t *testing.T, repo *mockRepository, rt *mockRuntime) {
	t.Helper()
	repo.envs["env-go"] = &Environment{ID: "env-go", TenantID: "t-1", Slug: "go", SandboxImage: "acme-go", Size: EnvironmentSize{CPU: "4", Memory: "8Gi", Disk: "20Gi"}}
	repo.envs["env-node"] = &Environment{ID: "env-node", TenantID: "t-1", Slug: "node", SandboxImage: "acme-node", Size: testSizes.Default}
	rt.sandboxImages = map[string]*si.SandboxImage{
		"acme-go":   validSandboxImage("acme-go", "ghcr.io/acme/go:1", "sha256:go"),
		"acme-node": validSandboxImage("acme-node", "ghcr.io/acme/node:1", "sha256:node"),
	}
	// Stored links come back default first.
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", Environments: []AgentEnvironment{
		{EnvironmentID: "env-go", IsDefault: true},
		{EnvironmentID: "env-node"},
	}})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})
}

func TestProvisionSandbox_BuiltinDefault(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatal(err)
	}
	spec := rt.provisionSpec
	if spec.Image != "ghcr.io/evoelsewhere/keelgate-sandbox-base@sha256:base" || spec.Size != testSizes.Default || spec.EnvironmentID != "" {
		t.Errorf("spec = %+v, want keelgate-base pinned at the default size", spec)
	}
	if repo.runs["run-1"].EnvironmentID != nil {
		t.Errorf("run environment = %v, want nil for the built-in default", *repo.runs["run-1"].EnvironmentID)
	}
	if evs := repo.events["run-1"]; len(evs) != 1 || evs[0].EventType != eventSandboxEnvironment {
		t.Errorf("events = %+v, want one sandbox_environment", evs)
	}
}

func TestProvisionSandbox_ChoosesEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name, env, wantImage string
	}{
		{"default when unnamed", "", "ghcr.io/acme/go@sha256:go"},
		{"named", "node", "ghcr.io/acme/node@sha256:node"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, rt, _ := newTestService(t)
			seedEnvironments(t, repo, rt)
			if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", tc.env, false); err != nil {
				t.Fatal(err)
			}
			if rt.provisionSpec.Image != tc.wantImage {
				t.Errorf("image = %s, want %s", rt.provisionSpec.Image, tc.wantImage)
			}
			var payload map[string]string
			_ = json.Unmarshal(repo.events["run-1"][0].Payload, &payload)
			if payload["action"] != "start" || payload["image"] != tc.wantImage {
				t.Errorf("event = %v, want a start with the image", payload)
			}
		})
	}
}

func TestProvisionSandbox_Refusals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(repo *mockRepository, rt *mockRuntime)
		env   string
		want  error
	}{
		{"not attached", func(*mockRepository, *mockRuntime) {}, "rust", ErrEnvironmentNotAttached},
		{"switch while alive", func(_ *mockRepository, rt *mockRuntime) { rt.sandboxEnv, rt.sandboxLive = "env-go", true }, "node", ErrEnvironmentSwitch},
		{"image rejected", func(_ *mockRepository, rt *mockRuntime) {
			img := rt.sandboxImages["acme-node"]
			img.Status.Digest = ""
			img.Status.Conditions = []dv1.Condition{{Type: si.ConditionValid, Status: dv1.ConditionFalse, Reason: si.ReasonWrongUser, Message: "runs as root"}}
		}, "node", ErrSandboxImageUnavailable},
		{"image not validated yet", func(_ *mockRepository, rt *mockRuntime) {
			rt.sandboxImages["acme-node"].Spec.Image = "ghcr.io/acme/node:2"
		}, "node", errSandboxImagePending},
		{"image not registered", func(_ *mockRepository, rt *mockRuntime) { delete(rt.sandboxImages, "acme-node") }, "node", ErrSandboxImageUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, rt, _ := newTestService(t)
			seedEnvironments(t, repo, rt)
			tc.setup(repo, rt)
			_, err := svc.run.ProvisionSandbox(context.Background(), "run-1", tc.env, false)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if rt.provisionSandboxCalls != 0 {
				t.Error("a refused choice still created an instance")
			}
		})
	}
}

// A reused instance the run already records is not an event.
func TestProvisionSandbox_ReusedInstanceRecordsNothing(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	goID := "env-go"
	repo.runs["run-1"].EnvironmentID = &goID
	rt.sandboxEnv, rt.sandboxLive = "env-go", true
	rt.provisionReused = true
	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatal(err)
	}
	if len(repo.events["run-1"]) != 0 {
		t.Error("a reused sandbox was recorded as a start")
	}
}

// A replacement deletes the sandbox, starts one in the new environment and
// records it. A later unnamed provision keeps that environment.
func TestReplaceEnvironment(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	goID := "env-go"
	repo.runs["run-1"].EnvironmentID = &goID
	rt.sandboxEnv, rt.sandboxLive = "env-go", true

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", " ", true); !errors.Is(err, ErrEnvironmentRequired) {
		t.Fatalf("replace without a name = %v, want ErrEnvironmentRequired", err)
	}
	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "node", true); err != nil {
		t.Fatal(err)
	}
	if len(rt.deletedSandboxes) != 1 || rt.provisionSpec.EnvironmentID != "env-node" {
		t.Errorf("deleted %v, provisioned %+v; want the old instance gone and node started", rt.deletedSandboxes, rt.provisionSpec)
	}
	if got := repo.runs["run-1"].EnvironmentID; got == nil || *got != "env-node" {
		t.Errorf("run environment = %v, want env-node", got)
	}
	var payload map[string]string
	_ = json.Unmarshal(repo.events["run-1"][0].Payload, &payload)
	if payload["action"] != "replace" || payload["environment"] != "node" {
		t.Errorf("event = %v, want a replace into node", payload)
	}

	// The sandbox died. The next unnamed provision restarts it in node.
	rt.sandboxEnv, rt.sandboxLive = "", false
	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatal(err)
	}
	if rt.provisionSpec.Environment != "node" {
		t.Errorf("re-provisioned in %q, want node", rt.provisionSpec.Environment)
	}
}

// A retry after a replacement whose new instance started but was not recorded
// reuses that instance, deletes nothing and records the replacement.
func TestReplaceEnvironment_RetryAfterHalfSuccess(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	goID := "env-go"
	repo.runs["run-1"].EnvironmentID = &goID
	rt.sandboxEnv, rt.sandboxLive = "env-node", true
	rt.provisionReused = true

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "node", true); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(rt.deletedSandboxes) != 0 {
		t.Errorf("deleted %v, want the new instance kept", rt.deletedSandboxes)
	}
	if got := repo.runs["run-1"].EnvironmentID; got == nil || *got != "env-node" {
		t.Errorf("run environment = %v, want env-node recorded", got)
	}
	if len(repo.events["run-1"]) != 1 {
		t.Errorf("events = %+v, want the replacement recorded once", repo.events["run-1"])
	}
}

// A switch whose new instance fails to start leaves the run on the requested environment.
func TestReplaceEnvironment_FailedStartKeepsTarget(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	goID := "env-go"
	repo.runs["run-1"].EnvironmentID = &goID
	rt.sandboxEnv, rt.sandboxLive = "env-go", true
	rt.provisionSandboxErr = errors.New("quota exceeded")

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "node", true); err == nil {
		t.Fatal("replace succeeded, want the start failure")
	}
	if got := repo.runs["run-1"].EnvironmentID; got == nil || *got != "env-node" {
		t.Errorf("run environment = %v, want env-node", got)
	}
}

func TestListRunEnvironments(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	rt.sandboxEnv, rt.sandboxLive = "env-node", true

	got, err := svc.run.ListRunEnvironments(context.Background(), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Slug != "go" || !got[0].Default || got[0].Current || got[1].Slug != "node" || !got[1].Current {
		t.Errorf("environments = %+v, want go default first and node current", got)
	}
	if got[0].Image != "acme-go" {
		t.Errorf("image = %q, want the SandboxImage name", got[0].Image)
	}
}

func TestListRunEnvironments_NoneAttached(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})
	got, err := svc.run.ListRunEnvironments(context.Background(), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Slug != DefaultEnvironmentName || got[0].Image != si.BaseName || !got[0].Default {
		t.Errorf("environments = %+v, want the built-in default on keelgate-base", got)
	}
}

// A sandbox the host has no room for is a 503 that carries the runtime's reason.
func TestHandleProvisionSandbox_UnschedulableIs503WithReason(t *testing.T) {
	c, repo, rt, _ := newTestController(t)
	seedEnvironments(t, repo, rt)
	rt.provisionSandboxErr = fmt.Errorf("wait for sandbox container ready: %w", &unschedulableError{reason: "the host memory budget has 1Gi free", err: context.DeadlineExceeded})

	w := httptest.NewRecorder()
	c.handleProvisionSandbox(w, callbackReq(http.MethodPost, "/internal/runs/run-1/provision-sandbox", `{"environment":"go"}`))
	var body api.APIError
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || body.Code != sessionmanager.ErrCodeSandboxUnschedulable || body.Message != "the host memory budget has 1Gi free" {
		t.Errorf("status %d body %s, want 503 %s with the runtime's reason", w.Code, w.Body.String(), sessionmanager.ErrCodeSandboxUnschedulable)
	}
}

// A refused choice is a 409 whose message the agent reads.
func TestHandleProvisionSandbox_EnvironmentRefusal(t *testing.T) {
	c, repo, rt, _ := newTestController(t)
	seedEnvironments(t, repo, rt)

	w := httptest.NewRecorder()
	c.handleProvisionSandbox(w, callbackReq(http.MethodPost, "/internal/runs/run-1/provision-sandbox", `{"environment":"rust"}`))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "this agent has go, node") {
		t.Errorf("status %d body %s, want 409 naming the attached environments", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	c.handleProvisionSandbox(w, callbackReq(http.MethodPost, "/internal/runs/run-1/provision-sandbox", `{"environment":"node","replace":true}`))
	if w.Code != http.StatusOK {
		t.Errorf("replace status %d body %s, want 200", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	c.handleListRunEnvironments(w, callbackReq(http.MethodGet, "/internal/runs/run-1/environments", ""))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"slug":"go"`) {
		t.Errorf("list status %d body %s", w.Code, w.Body.String())
	}
}

// A provision that timed out while its instance started leaves the run record behind.
// The instance's own environment decides and the next call reuses the instance.
func TestProvisionSandbox_InstanceEnvironmentWinsOverRecord(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	rt.sandboxEnv, rt.sandboxLive = "env-node", true // starting instance; run record still empty

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatalf("unnamed provision of a starting instance: %v", err)
	}
	if rt.provisionSpec.EnvironmentID != "env-node" {
		t.Errorf("provisioned %q, want the instance's env-node", rt.provisionSpec.EnvironmentID)
	}
	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "node", true); err != nil || len(rt.deletedSandboxes) != 0 {
		t.Errorf("replace into the instance's environment = %v, deleted %v; want the instance reused", err, rt.deletedSandboxes)
	}
	envs, err := svc.run.ListRunEnvironments(context.Background(), "run-1")
	if err != nil || !envs[1].Current {
		t.Errorf("list = %+v, %v; want node current", envs, err)
	}
}

// A pending image is transient and answers 503. A rejected image answers 409,
// also when the image has no digest.
func TestHandleProvisionSandbox_ImageStatus(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(img *si.SandboxImage)
		want  int
	}{
		{"pending", func(img *si.SandboxImage) { img.Spec.Image = "ghcr.io/acme/go:2" }, http.StatusServiceUnavailable},
		{"rejected", func(img *si.SandboxImage) {
			img.Status.Digest = ""
			img.Status.Conditions = []dv1.Condition{{Type: si.ConditionValid, Status: dv1.ConditionFalse, Reason: si.ReasonWrongUser, Message: "runs as root"}}
		}, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, repo, rt, _ := newTestController(t)
			seedEnvironments(t, repo, rt)
			tc.setup(rt.sandboxImages["acme-go"])

			w := httptest.NewRecorder()
			c.handleProvisionSandbox(w, callbackReq(http.MethodPost, "/internal/runs/run-1/provision-sandbox", `{"environment":"go"}`))
			if w.Code != tc.want {
				t.Errorf("status %d body %s, want %d", w.Code, w.Body.String(), tc.want)
			}
		})
	}
}

// A sandbox container that never became ready is a 503 that carries the container's state.
func TestHandleProvisionSandbox_NotReadyIs503WithDetail(t *testing.T) {
	c, repo, rt, _ := newTestController(t)
	seedEnvironments(t, repo, rt)
	detail := "status exited, exit code 1"
	rt.provisionSandboxErr = fmt.Errorf("wait for sandbox container ready: %w", &notReadyError{detail: detail, err: context.DeadlineExceeded})

	w := httptest.NewRecorder()
	c.handleProvisionSandbox(w, callbackReq(http.MethodPost, "/internal/runs/run-1/provision-sandbox", `{"environment":"go"}`))
	var body api.APIError
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || body.Code != sessionmanager.ErrCodeSandboxNotReady || body.Message != detail {
		t.Errorf("status %d body %s, want 503 %s with the detail", w.Code, w.Body.String(), sessionmanager.ErrCodeSandboxNotReady)
	}
}

// The sandbox a queued run reserves room for includes the services of its environment.
func TestSandboxBytesOfTheAgentsEnvironment(t *testing.T) {
	f, repo, rt, _ := schedulerService(t)
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1", InitialMessage: "go"})
	if err != nil {
		t.Fatal(err)
	}
	repo.runs[run.ID].StartedBy = &StartedByTrigger{TriggerID: "tr"}
	want, err := f.run.sandboxBytes(context.Background(), *run, *repo.agentTypes["at-1"])
	if err != nil || want <= 0 {
		t.Fatalf("sandboxBytes = %d, %v", want, err)
	}
	claimed, claimedAt := claimRun(repo, run.ID)
	f.run.startClaimed(context.Background(), claimed, claimedAt)
	if rt.reserved[run.ID] != want {
		t.Errorf("reserved %d bytes, want %d", rt.reserved[run.ID], want)
	}
}
