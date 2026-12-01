/*
Copyright (c) Advanced Micro Devices, Inc. All rights reserved.

Licensed under the Apache License, Version 2.0 (the \"License\");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

     http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an \"AS IS\" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	checkpointapi "github.com/Project-HAMi/dra-lib/api/checkpoint/v1"
	"github.com/ROCm/k8s-gpu-dra-driver/pkg/consts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	resourceapi "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	drapbv1 "k8s.io/kubelet/pkg/apis/dra/v1beta1"
	cdiapi "tags.cncf.io/container-device-interface/pkg/cdi"
	cdispec "tags.cncf.io/container-device-interface/specs-go"
)

// fixtureCheckpointState is the content of testdata/legacy-checkpoint.json,
// which was written by the kubelet checkpointmanager-based code.
func fixtureCheckpointState() *CheckpointState {
	slot := 1
	return &CheckpointState{
		PreparedClaims: PreparedClaims{
			"claim-uid-1": PreparedDevices{
				{
					Device: drapbv1.Device{RequestNames: []string{"gpu"}, PoolName: "node-a", DeviceName: "gpu-0-129", CdiDeviceIds: []string{"amd.com/gpu=claim-uid-1-gpu-0-129"}},
					ContainerEdits: &cdiapi.ContainerEdits{ContainerEdits: &cdispec.ContainerEdits{
						Env:         []string{"AMD_VISIBLE_DEVICES=0"},
						DeviceNodes: []*cdispec.DeviceNode{{Path: "/dev/dri/renderD128"}},
						Mounts:      []*cdispec.Mount{{HostPath: "/opt/hook", ContainerPath: "/opt/hook", Options: []string{"ro", "bind"}}},
					}},
					ShareKey:     "claim-uid-1/gpu/gpu-0-129/",
					ComputeUnits: []int{0, 1, 2, 3},
				},
				{
					Device:        drapbv1.Device{RequestNames: []string{"part"}, PoolName: "node-a", DeviceName: "gpu-1-cpx-nps4-0", CdiDeviceIds: []string{"amd.com/gpu=claim-uid-1-gpu-1-cpx-nps4-0-1"}},
					PartitionSlot: &slot,
					ShareKey:      "claim-uid-1/part/gpu-1-cpx-nps4-0/",
				},
			},
		},
		ActiveMemoryMode: "nps4",
		GPUComputeModes:  map[int]string{0: "spx", 1: "cpx"},
		MemoryReload:     &MemoryReloadMarker{Mode: "nps4", TriggeredAtUnix: 1764460800},
		AssignedSlots:    map[int]map[string]int{1: {"claim-uid-1/part/gpu-1-cpx-nps4-0/": 1}},
	}
}

func TestCheckpointRoundtrip(t *testing.T) {
	store, err := newCheckpointStore(t.TempDir())
	require.NoError(t, err)
	state := &DeviceState{checkpoints: store}

	got, err := state.getCheckpoint()
	require.NoError(t, err)
	assert.Equal(t, newCheckpointState(), got)

	require.NoError(t, state.putCheckpoint(fixtureCheckpointState()))
	got, err = state.getCheckpoint()
	require.NoError(t, err)
	assert.Equal(t, fixtureCheckpointState(), got)
}

// TestLegacyCheckpointMigrates checks that a checkpoint written by the kubelet
// checkpointmanager-based driver is migrated (deprecated, will be removed in a future version).
func TestLegacyCheckpointMigrates(t *testing.T) {
	legacy, err := os.ReadFile("testdata/legacy-checkpoint.json")
	require.NoError(t, err)
	dir := t.TempDir()
	path := filepath.Join(dir, DriverPluginCheckpointFile)
	require.NoError(t, os.WriteFile(path, legacy, 0o600))
	store, err := newCheckpointStore(dir)
	require.NoError(t, err)
	state := &DeviceState{checkpoints: store}

	got, err := state.getCheckpoint()
	require.NoError(t, err)
	assert.Equal(t, fixtureCheckpointState(), got)
	migrated, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(migrated), `"apiVersion":"checkpoint.internal.project-hami.io/v1"`)
	assert.Contains(t, string(migrated), `"driverName":"gpu.amd.com"`)

	got, err = state.getCheckpoint()
	require.NoError(t, err)
	assert.Equal(t, fixtureCheckpointState(), got)
	again, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, migrated, again)
}

type countingCheckpointStore struct {
	checkpointStore
	writes int
}

func (c *countingCheckpointStore) Write(cp *checkpointapi.Checkpoint) error {
	c.writes++
	return c.checkpointStore.Write(cp)
}

type failingCheckpointStore struct {
	checkpointStore
}

func (failingCheckpointStore) Write(*checkpointapi.Checkpoint) error {
	return errors.New("injected checkpoint failure")
}

func newBatchTestState(t *testing.T) (*DeviceState, string) {
	t.Helper()
	// Fake GPU device nodes: symlinks to /dev/null are character devices.
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "dri"), 0o755))
	nodes := []string{"kfd"}
	for i := range 4 {
		nodes = append(nodes, fmt.Sprintf("dri/card%d", i), fmt.Sprintf("dri/renderD%d", 128+i))
	}
	for _, node := range nodes {
		require.NoError(t, os.Symlink("/dev/null", filepath.Join(root, node)))
	}
	orig := devRoot
	devRoot = root
	t.Cleanup(func() { devRoot = orig })

	cdiRoot := t.TempDir()
	cdi, err := NewCDIHandler(&Config{flags: &Flags{cdiRoot: cdiRoot, nodeName: "node-a"}})
	require.NoError(t, err)
	store, err := newCheckpointStore(t.TempDir())
	require.NoError(t, err)
	return &DeviceState{
		cdi:         cdi,
		checkpoints: store,
		nodeName:    "node-a",
		allocatable: AllocatableDevices{"gpu-0-129": {AmdGpu: rx9060xt()}, "gpu-1-130": {AmdGpu: rx9060xt()}},
	}, cdiRoot
}

func gpuClaim(uid, device string) *resourceapi.ResourceClaim {
	return &resourceapi.ResourceClaim{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: uid, UID: types.UID(uid)},
		Status: resourceapi.ResourceClaimStatus{Allocation: &resourceapi.AllocationResult{Devices: resourceapi.DeviceAllocationResult{
			Results: []resourceapi.DeviceRequestAllocationResult{{Request: "gpu", Driver: consts.DriverName, Pool: "node-a", Device: device}},
		}}},
	}
}

func TestKubeletCallWritesCheckpointOnce(t *testing.T) {
	state, _ := newBatchTestState(t)
	counter := &countingCheckpointStore{checkpointStore: state.checkpoints}
	state.checkpoints = counter
	claims := []*resourceapi.ResourceClaim{gpuClaim("uid-a", "gpu-0-129"), gpuClaim("uid-b", "gpu-1-130")}

	for uid, r := range state.PrepareClaims(claims) {
		require.NoError(t, r.Err, uid)
	}
	assert.Equal(t, 1, counter.writes)
	cp, err := state.getCheckpoint()
	require.NoError(t, err)
	assert.Len(t, cp.PreparedClaims, 2)

	for uid, err := range state.UnprepareClaims([]string{"uid-a", "uid-b"}) {
		require.NoError(t, err, uid)
	}
	assert.Equal(t, 2, counter.writes)
	cp, err = state.getCheckpoint()
	require.NoError(t, err)
	assert.Empty(t, cp.PreparedClaims)
}

func TestKubeletCallCheckpointFailureRollsBackAllClaims(t *testing.T) {
	state, cdiRoot := newBatchTestState(t)
	state.checkpoints = failingCheckpointStore{state.checkpoints}
	claims := []*resourceapi.ResourceClaim{gpuClaim("uid-a", "gpu-0-129"), gpuClaim("uid-b", "gpu-1-130")}

	for _, r := range state.PrepareClaims(claims) {
		require.ErrorContains(t, r.Err, "injected checkpoint failure")
	}
	entries, err := os.ReadDir(cdiRoot)
	require.NoError(t, err)
	assert.Empty(t, entries, "claim CDI specs must be removed")
}
