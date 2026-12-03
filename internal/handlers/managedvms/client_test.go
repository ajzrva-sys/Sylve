// SPDX-License-Identifier: BSD-2-Clause
package managedvms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal"
)

const clientVM = "11111111-1111-4111-8111-111111111111"
const clientOp = "22222222-2222-4222-8222-222222222222"
const clientInstance = "33333333-3333-4333-8333-333333333333"

func helperClient(t *testing.T, mode string) *ExecClient {
	t.Helper()
	interpreter, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	helper := filepath.Join(root, "manager.py")
	script := `import json,os,pathlib,sys,time
root=pathlib.Path(sys.argv[sys.argv.index('--root')+1])
mode=(root/'mode').read_text()
if '--web-action' in sys.argv:
 req=json.load(sys.stdin)
 (root/'request.json').write_text(json.dumps(req))
 (root/'pid').write_text(str(os.getpid()))
 if mode=='unknown':time.sleep(.3)
 if mode in ('reject','unsafe-reject'):
  print(json.dumps({'version':1,'error':1,'code':'stale-generation','recovery_required':mode=='unsafe-reject'}),flush=True)
 elif mode=='duplicate':
  print(json.dumps({'version':1,'error':0,'result':{'duplicate':True,'vm_uuid':sys.argv[-1],'operation_uuid':req['operation_uuid'],'phase':'committed'}}),flush=True)
 else:
  if mode=='malformed':print('not-json',flush=True)
  if mode=='missing-error':
   print(json.dumps({'version':1,'admitted':True,'vm_uuid':sys.argv[-1],'operation_uuid':req['operation_uuid']}),flush=True)
  if mode=='missing-version':
   print(json.dumps({'error':0,'admitted':True,'vm_uuid':sys.argv[-1],'operation_uuid':req['operation_uuid']}),flush=True)
  print(json.dumps({'version':1,'error':0,'admitted':True,'vm_uuid':sys.argv[-1],'operation_uuid':req['operation_uuid']}),flush=True)
  time.sleep(.4)
  sys.stdout.write(json.dumps({'progress':'x'*262144})+'\n');sys.stdout.flush()
  sys.stderr.write('x'*262144);sys.stderr.flush()
  print(json.dumps({'version':1,'error':0,'result':{'phase':'committed'}}),flush=True)
 (root/'done').write_text('done')
else:
 fixture=json.loads((root/'fixture.json').read_text())
 sub=sys.argv[sys.argv.index('--web-read')+1]
 if mode=='observe-fail' and sub=='observe':sys.exit(1)
 if mode=='observe-hang' and sub=='observe':time.sleep(20)
 if mode=='read-missing-error':
  print(json.dumps({'version':1,'result':fixture[sub]}));sys.exit(0)
 if mode=='read-missing-version':
  print(json.dumps({'error':0,'result':fixture[sub]}));sys.exit(0)
 print(json.dumps({'version':1,'error':0,'result':fixture[sub]}))
`
	if err = os.WriteFile(helper, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "mode"), []byte(mode), 0600); err != nil {
		t.Fatal(err)
	}
	return NewExecClient(internal.ManagedVMsConfig{Enabled: true, PythonPath: interpreter, ManagerPath: helper, StateRoot: root})
}
func writeClientFixture(t *testing.T, c *ExecClient, state string, accepted bool, unresolved bool) {
	t.Helper()
	instance := any(nil)
	runtime := any(nil)
	if state != "defined" {
		instance = clientInstance
		runtime = map[string]any{"instance_uuid": clientInstance}
	}
	operations := []any{}
	if unresolved {
		operations = append(operations, map[string]any{"operation_uuid": clientOp, "action": "start", "phase": "prepared", "created_ns": 1, "projection": map[string]any{"state": "outcome-pending"}, "steps": []any{map[string]any{"name": "launch", "phase": "intent", "result": map[string]any{"token": "SECRET"}}}})
	}
	definition := map[string]any{"vm_uuid": clientVM, "name": "private-guest", "generation": 7, "profile": "checkpoint-ahci", "vcpus": 4, "ram_bytes": 1073741824, "expanded_configuration": map[string]any{"path": "/SECRET"}, "runtime": runtime, "package": map[string]any{"token": "SECRET"}}
	fixture := map[string]any{
		"inventory":  map[string]any{"inventory": []any{map[string]any{"vm_uuid": clientVM}}},
		"vm":         map[string]any{"definition": definition},
		"observe":    map[string]any{"accepted": accepted, "generation": 7, "instance_uuid": instance, "observed_ns": time.Now().UnixNano(), "observation": map[string]any{"state": state, "token": "SECRET", "identity": map[string]any{"socket": "/SECRET"}}},
		"operations": map[string]any{"unresolved": operations, "terminal": []any{}},
		"operation":  map[string]any{"operations": []any{}},
	}
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(c.config.StateRoot, "fixture.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
func TestExecClientReadProjectionEligibilityAndRedaction(t *testing.T) {
	for _, state := range []string{"defined", "running", "paused", "recovery-required"} {
		for _, accepted := range []bool{false, true} {
			for _, unresolved := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%t/%t", state, accepted, unresolved), func(t *testing.T) {
					c := helperClient(t, "read")
					writeClientFixture(t, c, state, accepted, unresolved)
					inventory, err := c.Inventory(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if len(inventory.VMs) != 1 {
						t.Fatal(inventory)
					}
					v := inventory.VMs[0]
					if v.StartEligible != (state == "defined" && accepted && !unresolved) {
						t.Fatalf("start eligibility %+v", v)
					}
					if v.ShutdownEligible != (state == "running" && accepted && !unresolved) {
						t.Fatalf("shutdown eligibility %+v", v)
					}
					if v.Fresh != accepted {
						t.Fatalf("freshness %+v", v)
					}
					raw, _ := json.Marshal(inventory)
					if strings.Contains(string(raw), "SECRET") {
						t.Fatalf("private output %s", raw)
					}
					if unresolved && (v.CurrentOperation == nil || v.CurrentOperation.Phase != OperationOutcomePending) {
						t.Fatal(v)
					}
				})
			}
		}
	}
}
func waitReaped(t *testing.T, c *ExecClient) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(filepath.Join(c.config.StateRoot, "pid"))
		if err == nil {
			var pid int
			_, _ = fmt.Sscan(string(raw), &pid)
			if syscall.Kill(pid, 0) == syscall.ESRCH {
				if _, err = os.Stat(filepath.Join(c.config.StateRoot, "done")); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("helper did not drain/finish/reap")
}
func TestExecClientActionLifetimeAndFullContract(t *testing.T) {
	for _, mode := range []string{"admitted", "unknown", "malformed", "missing-error", "missing-version", "reject", "unsafe-reject", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			c := helperClient(t, mode)
			c.admissionTimeout = 100 * time.Millisecond
			if mode != "unknown" {
				c.admissionTimeout = time.Second
			}
			request := ManagedActionRequest{OperationUUID: clientOp, Action: "start", ExpectedGeneration: 7}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			start := time.Now()
			response, err := c.Action(ctx, clientVM, request)
			switch mode {
			case "admitted":
				if err != nil || !response.Accepted || time.Since(start) > 350*time.Millisecond {
					t.Fatalf("not immediate %+v %v", response, err)
				}
			case "unknown", "malformed", "missing-error", "missing-version", "unsafe-reject":
				if !errors.Is(err, ErrAdmissionUnknown) || response.OperationUUID != clientOp {
					t.Fatalf("uncertain %+v %v", response, err)
				}
			case "reject":
				if !errors.Is(err, ErrActionConflict) || !response.RejectedBeforeAdmission {
					t.Fatal(err)
				}
			case "duplicate":
				if err != nil || response.Accepted || response.Phase != OperationSucceeded {
					t.Fatalf("duplicate %+v %v", response, err)
				}
			}
			waitReaped(t, c)
			raw, err := os.ReadFile(filepath.Join(c.config.StateRoot, "request.json"))
			if err != nil {
				t.Fatal(err)
			}
			var saved ManagedActionRequest
			if json.Unmarshal(raw, &saved) != nil || saved != request {
				t.Fatalf("contract changed %s", raw)
			}
		})
	}
}
func TestExecClientRejectsInvalidIdentifierBeforeSpawn(t *testing.T) {
	c := helperClient(t, "admitted")
	if _, err := c.Action(context.Background(), "--arbitrary", ManagedActionRequest{}); !errors.Is(err, ErrActionInvalid) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.config.StateRoot, "pid")); !os.IsNotExist(err) {
		t.Fatal("helper invoked")
	}
}
func TestExecClientMissingOperationAndUnresolvedPhases(t *testing.T) {
	c := helperClient(t, "read")
	writeClientFixture(t, c, "defined", true, false)
	if _, err := c.Operation(context.Background(), clientVM, clientOp); !errors.Is(err, ErrOperationNotFound) {
		t.Fatal(err)
	}
	for _, state := range []string{"damaged", "recovery-required", "prepared", "outcome-pending"} {
		p := projectOperation(nativeOperation{Projection: struct {
			State  string `json:"state"`
			Result struct {
				Slot       int    `json:"slot"`
				Generation int    `json:"generation"`
				STA        string `json:"sta"`
				CPUOnline  int    `json:"cpu_online"`
			} `json:"result"`
		}{State: state}})
		if !operationPending(p.Phase) || p.Phase == OperationFailed {
			t.Fatalf("uncertainty lost %+v", p)
		}
	}
}

