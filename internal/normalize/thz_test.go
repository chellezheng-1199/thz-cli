// Package normalize 的测试。
package normalize

import (
	"strings"
	"testing"
)

func TestExpandTDS(t *testing.T) {
	r := Expand("太赫兹时域光谱测量方法")
	low := strings.ToLower(r.Expanded)
	if !strings.Contains(low, "tds") || !strings.Contains(strings.ToUpper(r.Expanded), "THZ") {
		t.Fatalf("expanded: %s", r.Expanded)
	}
}

func TestExpandCm1ToTHz(t *testing.T) {
	r := Expand("10 cm-1 吸收峰")
	if !strings.Contains(strings.ToLower(r.Expanded), "thz") {
		t.Fatalf("expected THz variant, got: %s", r.Expanded)
	}
}

func TestExpandTHzToCm1(t *testing.T) {
	r := Expand("0.3 THz absorption")
	if !strings.Contains(r.Expanded, "cm") {
		t.Fatalf("expected cm-1 variant, got: %s", r.Expanded)
	}
}

func TestTHzCm1Conversion(t *testing.T) {
	cm1 := THzToCm1(0.3)
	thz := Cm1ToTHz(cm1)
	if thz < 0.29 || thz > 0.31 {
		t.Fatalf("round trip: %f", thz)
	}
}
