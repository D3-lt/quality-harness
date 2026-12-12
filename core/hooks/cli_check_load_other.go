//go:build !darwin

package hooks

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

func checkLoadAverage() [3]float64 {
	var averages [3]float64
	if runtime.GOOS != "linux" {
		return averages
	}
	data, err := os.ReadFile("/proc/loadavg")
	fields := strings.Fields(string(data))
	if err != nil || len(fields) < 3 {
		return averages
	}
	for i := range averages {
		averages[i], err = strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return [3]float64{}
		}
	}
	return averages
}
