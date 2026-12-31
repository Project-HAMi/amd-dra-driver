package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/ROCm/k8s-gpu-dra-driver/pkg/amdgpu"
	cdispec "tags.cncf.io/container-device-interface/specs-go"
)

const dxgName = "gpu-dxg"

func dxcoreDir() string {
	if _, err := os.Stat("/opt/dxcore/wsl/lib/libdxcore.so"); err == nil {
		return "/wsl/lib"
	}
	return ""
}

// Run ROCDXG out of process so a driver failure cannot interrupt KFD discovery.
func discoverDXG() (*AmdGpuInfo, error) {
	if _, err := os.Stat(devRoot + "/dxg"); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/dxg-info")
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH=/opt/rocm-7.2.4/lib:/opt/dxcore"+dxcoreDir())
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	gpu := &AmdGpuInfo{isDXG: true, NumaNode: -1}
	if err := json.Unmarshal(out, gpu); err != nil {
		return nil, err
	}
	if gpu.ComputeUnits <= 0 || gpu.MemoryBytes == 0 {
		return nil, fmt.Errorf("invalid DXG capacity")
	}
	gpu.ProductName = amdgpu.ProductNameAttribute(gpu.ProductName)
	return gpu, nil
}

func dxgEdits() *cdispec.ContainerEdits {
	edits := &cdispec.ContainerEdits{
		DeviceNodes: []*cdispec.DeviceNode{{Path: "/dev/dxg", Permissions: "rw"}},
		Env:         []string{"HSA_ENABLE_DXG_DETECTION=1", "ROCR_VISIBLE_DEVICES=0", "HIP_VISIBLE_DEVICES=0"},
	}
	dir := "/usr/lib" + dxcoreDir() + "/"
	for _, lib := range []string{"libdxcore.so", "libd3d12.so", "libd3d12core.so"} {
		edits.Mounts = append(edits.Mounts, &cdispec.Mount{HostPath: dir + lib, ContainerPath: "/usr/lib/" + lib, Options: []string{"bind", "ro"}})
	}
	return edits
}
