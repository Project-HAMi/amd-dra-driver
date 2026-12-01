/*
 * Copyright The Kubernetes Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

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
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strconv"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	drapbv1 "k8s.io/kubelet/pkg/apis/dra/v1beta1"
	"k8s.io/utils/ptr"
	cdiapi "tags.cncf.io/container-device-interface/pkg/cdi"

	checkpointapi "github.com/Project-HAMi/dra-lib/api/checkpoint/v1"
	"github.com/Project-HAMi/dra-lib/checkpoint"

	"github.com/ROCm/k8s-gpu-dra-driver/pkg/consts"
)

// checkpointGroup is the API group of the checkpoint shared by the HAMi DRA drivers.
const checkpointGroup = "checkpoint.internal.project-hami.io"

type checkpointStore interface {
	Read() (*checkpointapi.Checkpoint, error)
	Write(*checkpointapi.Checkpoint) error
}

// newCheckpointStore opens the driver checkpoint in dir. A legacy kubelet
// checkpointmanager file is migrated on first read; that is deprecated and will be removed in a future version.
func newCheckpointStore(dir string) (*checkpoint.Store, error) {
	return checkpoint.NewStore(filepath.Join(dir, DriverPluginCheckpointFile),
		checkpoint.Options{Group: checkpointGroup, DriverName: consts.DriverName})
}

func (s *DeviceState) getCheckpoint() (*CheckpointState, error) {
	cp, err := s.checkpoints.Read()
	if err != nil {
		return nil, err
	}
	return checkpointStateFromAPI(cp), nil
}

func (s *DeviceState) putCheckpoint(state *CheckpointState) error {
	return s.checkpoints.Write(checkpointStateToAPI(state))
}

// CheckpointState is the driver state persisted in the checkpoint, in the
// form the driver works with.
type CheckpointState struct {
	PreparedClaims   PreparedClaims
	ActiveMemoryMode string
	GPUComputeModes  map[int]string
	MemoryReload     *MemoryReloadMarker

	// AssignedSlots records which partition slot each allocation share holds,
	// keyed gpuIndex -> shareKey -> slot. Persisted at reservation time so a
	// restart mid-Prepare (notably during an async memory reload) recovers the
	// reservation and its slot rather than losing them.
	AssignedSlots map[int]map[string]int
}

// MemoryReloadMarker records that a KMM-managed driver reload has been triggered
// for a memory partition change and is still converging. It persists across
// driver restarts so that a restart mid-reload resumes in the "poll for
// convergence" state instead of re-triggering the reload.
type MemoryReloadMarker struct {
	// Mode is the target memory partition mode (e.g. "nps4") being applied.
	Mode string
	// TriggeredAtUnix is the Unix timestamp (seconds) when the reload was
	// triggered, used to enforce a convergence deadline.
	TriggeredAtUnix int64
}

func newCheckpointState() *CheckpointState {
	return &CheckpointState{PreparedClaims: make(PreparedClaims)}
}

func checkpointStateToAPI(state *CheckpointState) *checkpointapi.Checkpoint {
	checkpoint := &checkpointapi.Checkpoint{}
	for _, uid := range slices.Sorted(maps.Keys(state.PreparedClaims)) {
		claim := checkpointapi.PreparedClaim{UID: types.UID(uid)}
		for _, pd := range state.PreparedClaims[uid] {
			claim.Devices = append(claim.Devices, preparedDeviceToAPI(pd))
		}
		checkpoint.PreparedClaims = append(checkpoint.PreparedClaims, claim)
	}

	partitioning := &checkpointapi.NodePartitioning{}
	if state.ActiveMemoryMode != "" {
		partitioning.Modes = append(partitioning.Modes, checkpointapi.PartitionMode{
			Kind: checkpointapi.PartitionModeKindMemory, Mode: state.ActiveMemoryMode,
		})
	}
	for _, gpu := range slices.Sorted(maps.Keys(state.GPUComputeModes)) {
		partitioning.Modes = append(partitioning.Modes, checkpointapi.PartitionMode{
			Device: strconv.Itoa(gpu), Kind: checkpointapi.PartitionModeKindCompute, Mode: state.GPUComputeModes[gpu],
		})
	}
	amd := &checkpointapi.AMDNodePartitioning{}
	if r := state.MemoryReload; r != nil {
		amd.MemoryReload = &checkpointapi.AMDMemoryReload{Mode: r.Mode, TriggeredAt: metav1.Unix(r.TriggeredAtUnix, 0)}
	}
	for gpu, slots := range state.AssignedSlots {
		for key, slot := range slots {
			amd.AssignedSlots = append(amd.AssignedSlots, checkpointapi.AMDAssignedSlot{
				GPUIndex: int32(gpu), ShareKey: key, Slot: int32(slot),
			})
		}
	}
	slices.SortFunc(amd.AssignedSlots, func(a, b checkpointapi.AMDAssignedSlot) int {
		return cmp.Or(cmp.Compare(a.GPUIndex, b.GPUIndex), cmp.Compare(a.ShareKey, b.ShareKey))
	})
	if amd.MemoryReload != nil || amd.AssignedSlots != nil {
		partitioning.AMD = amd
	}
	if partitioning.Modes != nil || partitioning.AMD != nil {
		checkpoint.Partitioning = partitioning
	}
	return checkpoint
}

func preparedDeviceToAPI(pd *PreparedDevice) checkpointapi.PreparedDevice {
	device := checkpointapi.PreparedDevice{
		Device: checkpointapi.Device{
			Requests:     pd.RequestNames,
			PoolName:     pd.PoolName,
			DeviceName:   pd.DeviceName,
			CDIDeviceIDs: pd.CdiDeviceIds,
		},
	}
	if pd.ContainerEdits != nil && pd.ContainerEdits.ContainerEdits != nil {
		device.ContainerEdits = &checkpointapi.ContainerEdits{ContainerEdits: *pd.ContainerEdits.ContainerEdits}
	}
	if pd.PartitionSlot != nil || len(pd.ComputeUnits) > 0 {
		partition := &checkpointapi.Partition{
			Type: checkpointapi.PartitionTypeSoft,
			AMD:  &checkpointapi.AMDPartition{ComputeUnits: toInt32s(pd.ComputeUnits)},
		}
		if pd.PartitionSlot != nil {
			partition.Type = checkpointapi.PartitionTypeHard
			partition.AMD.Slot = ptr.To(int32(*pd.PartitionSlot))
		}
		device.Partition = partition
	}
	if pd.ShareKey != "" {
		device.AMD = &checkpointapi.AMDDevice{ShareKey: pd.ShareKey}
	}
	return device
}

func checkpointStateFromAPI(checkpoint *checkpointapi.Checkpoint) *CheckpointState {
	state := newCheckpointState()
	for _, claim := range checkpoint.PreparedClaims {
		devices := make(PreparedDevices, 0, len(claim.Devices))
		for i := range claim.Devices {
			devices = append(devices, preparedDeviceFromAPI(&claim.Devices[i]))
		}
		state.PreparedClaims[string(claim.UID)] = devices
	}
	p := checkpoint.Partitioning
	if p == nil {
		return state
	}
	for _, mode := range p.Modes {
		switch mode.Kind {
		case checkpointapi.PartitionModeKindMemory:
			state.ActiveMemoryMode = mode.Mode
		case checkpointapi.PartitionModeKindCompute:
			gpu, err := strconv.Atoi(mode.Device)
			if err != nil {
				continue
			}
			if state.GPUComputeModes == nil {
				state.GPUComputeModes = make(map[int]string)
			}
			state.GPUComputeModes[gpu] = mode.Mode
		}
	}
	if p.AMD == nil {
		return state
	}
	if r := p.AMD.MemoryReload; r != nil {
		state.MemoryReload = &MemoryReloadMarker{Mode: r.Mode, TriggeredAtUnix: r.TriggeredAt.Unix()}
	}
	for _, s := range p.AMD.AssignedSlots {
		if state.AssignedSlots == nil {
			state.AssignedSlots = make(map[int]map[string]int)
		}
		gpu := int(s.GPUIndex)
		if state.AssignedSlots[gpu] == nil {
			state.AssignedSlots[gpu] = make(map[string]int)
		}
		state.AssignedSlots[gpu][s.ShareKey] = int(s.Slot)
	}
	return state
}

func preparedDeviceFromAPI(device *checkpointapi.PreparedDevice) *PreparedDevice {
	pd := &PreparedDevice{
		Device: drapbv1.Device{
			RequestNames: device.Device.Requests,
			PoolName:     device.Device.PoolName,
			DeviceName:   device.Device.DeviceName,
			CdiDeviceIds: device.Device.CDIDeviceIDs,
		},
	}
	if device.ContainerEdits != nil {
		pd.ContainerEdits = &cdiapi.ContainerEdits{ContainerEdits: &device.ContainerEdits.ContainerEdits}
	}
	if p := device.Partition; p != nil && p.AMD != nil {
		if p.AMD.Slot != nil {
			pd.PartitionSlot = ptr.To(int(*p.AMD.Slot))
		}
		pd.ComputeUnits = fromInt32s(p.AMD.ComputeUnits)
	}
	if device.AMD != nil {
		pd.ShareKey = device.AMD.ShareKey
	}
	return pd
}

func toInt32s(in []int) []int32 {
	if in == nil {
		return nil
	}
	out := make([]int32, len(in))
	for i, v := range in {
		out[i] = int32(v)
	}
	return out
}

func fromInt32s(in []int32) []int {
	if in == nil {
		return nil
	}
	out := make([]int, len(in))
	for i, v := range in {
		out[i] = int(v)
	}
	return out
}
