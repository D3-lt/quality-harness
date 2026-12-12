package hooks

import (
	"encoding/binary"
	"syscall"
)

func checkLoadAverage() [3]float64 {
	// Darwin's loadavg contains three uint32 values followed by a long
	// scale at offset 16. Sysctl strips a single trailing NUL.
	raw, err := syscall.Sysctl("vm.loadavg")
	if err != nil || len(raw) < 23 {
		return [3]float64{}
	}
	var b [24]byte
	copy(b[:], raw)
	scale := float64(binary.NativeEndian.Uint64(b[16:]))
	if scale == 0 {
		return [3]float64{}
	}
	var averages [3]float64
	for i := range averages {
		averages[i] = float64(binary.NativeEndian.Uint32(b[i*4:])) / scale
	}
	return averages
}
