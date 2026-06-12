// Package ingest — Chunker 分块逻辑的单元测试。
package ingest

import (
	"strings" // Repeat、Contains
	"testing"
)

// makeParagraphs 快速生成 N 个指定长度的中文段落。
func makeParagraphs(count, runeLen int) []Paragraph {
	out := make([]Paragraph, count)
	for i := 0; i < count; i++ {
		out[i] = Paragraph{
			Text: strings.Repeat("测", runeLen),
			Page: 1,
		}
	}
	return out
}

func TestChunkerSingleParagraph(t *testing.T) {
	// 单个短段落 → 1 个 chunk。
	paras := []Paragraph{{Text: "这是一段短文本。", Page: 1}}
	c := Chunker{Config: DefaultChunkerConfig()}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")
	if len(chunks) != 1 {
		t.Fatalf("期望 1 个 chunk，得到 %d", len(chunks))
	}
	if chunks[0].Text != "这是一段短文本。" {
		t.Errorf("chunk 文本不匹配: %q", chunks[0].Text)
	}
	if chunks[0].DocID != "doc1" {
		t.Errorf("DocID 不匹配: %q", chunks[0].DocID)
	}
}

func TestChunkerEmptyInput(t *testing.T) {
	c := Chunker{Config: DefaultChunkerConfig()}
	chunks := c.Chunk(nil, "doc1", "doc1.pdf")
	if len(chunks) != 0 {
		t.Fatalf("空输入应返回 0 个 chunk，得到 %d", len(chunks))
	}
}

func TestChunkerSplitOnTarget(t *testing.T) {
	// 3 个 200 字符段落 → 总共 600+ 字符，在默认 MaxSize=1000 内 → 1 个 chunk。
	paras := makeParagraphs(3, 200)
	c := Chunker{Config: DefaultChunkerConfig()}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")
	if len(chunks) != 1 {
		t.Fatalf("3×200=600 应在 MaxSize 内产出 1 个 chunk，得到 %d", len(chunks))
	}
}

func TestChunkerSplitOnMax(t *testing.T) {
	// 2 个 600 字符段落 → 总共 1200+ 字符，超过 MaxSize=1000 → 至少 2 个 chunk。
	paras := makeParagraphs(2, 600)
	c := Chunker{Config: DefaultChunkerConfig()}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")
	if len(chunks) < 2 {
		t.Fatalf("2×600=1200 应产生至少 2 个 chunk，得到 %d", len(chunks))
	}
}

func TestChunkerSlidingWindow(t *testing.T) {
	// 单个 2500 字符段落 → 滑动窗口切割。
	paras := []Paragraph{{Text: strings.Repeat("长", 2500), Page: 1}}
	cfg := DefaultChunkerConfig() // MaxSize=1000, Overlap=100
	c := Chunker{Config: cfg}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")

	// 2500 字符，窗口 1000，步长 900 → 3 个窗口。
	if len(chunks) < 3 {
		t.Fatalf("2500 字符应产生至少 3 个 chunk，得到 %d", len(chunks))
	}

	// 每个 chunk 不应超过 MaxSize。
	for i, ch := range chunks {
		if len([]rune(ch.Text)) > cfg.MaxSize {
			t.Errorf("chunk[%d] 长度 %d 超过 MaxSize %d", i, len([]rune(ch.Text)), cfg.MaxSize)
		}
	}
}

func TestChunkerMinSizeMerge(t *testing.T) {
	// 最后一个段落很短（30 字符）→ 应合并到前一个 chunk。
	paras := []Paragraph{
		{Text: strings.Repeat("甲", 400), Page: 1},
		{Text: strings.Repeat("乙", 400), Page: 1},
		{Text: "短的结尾段落。", Page: 1}, // ~7 字符
	}
	cfg := ChunkerConfig{TargetSize: 500, MaxSize: 1000, MinSize: 50, Overlap: 100}
	c := Chunker{Config: cfg}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")

	// 400+400=800 在 MaxSize 内 → 1 个 chunk；短的 7 字符 < MinSize=50 → 合并。
	// 最终应为 1 个 chunk。
	if len(chunks) != 1 {
		t.Fatalf("期望 1 个 chunk（短尾合并），得到 %d", len(chunks))
	}
	if !strings.Contains(chunks[0].Text, "短的结尾段落") {
		t.Error("短尾段落应被合并到前一个 chunk")
	}
}

