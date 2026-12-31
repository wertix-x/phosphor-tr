package sensors

import (
	"errors"
	"strconv"
	"strings"
)

type presentCSVColumns struct{ pid, chain, interval int }

func presentColumns(header []string) (presentCSVColumns, error) {
	c := presentCSVColumns{-1, -1, -1}
	for i, col := range header {
		switch strings.ToLower(strings.TrimSpace(strings.TrimPrefix(col, "\ufeff"))) {
		case "processid":
			c.pid = i
		case "swapchainaddress":
			c.chain = i
		case "msbetweenpresents":
			c.interval = i
		}
	}
	if c.pid < 0 || c.chain < 0 || c.interval < 0 {
		return c, errors.New("unrecognized PresentMon CSV header")
	}
	return c, nil
}

type frameIntervals struct {
	count int
	ms    float64
}

func addPresentInterval(streams map[string]frameIntervals, chain, interval string) {
	ms, err := strconv.ParseFloat(interval, 64)
	if err != nil || !(ms >= 0.1 && ms <= 2000) {
		return
	}
	s, exists := streams[chain]
	if !exists && len(streams) >= 64 {
		return
	}
	s.count++
	s.ms += ms
	streams[chain] = s
}

func mainSwapChainFPS(streams map[string]frameIntervals) float64 {
	var best frameIntervals
	for _, s := range streams {
		if s.count > best.count || s.count == best.count && s.ms < best.ms {
			best = s
		}
	}
	if best.count < 2 {
		return 0
	}
	return float64(best.count) * 1000 / best.ms
}
