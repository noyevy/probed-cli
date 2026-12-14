package report

import (
	"github.com/noyevy/probed-cli/internal/cpubench"
	"github.com/noyevy/probed-cli/internal/disk"
	"github.com/noyevy/probed-cli/internal/netbench"
)

type diskPhase = disk.Phase
type netResult = netbench.Result

func rates(ss []cpubench.Sample) []float64 {
	out := make([]float64, len(ss))
	for i, s := range ss {
		out[i] = s.Rate
	}
	return out
}

type pingT = netbench.Ping
