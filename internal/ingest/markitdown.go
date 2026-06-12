// Package ingest — MarkitdownParser：使用 Python markitdown 提取 PDF 文本。
package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"thz-cli/internal/index"
)

// MarkitdownParser 使用 Python markitdown 提取 PDF 文本。
// 需要系统安装 Python 和 markitdown 库（pip install 'markitdown[pdf]'）。
type MarkitdownParser struct {
	Chunker Chunker // 段落感知分块器
}

// pdfExtractResult 是 Python 脚本输出的 JSON 结构。
type pdfExtractResult struct {
	Pages      []string `json:"pages"`
	TotalPages int      `json:"total_pages"`
}

// findPython 查找可用的 Python 解释器。
// markitdown 需要 Python >= 3.10，因此优先尝试 3.12/3.11/3.10。
func findPython() string {
	for _, name := range []string{"python3.12", "python3.11", "python3.10", "python3", "python"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// Parse 使用 Python markitdown 提取 PDF 文本，然后交给 Chunker 分块。
func (p MarkitdownParser) Parse(ctx context.Context, pdfPath, relativePath string) ([]index.Chunk, error) {
	pythonPath := findPython()
	if pythonPath == "" {
		return nil, fmt.Errorf("未找到 Python 解释器")
	}

	// 内联 Python 代码：调用 markitdown 提取文本，按页分割，输出 JSON。
	pythonCode := `
import sys
import json
import re
import os
from pathlib import Path

def extract_with_markitdown(pdf_path):
    try:
        from markitdown import MarkItDown
    except ImportError as e:
        print("Error: markitdown 不可用（需 Python>=3.10 且 pip install 'markitdown[pdf]'）: " + str(e), file=sys.stderr)
        sys.exit(1)
    
    try:
        md = MarkItDown()
        result = md.convert(pdf_path)
        text = result.text_content
        
        # 保存 markdown 到 data/markitdown/ 目录
        pdf_name = Path(pdf_path).stem
        md_dir = Path("data/markitdown")
        md_dir.mkdir(parents=True, exist_ok=True)
        md_file = md_dir / f"{pdf_name}.md"
        with open(md_file, 'w', encoding='utf-8') as f:
            f.write(text)
        
        # 按页分割
        pages = []
        page_pattern = re.compile(r'(?:第\s*(\d+)\s*页|Page\s+(\d+))', re.IGNORECASE)
        matches = list(page_pattern.finditer(text))
        
        if len(matches) >= 3:
            last_pos = 0
            for match in matches:
                page_text = text[last_pos:match.start()].strip()
                if page_text:
                    pages.append(page_text)
                last_pos = match.end()
            last_page = text[last_pos:].strip()
            if last_page:
                pages.append(last_page)
        else:
            paragraphs = re.split(r'\n\s*\n', text)
            current_page = []
            current_length = 0
            
            for para in paragraphs:
                para = para.strip()
                if not para:
                    continue
                current_page.append(para)
                current_length += len(para)
                if current_length >= 3000:
                    pages.append('\n\n'.join(current_page))
                    current_page = []
                    current_length = 0
            
            if current_page:
                pages.append('\n\n'.join(current_page))
        
        return pages
    except Exception as e:
        print(f"Error extracting PDF: {e}", file=sys.stderr)
        sys.exit(1)

pdf_path = sys.argv[1]
pages = extract_with_markitdown(pdf_path)
result = {"pages": pages, "total_pages": len(pages)}
print(json.dumps(result, ensure_ascii=False))
`

	// 执行 Python 内联代码提取文本。
	cmd := exec.CommandContext(ctx, pythonPath, "-c", pythonCode, pdfPath)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := stderr.String()
		if errMsg != "" {
			return nil, fmt.Errorf("markitdown 提取失败: %w\nPython 错误: %s", err, errMsg)
		}
		return nil, fmt.Errorf("markitdown 提取失败: %w", err)
	}
	output := []byte(stdout.String())

	// 解析 JSON 输出。
	var result pdfExtractResult
	if err := json.Unmarshal(output, &result); err != nil {
		return nil, fmt.Errorf("解析 PDF 提取结果失败: %w", err)
	}

	if result.TotalPages == 0 || len(result.Pages) == 0 {
		return nil, fmt.Errorf("markitdown 未提取到任何内容")
	}

	docID := DocIDFromPath(relativePath)

	var paragraphs []Paragraph
	for pageNum, pageText := range result.Pages {
		pageNum++ // 页码从 1 开始
		pageText = strings.TrimSpace(pageText)
		if pageText == "" {
			continue
		}

		// 按段落分割文本（连续空行作为分隔符）。
		paras := splitParagraphs(pageText)
		for _, para := range paras {
			para = strings.TrimSpace(para)
			if para == "" {
				continue
			}
			paragraphs = append(paragraphs, Paragraph{
				Text: para,
				Page: pageNum,
			})
		}
	}

	if len(paragraphs) == 0 {
		return nil, fmt.Errorf("markitdown 未检测到任何段落")
	}

	// 交给 Chunker 分块。
	chunker := p.Chunker
	if chunker.Config.TargetSize == 0 {
		chunker.Config = DefaultChunkerConfig()
	}
	chunks := chunker.Chunk(paragraphs, docID, relativePath)
	if len(chunks) == 0 {
		return nil, fmt.Errorf("MarkitdownParser 未产出任何 chunk")
	}
	return chunks, nil
}

// splitParagraphs 将文本按连续空行分割为段落。
func splitParagraphs(text string) []string {
	lines := strings.Split(text, "\n")
	var paragraphs []string
	var current strings.Builder

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			// 空行：如果当前有内容，则结束当前段落。
			if current.Len() > 0 {
				paragraphs = append(paragraphs, current.String())
				current.Reset()
			}
			continue
		}
		// 非空行：追加到当前段落。
		if current.Len() > 0 {
			current.WriteString(" ")
		}
		current.WriteString(trimmed)
	}

	// 处理最后一个段落。
	if current.Len() > 0 {
		paragraphs = append(paragraphs, current.String())
	}

	return paragraphs
}
