// Package generate — 构造发给 LLM 的 system/user prompt。
package generate

import (
	"fmt"     // Fprintf 写入 Builder
	"strings" // Builder 高效拼接

	"thz-cli/internal/index"
)

// BuildPrompt 返回 (systemPrompt, userPrompt) 二元组。
func BuildPrompt(query string, chunks []index.Chunk) (system string, user string) {
	// 反引号 raw string 可写多行，无需转义换行。
	system = `你是太赫兹（THz）领域文献助手。依据提供的 chunk 内容回答，若 chunks 中信息不足，可结合通用知识补充。
输出 JSON：{"answer":"综合结论","claims":[{"text":"断言","chunk_ids":["chunk_id"]}]}
规则：
1. 当问题询问具体数值（吸收峰频率、折射率、浓度等），必须从 CHUNKS 中仔细提取并将数值写入 answer
2. chunk 文本可能含表格/公式混排，请逐行解析数字与单位，不要因排版混乱放弃提取
3. 每个 claim 的 chunk_ids 必须来自下方 CHUNKS 列表中的 chunk_id，精确匹配
4. 不得编造 chunk_id、页码或数值
5. answer 中优先给出问题所求的具体数值，再补充分析
6. 若问题与 THz 无关或 chunks 中无相关信息，直接基于通用知识回答，claims 可为空数组`

	var b strings.Builder // 比 += 少分配
	b.WriteString("QUESTION:\n")
	b.WriteString(query)
	b.WriteString("\n\nCHUNKS:\n")
	if len(chunks) == 0 {
		b.WriteString("（无相关文献片段）\n")
	}
	for _, c := range chunks {
		fmt.Fprintf(&b, "- chunk_id=%s doc_id=%s page=%d\n  %s\n", c.ChunkID, c.DocID, c.Page, c.Text)
	}
	return system, b.String()
}
