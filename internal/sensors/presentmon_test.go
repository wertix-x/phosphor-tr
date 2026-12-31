package sensors

import "testing"

func TestPresentMonSelectsMainSwapChain(t *testing.T) {
	cols, err := presentColumns([]string{"Application", "SwapChainAddress", "ProcessID", "msBetweenPresents"})
	if err != nil || cols != (presentCSVColumns{pid: 2, chain: 1, interval: 3}) {
		t.Fatalf("columns = %+v, error = %v", cols, err)
	}
	if _, err := presentColumns([]string{"ProcessID", "SwapChainAddress"}); err == nil {
		t.Fatal("accepted output without per-frame intervals")
	}
	streams := make(map[string]frameIntervals)
	for _, ms := range []string{"0", "NaN", "20", "30", "10"} {
		addPresentInterval(streams, "game", ms)
	}
	for range 2 {
		addPresentInterval(streams, "overlay", "1")
	}
	if got := mainSwapChainFPS(streams); got != 50 {
		t.Fatalf("main swap chain FPS = %v, want 50", got)
	}
	clear(streams)
	addPresentInterval(streams, "game", "10")
	if got := mainSwapChainFPS(streams); got != 0 {
		t.Fatalf("single frame reported %v FPS", got)
	}
}
