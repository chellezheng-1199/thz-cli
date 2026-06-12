// Package query 的测试：演示 Go testing 包基本用法。
package query

import (
	"testing" // 标准测试框架

	"thz-cli/internal/generate"
	"thz-cli/internal/index"
)

// TestValidateClaims 函数名必须以 Test 开头，参数 *testing.T 用于报告失败。
func TestValidateClaims(t *testing.T) {
	// map 字面量：chunk_id → Chunk
	retrieved := map[string]index.Chunk{"c1": {ChunkID: "c1"}}

	// 合法引用 c1 应通过校验。
	if err := ValidateClaims([]generate.Claim{{Text: "x", ChunkIDs: []string{"c1"}}}, retrieved); err != nil {
		t.Fatal(err) // Fatal 会立即停止当前测试
	}

	// 引用不存在的 c2 应返回 error。
	if err := ValidateClaims([]generate.Claim{{Text: "x", ChunkIDs: []string{"c2"}}}, retrieved); err == nil {
		t.Fatal("expected error")
	}
}
