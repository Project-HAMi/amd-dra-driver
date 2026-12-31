//go:build ignore

// Built separately so driver failures cannot stop KFD discovery.
package main

/*
#cgo LDFLAGS: -lrocdxg
struct kfd_runtime_info;
struct kfd_ioctl_dbg_trap_args;
struct kfd_dbg_device_info_entry;
#include <hsakmt.h>
static HSAuint64 bankSize(HsaMemoryProperties *m) { return m->SizeInBytes; }
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"unicode/utf16"
)

func check(status C.HSAKMT_STATUS) {
	if status != C.HSAKMT_STATUS_SUCCESS {
		log.Fatalf("ROCDXG status %d", status)
	}
}

func main() {
	check(C.hsaKmtOpenKFD())
	defer C.hsaKmtCloseKFD()
	var system C.HsaSystemProperties
	check(C.hsaKmtAcquireSystemProperties(&system))
	defer C.hsaKmtReleaseSystemProperties()
	for i := range system.NumNodes {
		var n C.HsaNodeProperties
		check(C.hsaKmtGetNodeProperties(i, &n))
		if n.VendorId != 0x1002 || n.NumFComputeCores == 0 || n.NumSIMDPerCU == 0 || n.NumMemoryBanks == 0 {
			continue
		}
		banks := make([]C.HsaMemoryProperties, n.NumMemoryBanks)
		check(C.hsaKmtGetNodeMemoryProperties(i, n.NumMemoryBanks, &banks[0]))
		var vram uint64
		for j, b := range banks {
			if b.HeapType == C.HSA_HEAPTYPE_FRAME_BUFFER_PRIVATE || b.HeapType == C.HSA_HEAPTYPE_FRAME_BUFFER_PUBLIC {
				vram += uint64(C.bankSize(&banks[j]))
			}
		}
		name := make([]uint16, 0, len(n.MarketingName))
		for j := 0; j < len(n.MarketingName) && n.MarketingName[j] != 0; j++ {
			name = append(name, uint16(n.MarketingName[j]))
		}
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
			"ProductName": string(utf16.Decode(name)),
			"SimdUnits":   n.NumFComputeCores, "DeviceID": fmt.Sprintf("0x%04x", n.DeviceId),
			"ComputeUnits": n.NumFComputeCores / n.NumSIMDPerCU, "MemoryBytes": vram,
		}); err != nil {
			log.Fatal(err)
		}
		return
	}
	log.Fatal("no usable AMD DXG adapter")
}