func TestExecClientObservationFailurePreservesDefinitionHistoryAndInventory(t *testing.T) {
	for _, mode := range []string{"observe-fail", "observe-hang"} {
		t.Run(mode, func(t *testing.T) {
			c := helperClient(t, mode)
			writeClientFixture(t, c, "running", true, true)
			start := time.Now()
			detail, err := c.VM(context.Background(), clientVM)
			if err != nil || !detail.DefinitionReadable || detail.CurrentOperation == nil || detail.Observation.Available || detail.Observation.Fresh || detail.StartEligible || detail.ShutdownEligible {
				t.Fatalf("partial detail lost %+v %v", detail, err)
			}
			if time.Since(start) > 3*time.Second {
				t.Fatal("observer exceeded two-second deadline plus process overhead")
			}
			history, err := c.Operations(context.Background(), clientVM)
			if err != nil || len(history.Operations) != 1 {
				t.Fatalf("journal unavailable %+v %v", history, err)
			}
			inventory, err := c.Inventory(context.Background())
			if err != nil || len(inventory.VMs) != 1 || inventory.VMs[0].CurrentOperation == nil {
				t.Fatalf("inventory lost %+v %v", inventory, err)
			}
		})
	}
}
func TestExecClientRequiresExplicitReadEnvelope(t *testing.T) {
	for _, mode := range []string{"read-missing-error", "read-missing-version"} {
		c := helperClient(t, mode)
		writeClientFixture(t, c, "defined", true, false)
		if _, err := c.Inventory(context.Background()); !errors.Is(err, ErrManagerUnavailable) {
			t.Fatalf("malformed envelope accepted %s %v", mode, err)
		}
	}
}
func TestPublishedCPUSlotDoesNotClaimGuestOnline(t *testing.T) {
	published := projectOperation(nativeOperation{
		Action: "cpu-add",
		Projection: struct {
			State  string `json:"state"`
			Result struct {
				Slot       int    `json:"slot"`
				Generation int    `json:"generation"`
				STA        string `json:"sta"`
				CPUOnline  int    `json:"cpu_online"`
			} `json:"result"`
		}{State: "committed", Result: struct {
			Slot       int    `json:"slot"`
			Generation int    `json:"generation"`
			STA        string `json:"sta"`
			CPUOnline  int    `json:"cpu_online"`
		}{Slot: 4, Generation: 9, STA: "0f", CPUOnline: 5}},
	})
	if published.Phase != OperationSucceeded {
		t.Fatalf("phase %+v", published)
	}
	if published.Outcome != "Published CPU slot 4, generation 9, status 0x0f" {
		t.Fatalf("outcome %q", published.Outcome)
	}
	if strings.Contains(published.Outcome, "online") || strings.Contains(strings.ToLower(published.Outcome), "guest") {
		t.Fatalf("outcome claims the guest onlined the CPU: %q", published.Outcome)
	}

	c := helperClient(t, "read")
	writeClientFixture(t, c, "running", true, false)
	path := filepath.Join(c.config.StateRoot, "fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]any
	if json.Unmarshal(raw, &fixture) != nil {
		t.Fatal("fixture")
	}
	definition := fixture["vm"].(map[string]any)["definition"].(map[string]any)
	definition["cpu_hotadd_max"] = 4
	definition["runtime"].(map[string]any)["cpu_online"] = 4
	raw, err = json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	detail, err := c.VM(context.Background(), clientVM)
	if err != nil {
		t.Fatal(err)
	}
	if detail.CPUHotaddEligible || detail.CPUHotaddReason != "Every configured CPU slot is already published" {
		t.Fatalf("full slots %+v", detail)
	}
	if strings.Contains(detail.CPUHotaddReason, "online") {
		t.Fatalf("reason says online: %q", detail.CPUHotaddReason)
	}

	definition["cpu_hotadd_max"] = 8
	raw, err = json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	detail, err = c.VM(context.Background(), clientVM)
	if err != nil || !detail.CPUHotaddEligible || detail.CPUHotaddReason != "" {
		t.Fatalf("open slot %+v %v", detail, err)
	}
}

func TestExecClientIncompleteHistoryRetainsRowsAndBlocksPower(t *testing.T) {
	c := helperClient(t, "read")
	writeClientFixture(t, c, "defined", true, false)
	path := filepath.Join(c.config.StateRoot, "fixture.json")
	raw, _ := os.ReadFile(path)
	var fixture map[string]any
	_ = json.Unmarshal(raw, &fixture)
	fixture["operations"].(map[string]any)["history_incomplete"] = true
	raw, _ = json.Marshal(fixture)
	_ = os.WriteFile(path, raw, 0600)
	detail, err := c.VM(context.Background(), clientVM)
	if err != nil || detail.StartEligible || detail.ShutdownEligible {
		t.Fatalf("incomplete history enabled actions %+v %v", detail, err)
	}
	history, err := c.Operations(context.Background(), clientVM)
	if err != nil || !history.Incomplete || history.Operations == nil {
		t.Fatal(history, err)
	}
}
