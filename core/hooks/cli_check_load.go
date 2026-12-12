package hooks

import (
	"fmt"
	"math"
)

func sampleCheckLoad() any {
	avg := checkLoadAverage()
	if avg[0] < 0 || math.IsNaN(avg[0]) || math.IsInf(avg[0], 0) || (avg[0] == 0 && avg[1] == 0 && avg[2] == 0) {
		return nil
	}
	return avg[0]
}

func checkContention(start, end any, cores int) any {
	a, aOK := start.(float64)
	b, bOK := end.(float64)
	if !(aOK && bOK) || cores <= 0 {
		return nil
	}
	return max(a, b) > float64(cores)
}

func shownLoad(value any, cores int) string {
	load, ok := value.(float64)
	if !ok {
		return "unread"
	}
	rounded := math.Round(load*100) / 100
	if load > float64(cores) && rounded <= float64(cores) {
		return jsNumber(load)
	}
	return jsNumber(rounded)
}

func checkLoadLine(start, end any, cores int) string {
	s := fmt.Sprintf("load: %s at start, %s at end, on %d cores (an endpoint observation)", shownLoad(start, cores), shownLoad(end, cores), cores)
	switch checkContention(start, end, cores) {
	case nil:
		return s + "; could not read the load"
	case true:
		return s + fmt.Sprintf("; unattributable: load %s on %d cores", shownLoad(max(start.(float64), end.(float64)), cores), cores)
	}
	return s
}
