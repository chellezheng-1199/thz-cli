// Package normalize 扩展 THz 领域用户 query，提升 BM25 召回。
package normalize

import (
	"fmt"
	"regexp"  // 编译一次的正则
	"strconv" // ParseFloat
	"strings"
)

// Result Expand 的返回值。
type Result struct {
	Original string   // 用户原始 query
	Expanded string   // 拼接同义词/单位变体后的检索串
	Variants []string // 各扩展片段列表
}

var (
	// MustCompile 在 init 阶段编译正则，失败会 panic。
	reTHz   = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*THz`)
	reGHz   = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*GHz`)
	reCm1   = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*cm\s*-?\s*1`)
	reWaven = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(?:cm-1|cm⁻¹|cm−1)`)
)

// synonyms 用户口语 → 文献常见写法。
var synonyms = map[string][]string{
	"tds":       {"time-domain spectroscopy", "TDS", "时域光谱"},
	"时域光谱":      {"TDS", "time-domain spectroscopy"},
	"太赫兹":       {"THz", "terahertz", "T-ray"},
	"terahertz": {"THz", "太赫兹"},
	"qcl":       {"quantum cascade laser", "QCL"},
	"sub-thz":   {"sub-THz", "sub-terahertz"},
	"亚太赫兹":      {"sub-THz", "sub-terahertz"},
}

// THzToCm1 频率 THz → 波数 cm⁻¹（近似常数 29.979）。
func THzToCm1(thz float64) float64 {
	return thz * 29.979
}

func Cm1ToTHz(cm1 float64) float64 {
	return cm1 / 29.979
}

// Expand 对 query 做同义词与单位换算扩展。
func Expand(query string) Result {
	q := strings.TrimSpace(query)
	if q == "" {
		return Result{Original: q, Expanded: q}
	}

	parts := []string{q}
	lower := strings.ToLower(q)

	for key, alts := range synonyms {
		if strings.Contains(lower, key) {
			parts = append(parts, alts...)
		}
	}

	parts = append(parts, expandFrequencyUnits(q)...)

	expanded := strings.Join(uniqueNonEmpty(parts), " ")
	return Result{
		Original: q,
		Expanded: expanded,
		Variants: parts,
	}
}

func expandFrequencyUnits(q string) []string {
	var out []string
	if m := reTHz.FindStringSubmatch(q); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			cm1 := THzToCm1(v)
			out = append(out,
				fmt.Sprintf("%.2f cm-1", cm1),
				fmt.Sprintf("%.2f cm⁻¹", cm1),
			)
		}
	}
	if m := reCm1.FindStringSubmatch(q); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			thz := Cm1ToTHz(v)
			out = append(out, fmt.Sprintf("%.3f THz", thz))
		}
	}
	if m := reWaven.FindStringSubmatch(q); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			thz := Cm1ToTHz(v)
			out = append(out, fmt.Sprintf("%.3f THz", thz))
		}
	}
	_ = reGHz
	return out
}

func uniqueNonEmpty(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
