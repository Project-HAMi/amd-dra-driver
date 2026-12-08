# Changelog

Changes of this repository on top of [ROCm/k8s-gpu-dra-driver](https://github.com/ROCm/k8s-gpu-dra-driver). Images are published as `ghcr.io/project-hami/amd-dra-driver:<version>`.

## Unreleased

### Fixed

- The dmem cap now also works when the node runs in a container (for example k3s in an LXC on Proxmox). There the cgroup root is a delegated subtree with no `dmem.capacity`, so the driver capped memory slices with the vGPU hook only, and a process could drop the cap by removing `LD_AUDIT`. The driver now reads the VRAM regions from the root's own `dmem.max` when `dmem.capacity` is missing.

### Changed

- The kubelet plugin writes its checkpoint as a versioned `checkpoint.internal.project-hami.io/v1` `Checkpoint` object (shared with the other HAMi DRA drivers, from `github.com/Project-HAMi/dra-lib`), replaced atomically on every write, and no longer depends on `k8s.io/kubernetes`. A checkpoint in the old format is migrated on startup.

### Deprecated

- Reading the old checksum-wrapped checkpoint format; support will be removed in a future version.

## v0.5.0

### Added

- Compute sharing under `GPUSharing`: a claim that consumes 0 `computeUnits` gets no `HSA_CU_MASK` and runs on every CU of the GPU, next to other shares, with only its memory limited (#55).

### Changed

- Dependency updates: Kubernetes libraries 1.37.2, gRPC 1.85.0, the Go and UBI 9 minimal base images, and amd-hami-core at a newer main (#34).

## v0.4.1

### Changed

- The image is built with Go 1.27.3 (#22) and the current UBI 9 minimal digest (#24), and amd-hami-core is at a newer main (#23).

### Fixed

- An Instinct GPU that AMD SMI names `AMD Radeon Graphics` (the MI325X) is published as `AMD_Instinct_MI325X` with `brand: Instinct`, named from its PCI device ID, so `amd.com/use-gputype` and the monitor labels are right (#30).
- The Security Insights file declares secret scanning with the tool type that OpenSSF baseline scanners read (#20).

## v0.4.0

### Added

- Every GPU of a claim gets its own `HSA_CU_MASK` entry and `HIP_DEVICE_MEMORY_LIMIT_<index>`, numbered in render node order, instead of all limits naming device 0 (#17).
- GPU health is reported to kubelet from `gpu_busy_percent`; a GPU that left the bus or does not answer is `Unhealthy` (#17).
- On a GPU without a dmem region, a static CDI `createContainer` hook (`vgpu-hook-check`) stops a memory slice whose image can not load the vGPU hook: musl, or glibc older than 2.34 (#17).

### Changed

- The image is based on UBI 9.8 minimal (#18), and amd-hami-core is at its current main (#19).

## v0.3.0

### Added

- A `brand` attribute (`Radeon` or `Instinct`) from the product name (#15).

### Fixed

- Topology values are range-checked before integer conversion, images and build tools are pinned by digest, fuzz tests were added, and `go.etcd.io/etcd/client/pkg/v3` was upgraded (#14).

## v0.2.0

### Added

- The image bundles HAMi's vGPU hook from the amd-hami-core submodule and installs it on the node at `--vgpu-hook-host-path`.
- The `uuid` attribute and a `productName` for RDNA cards, from AMD SMI (#2).
- The VRAM of a memory slice is capped in the kernel through the pod's `dmem.max` (#3).
- The layout, CI, security policy and Scorecard of the other HAMi AMD repositories (#4), with README, STATUS.md and ONBOARDING.md (#1, #13).

## v0.1.0

### Added

- The `GPUSharing` feature gate: whole GPUs are published with consumable capacity, and each share gets its own CUs through `HSA_CU_MASK` and a memory limit for HAMi's vGPU hook.
- The image is built by CI and pushed to `ghcr.io/project-hami/amd-dra-driver`.
