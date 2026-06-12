// Package query — claim 引用校验与 Citation 构建。
package query

import (
	"fmt" // Errorf

	"thz-cli/internal/generate"
	"thz-cli/internal/index"
)

// ValidateClaims 确保每条 claim 的 chunk_id 都在检索结果 map 里。
// 空 claims 也通过——LLM 可能只给 answer 不给断言。
func ValidateClaims(claims []generate.Claim, retrieved map[string]index.Chunk) error {
	for i, cl := range claims {
		if len(cl.ChunkIDs) == 0 {
			return fmt.Errorf("claim[%d] 未绑定 chunk_id", i)
		}
		for _, id := range cl.ChunkIDs {
			if _, ok := retrieved[id]; !ok { // map 查找第二返回值 ok
				return fmt.Errorf("claim[%d] 引用未知 chunk_id: %s", i, id)
			}
		}
	}
	return nil
}

// BuildCitations 从 claims 去重 chunk_id，生成 cite-1、cite-2…
func BuildCitations(claims []generate.Claim, retrieved map[string]index.Chunk) []Citation {
	seen := map[string]bool{}
	var out []Citation
	citeIdx := 0
	for _, cl := range claims {
		for _, id := range cl.ChunkIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			c, ok := retrieved[id]
			if !ok {
				continue
			}
			citeIdx++
			out = append(out, Citation{
				ID:           fmt.Sprintf("cite-%d", citeIdx),
				DocID:        c.DocID,
				Page:         c.Page,
				ChunkID:      c.ChunkID,
				RelativePath: c.RelativePath,
				Excerpt:      truncate(c.Text, 200),
			})
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Citation 与 api.Citation 字段同形，避免 query↔api 循环依赖。
type Citation struct {
	ID           string
	DocID        string
	Page         int
	ChunkID      string
	RelativePath string
	Excerpt      string
}
