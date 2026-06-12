// Package ui — 渲染 RAG 答案、拒答、错误，以及 cite 打开 PDF。
package ui

import (
	"fmt"           // 打印、Sscanf
	"os/exec"       // 启动外部命令 open/xdg-open
	"path/filepath" // Join 拼接 PDF 路径
	"regexp"        // 清理 markdown 符号
	"runtime"       // GOOS 判断 macOS/Linux
	"strings"       // TrimSpace、HasPrefix

	"thz-cli/internal/api"    // AskResponse、Citation 等
	"thz-cli/internal/client" // Config.PDFRoot
)

// markdown 表格分隔符、管道符、换行符等干扰字符。
var mdCleanup = regexp.MustCompile(`\|?\s*-{2,}\s*\|?|\||\n+|\r+`)

// cleanExcerpt 清理 excerpt 中的 markdown 干扰字符。
func cleanExcerpt(s string) string {
	s = mdCleanup.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

// renderCitationsGrouped 按文档分组渲染引用（序号与 cite N 对应）。
func renderCitationsGrouped(citations []api.Citation) {
	if len(citations) == 0 {
		return
	}

	// 按 DocID 分组，保持原始顺序。
	type docGroup struct {
		docID      string
		citations  []api.Citation
		indices    []int // 每个 citation 在原数组中的索引（1-based）
	}
	var groups []docGroup
	docIndex := make(map[string]int)

	for i, c := range citations {
		idx, ok := docIndex[c.DocID]
		if !ok {
			idx = len(groups)
			docIndex[c.DocID] = idx
			groups = append(groups, docGroup{docID: c.DocID})
		}
		groups[idx].citations = append(groups[idx].citations, c)
		groups[idx].indices = append(groups[idx].indices, i+1) // 1-based
	}

	fmt.Println()
	fmt.Printf("  %s引用%s\n", bold, reset)
	for _, g := range groups {
		fmt.Printf("  %s%s%s\n", cyan, g.docID, reset)
		for i, c := range g.citations {
			num := g.indices[i]
			fmt.Printf("    %s%d.%s [p.%d] %s\n", dim, num, reset, c.Page, truncate(cleanExcerpt(c.Excerpt), 60))
		}
	}
}

// RenderAnswer 格式化打印成功问答：答案正文、引用（按文档分组）。
func RenderAnswer(ans *api.AskResponse) {
	fmt.Println()
	fmt.Printf("  %s%s%s\n", bold, "答案", reset)
	fmt.Printf("  %s\n", wrapText(ans.Answer, 72))

	renderCitationsGrouped(ans.Citations)
	fmt.Println()
}

// RenderRefusal 打印检索/生成阶段的拒答原因。
func RenderRefusal(ref *api.RefusalResponse) {
	fmt.Println()
	fmt.Printf("  %s无法回答%s (%s)\n", bold, reset, ref.Stage)
	fmt.Printf("  %s%s%s\n", gray, ref.Reason, reset)
	if ref.CorpusSummary != "" {
		fmt.Printf("  %s语料: %s%s\n", dim, ref.CorpusSummary, reset)
	}
	fmt.Println()
}

// RenderLLMError 打印 LLM 502 等生成失败。
func RenderLLMError(err *api.ErrorResponse) {
	fmt.Println()
	fmt.Printf("  %s生成服务不可用%s\n", bold, reset)
	if err != nil && err.Message != "" {
		fmt.Printf("  %s%s%s\n", gray, err.Message, reset)
	}
	fmt.Println()
}

// OpenCitation 用系统默认程序打开本地 PDF。
func OpenCitation(cfg client.Config, c api.Citation) error {
	root := cfg.PDFRoot
	if root == "" {
		root = "."
	}
	pdfPath := filepath.Join(root, c.RelativePath)

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", pdfPath)
	case "linux":
		cmd = exec.Command("xdg-open", pdfPath)
	default:
		return fmt.Errorf("不支持的平台: %s", runtime.GOOS)
	}
	return cmd.Run()
}

// handleCite 解析 cite 子命令参数并打开 PDF。
func handleCite(cfg client.Config, args string, lastAnswer *api.AskResponse) {
	if lastAnswer == nil {
		fmt.Printf("  %s尚无可用引用，请先提问。%s\n", gray, reset)
		return
	}
	arg := strings.TrimSpace(args)
	var c *api.Citation

	if strings.HasPrefix(arg, "cite-") {
		for i := range lastAnswer.Citations {
			if lastAnswer.Citations[i].ID == arg {
				c = &lastAnswer.Citations[i]
				break
			}
		}
	} else {
		var n int
		if _, err := fmt.Sscanf(arg, "%d", &n); err == nil && n > 0 && n <= len(lastAnswer.Citations) {
			c = &lastAnswer.Citations[n-1]
		}
	}

	if c == nil {
		fmt.Printf("  %s未找到引用: %s%s\n", gray, arg, reset)
		return
	}
	if err := OpenCitation(cfg, *c); err != nil {
		fmt.Printf("  %s打开失败: %v%s\n", gray, err, reset)
		return
	}
	fmt.Printf("  %s已打开 %s p.%d%s\n", dim, c.RelativePath, c.Page, reset)
}

// wrapText 文本换行（当前简化：超长也不硬换）。
func wrapText(s string, width int) string {
	if len(s) <= width {
		return s
	}
	return s
}

// truncate 截断字符串并加省略号。
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// RenderStatusLine 启动画面中的一行语料/RAG 连接状态。
func RenderStatusLine(st *api.StatusResponse, apiURL string) {
	if st == nil {
		fmt.Printf("  %sRAG: 未连接 %s%s\n", gray, apiURL, reset)
		return
	}
	fmt.Printf("  %s语料: %d chunks | v%d | %s | embed=%s%s\n",
		gray, st.IndexedCount, st.IndexVersion, st.IngestState, st.EmbedModel, reset)
}
