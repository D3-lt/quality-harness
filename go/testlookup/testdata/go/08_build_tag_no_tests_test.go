//go:build docker

package weather

import (
	"encoding/json"
	"math"
	"os"
	"strconv"
	"testing"
)

// A build-tagged file with helpers only: no Test function at all, a skip in a helper, struct tags in backticks and a
// multi-line raw constant. Run with: go test -tags docker ./weather -run TestLive -count=1

const (
	liveImage = "station/station:1.0"
	liveDim   = 8
)

func liveAddr(t *testing.T, env string, port int, args ...string) string {
	t.Helper()
	if v := os.Getenv(env); v != "" {
		return v
	}
	t.Skip("no " + env)
	return ""
}

type reading struct {
	Station string  `json:"station"`
	Celsius float64 `json:"celsius"`
	Windy   bool    `json:"windy,omitempty"`
}

func norm(v []float64) float64 {
	var s float64
	for _, x := range v {
		s += x * x
	}
	return math.Sqrt(s)
}

const readingSchema = `{
  "type": "object",
  "properties": {"station": {"type": "string"}, "celsius": {"type": "number"}}
}`

func decode(t *testing.T, raw []byte) []reading {
	var out []reading
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func liveN() int {
	if v, err := strconv.Atoi(os.Getenv("LIVE_READINGS")); err == nil {
		return v
	}
	return 120
}