func TestChunkerSectionBoundary(t *testing.T) {
	// 两个章节各 400 字符 → 标题触发 flush → 2 个 chunk。
	paras := []Paragraph{
		{Text: "第一章 引言", Page: 1, IsHead: true},
		{Text: strings.Repeat("引", 400), Page: 1},
		{Text: "第二章 方法", Page: 2, IsHead: true},
		{Text: strings.Repeat("方", 400), Page: 2},
	}
	c := Chunker{Config: DefaultChunkerConfig()}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")

	if len(chunks) != 2 {
		t.Fatalf("两个章节应产出 2 个 chunk，得到 %d", len(chunks))
	}
	if chunks[0].Section != "第一章 引言" {
		t.Errorf("chunk[0].Section = %q, 期望 %q", chunks[0].Section, "第一章 引言")
	}
	if chunks[1].Section != "第二章 方法" {
		t.Errorf("chunk[1].Section = %q, 期望 %q", chunks[1].Section, "第二章 方法")
	}
}

func TestChunkerCJKText(t *testing.T) {
	// 中文文本用 rune 计数而非 byte 计数。
	// 每个中文字符 = 3 bytes 但 1 rune。
	text := strings.Repeat("中文测试内容", 100) // 600 runes, 1800 bytes
	paras := []Paragraph{{Text: text, Page: 1}}
	cfg := ChunkerConfig{TargetSize: 500, MaxSize: 1000, MinSize: 50, Overlap: 100}
	c := Chunker{Config: cfg}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")

	// 600 runes 在 MaxSize=1000 内 → 1 个 chunk。
	if len(chunks) != 1 {
		t.Fatalf("600 runes 应在 MaxSize 内产出 1 个 chunk，得到 %d", len(chunks))
	}
}

func TestChunkerOverlapContent(t *testing.T) {
	// 验证重叠内容确实出现在相邻 chunk 中。
	longText := strings.Repeat("ABCDEFGHIJ", 120) // 1200 字符
	paras := []Paragraph{{Text: longText, Page: 1}}
	cfg := ChunkerConfig{TargetSize: 500, MaxSize: 1000, MinSize: 50, Overlap: 100}
	c := Chunker{Config: cfg}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")

	if len(chunks) < 2 {
		t.Fatalf("1200 字符应产生至少 2 个 chunk，得到 %d", len(chunks))
	}

	// chunk[0] 的尾部 100 字符应出现在 chunk[1] 的头部。
	tail := tailOverlap(chunks[0].Text, cfg.Overlap)
	if !strings.Contains(chunks[1].Text, tail) {
		t.Error("chunk[1] 应包含 chunk[0] 尾部重叠内容")
	}
}

func TestChunkerChunkIDs(t *testing.T) {
	// 每个 chunk 应有非空且唯一的 ChunkID。
	paras := makeParagraphs(5, 300)
	c := Chunker{Config: DefaultChunkerConfig()}
	chunks := c.Chunk(paras, "doc1", "doc1.pdf")

	ids := map[string]bool{}
	for i, ch := range chunks {
		if ch.ChunkID == "" {
			t.Errorf("chunk[%d] ChunkID 为空", i)
		}
		if ids[ch.ChunkID] {
			t.Errorf("chunk[%d] ChunkID 重复: %s", i, ch.ChunkID)
		}
		ids[ch.ChunkID] = true
	}
}

func TestSlidingWindow(t *testing.T) {
	text := strings.Repeat("X", 2500)
	windows := slidingWindow(text, 1000, 100)

	// 2500 字符, 窗口 1000, 步长 900: [0:1000] [900:1900] [1800:2500] → 3 个窗口。
	if len(windows) != 3 {
		t.Fatalf("期望 3 个窗口，得到 %d", len(windows))
	}
	if len([]rune(windows[0])) != 1000 {
		t.Errorf("window[0] 长度 = %d, 期望 1000", len([]rune(windows[0])))
	}
}

func TestTailOverlap(t *testing.T) {
	text := "Hello, World! 这是测试文本。"
	tail := tailOverlap(text, 5)
	if tail != "测试文本。" {
		// 5 runes from end: "测试文本。"
		t.Errorf("tailOverlap = %q, 期望 %q", tail, "测试文本。")
	}

	// 文本短于 overlap → 返回全文。
	short := "短"
	if tailOverlap(short, 100) != short {
		t.Error("短文本 tailOverlap 应返回全文")
	}
}

func TestHashTextDeterministic(t *testing.T) {
	// 同一文本多次哈希应一致。
	text := "这是一段测试文本用于验证哈希稳定性"
	h1 := hashText(text)
	h2 := hashText(text)
	if h1 != h2 {
		t.Fatal("hashText 不是确定性的")
	}
	if len(h1) != 16 {
		t.Fatalf("期望 16 hex 字符，得到 %d", len(h1))
	}
}

func TestHashTextDifferent(t *testing.T) {
	// 不同文本应产生不同哈希。
	h1 := hashText("文本A")
	h2 := hashText("文本B")
	if h1 == h2 {
		t.Error("不同文本产生了相同的哈希")
	}
}
