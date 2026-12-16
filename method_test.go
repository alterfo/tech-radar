package main

import (
	"strings"
	"testing"
)

func TestMethodologyCoversTheRules(t *testing.T) {
	body := methodologyBody()
	for _, want := range []string{"Growth ≤ −5", "ImpDenom ≥ 3", "End ≥ 50%", "End ≥ 10%", "100% → 75%"} {
		if !strings.Contains(body, want) {
			t.Errorf("methodology misses %q", want)
		}
	}
	if !strings.Contains(readAsset(t, "web/app.html"), "<div data-methodology>{{.Methodology}}</div>") {
		t.Error("overview lost the methodology placeholder")
	}
}
