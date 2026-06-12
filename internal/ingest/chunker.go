// Package ingest — 段落感知分块器：将文本段落组装为符合大小约束的 Chunk。
package ingest

import (
	"fmt"     // Sprintf 生成 ChunkID
	"strings" // Builder、TrimSpace

	"thz-cli/internal/index"
)

// ChunkerConfig 控制分块行为。
type ChunkerConfig struct {
	TargetSize int // 目标 chunk 字符数（rune 计数），默认 500
	MaxSize    int // 硬上限，默认 1000
	MinSize    int // 低于此值则合并到相邻 chunk，默认 50
	Overlap    int // 滑动窗口重叠字符数，默认 100
}

// DefaultChunkerConfig 返回推荐的分块配置。
func DefaultChunkerConfig() ChunkerConfig {
	return ChunkerConfig{
		TargetSize: 500,
		MaxSize:    1000,
		MinSize:    50,
		Overlap:    100,
	}
}

// Paragraph 是 Chunker 的输入：一个语义段落。
type Paragraph struct {
	Text    string // 段落文本（已 trim）
	Page    int    // 所在页码
	Section string // 所属章节（由标题检测得出）
	IsHead  bool   // 是否为标题行
}

// Chunker 将段落列表组装为符合大小约束的 Chunk。
type Chunker struct {
	Config ChunkerConfig
}

// Chunk 执行分块：按章节分组 → 贪心组装 → 超限切割 → 尾部合并。
func (c Chunker) Chunk(paragraphs []Paragraph, docID, relativePath string) []index.Chunk {
	// 填充默认值。
	cfg := c.Config
	if cfg.TargetSize <= 0 {
		cfg.TargetSize = 500
	}
	if cfg.MaxSize <= 0 {
		cfg.MaxSize = 1000
	}
	if cfg.MinSize <= 0 {
		cfg.MinSize = 50
	}
	if cfg.Overlap <= 0 {
		cfg.Overlap = 100
	}

	if len(paragraphs) == 0 {
		return nil
	}

	// Phase 1: 按标题分段，后续段落继承章节名。
	groups := groupBySection(paragraphs)

	// Phase 2: 逐组贪心组装 chunk。
	var chunks []index.Chunk
	seq := 0
	for _, group := range groups {
		section := groupSection(group)
		var buf strings.Builder // 当前 chunk 文本缓冲
		bufPage := group[0].Page

		for _, p := range group {
			if p.IsHead {
				// 标题行：如果缓冲有内容，先 flush；标题本身作为下一个 chunk 的开头。
				if buf.Len() > 0 {
					text := strings.TrimSpace(buf.String())
					if len([]rune(text)) > 0 {
						chunks = append(chunks, makeChunk(seq, docID, bufPage, section, relativePath, text))
						seq++
					}
					buf.Reset()
				}
				buf.WriteString(p.Text)
				bufPage = p.Page
				continue
			}

			// 普通段落：尝试追加到缓冲。
			candidate := buf.String()
			if candidate != "" {
				candidate += "\n\n"
			}
			candidate += p.Text

			runeLen := len([]rune(candidate))

			if runeLen <= cfg.MaxSize {
				// Case A: 未超上限 → 继续累积（TargetSize 是软目标，允许超过）。
				buf.Reset()
				buf.WriteString(candidate)
				continue
			}

			// Case B: 超上限 → flush 缓冲，用重叠开始新 chunk。
			if buf.Len() > 0 {
				text := strings.TrimSpace(buf.String())
				if len([]rune(text)) > 0 {
					chunks = append(chunks, makeChunk(seq, docID, bufPage, section, relativePath, text))
					seq++
				}
			}
			// 新 chunk 以旧缓冲尾部重叠开始。
			overlap := tailOverlap(buf.String(), cfg.Overlap)
			buf.Reset()
			if overlap != "" {
				buf.WriteString(overlap)
				buf.WriteString("\n\n")
			}
			buf.WriteString(p.Text)
			bufPage = p.Page

			// 如果单段落本身超上限，做滑动窗口切割。
			if len([]rune(p.Text)) > cfg.MaxSize {
				buf.Reset() // 清除上面写入的全文。
				for _, window := range slidingWindow(p.Text, cfg.MaxSize, cfg.Overlap) {
					chunks = append(chunks, makeChunk(seq, docID, p.Page, section, relativePath, window))
					seq++
				}
				// 最后一个窗口的尾部作为下一轮的重叠。
				windows := slidingWindow(p.Text, cfg.MaxSize, cfg.Overlap)
				if len(windows) > 0 {
					buf.WriteString(tailOverlap(windows[len(windows)-1], cfg.Overlap))
				}
			}
		}

		// Flush 组内剩余内容。
		remainder := strings.TrimSpace(buf.String())
		if len([]rune(remainder)) > 0 {
			if len([]rune(remainder)) < cfg.MinSize && len(chunks) > 0 {
				// 尾部太短 → 合并到前一个 chunk。
				prev := &chunks[len(chunks)-1]
				prev.Text += "\n\n" + remainder
			} else {
				chunks = append(chunks, makeChunk(seq, docID, bufPage, section, relativePath, remainder))
				seq++
			}
		}
	}

	return chunks
}

// groupBySection 按标题行将段落分组。标题行自身成为一个新组的开头。
func groupBySection(paragraphs []Paragraph) [][]Paragraph {
	var groups [][]Paragraph
	var current []Paragraph
	currentSection := ""

	for i := range paragraphs {
		p := &paragraphs[i]
		if p.IsHead {
			// 遇到标题：结束当前组，开始新组。
			if len(current) > 0 {
				groups = append(groups, current)
			}
			currentSection = p.Text
			p.Section = currentSection
			current = []Paragraph{*p}
		} else {
			p.Section = currentSection // 继承最近的标题。
			current = append(current, *p)
		}
	}
	if len(current) > 0 {
		groups = append(groups, current)
	}
	return groups
}

// groupSection 返回组内第一个非空 Section。
func groupSection(group []Paragraph) string {
	for _, p := range group {
		if p.Section != "" {
			return p.Section
		}
	}
	return ""
}

// slidingWindow 将 text 切为 maxSize（rune 计数）大小的窗口，相邻窗口重叠 overlap 个字符。
func slidingWindow(text string, maxSize, overlap int) []string {
	runes := []rune(text)
	if len(runes) <= maxSize {
		return []string{text}
	}
	var windows []string
	start := 0
	for start < len(runes) {
		end := start + maxSize
		if end > len(runes) {
			end = len(runes)
		}
		windows = append(windows, string(runes[start:end]))
		start = end - overlap
		if start >= len(runes) {
			break
		}
		if end == len(runes) {
			break // 已到末尾，避免无限循环。
		}
	}
	return windows
}

// tailOverlap 取 text 末尾 overlap 个 rune，作为下一个 chunk 的开头重叠。
func tailOverlap(text string, overlap int) string {
	runes := []rune(text)
	if len(runes) <= overlap {
		return text
	}
	return string(runes[len(runes)-overlap:])
}

// makeChunk 构造一个 index.Chunk，自动生成 ChunkID。
// seq 为全局序号，确保即使文本相同也能生成唯一 ID。
func makeChunk(seq int, docID string, page int, section, relativePath, text string) index.Chunk {
	return index.Chunk{
		ChunkID:      fmt.Sprintf("%s:%d:p%d:%s", docID, seq, page, hashText(text)),
		DocID:        docID,
		Page:         page,
		Section:      section,
		RelativePath: relativePath,
		Text:         text,
		ChunkType:    index.ChunkTypeText,
	}
}
