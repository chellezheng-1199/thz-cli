// Package ui — 启动画面、ANSI 配色、提示符。
package ui

import (
	"fmt"     // Printf、Sscanf
	"os"      // LookupEnv 读 COLUMNS
	"strings" // Repeat、Join

	"thz-cli/internal/api" // StatusResponse
)

// version 是 CLI 版本字符串。
const version = "0.1.0"

// ANSI 转义序列：\033 是 ESC，[ 开始 CSI；38;5;n 是 256 色前景色。
const (
	reset   = "\033[0m"        // 重置所有 SGR 样式
	dim     = "\033[2m"        //  faint / 次要文字
	bold    = "\033[1m"        // 粗体
	blue    = "\033[38;5;33m"  // logo 蓝色
	white   = "\033[38;5;255m" // 标题白
	gray    = "\033[38;5;245m" // 灰色说明
	cyan    = "\033[38;5;117m" // 提示符、命令名
	magenta = "\033[38;5;213m" // demo 回显
	green   = "\033[38;5;78m"  // 成功/在线
	yellow  = "\033[38;5;221m" // 警告
)

// logo 是多行 ASCII 艺术字。
const logo = blue + bold + `
████████ ██  ██  ████████
   ██    ██  ██       ██
   ██    ██████     ██
   ██    ██  ██   ██
   ██    ██  ██  ████████
   
` + reset

// RenderSplash 仅显示 logo，不传服务状态。
func RenderSplash() {
	RenderSplashWithStatus(nil, "")
}

// RenderSplashWithStatus 显示完整启动画面，可选语料状态行。
func RenderSplashWithStatus(st *api.StatusResponse, apiURL string) {
	fmt.Print(logo)
	fmt.Printf("  %s%s太赫兹文献知识库%s · %s终端问答%s\n", white, bold, reset, cyan, reset)
	fmt.Printf("  %s版本 %s%s\n", dim, version, reset)
	fmt.Println()

	// 语料状态
	if st != nil {
		fmt.Printf("  %s语料状态%s\n", bold, reset)
		fmt.Printf("    %s•%s 文档块: %s%d 条%s\n", cyan, reset, white, st.IndexedCount, reset)
		fmt.Printf("    %s•%s 索引版本: %sv%d%s\n", cyan, reset, white, st.IndexVersion, reset)
		fmt.Printf("    %s•%s 嵌入模型: %s%s%s\n", cyan, reset, white, st.EmbedModel, reset)
		statusColor := green
		statusText := "在线"
		if st.IngestState == "ingesting" {
			statusColor = yellow
			statusText = "构建中"
		}
		fmt.Printf("    %s•%s 服务: %s%s%s\n", cyan, reset, statusColor, statusText, reset)
	} else if apiURL != "" {
		fmt.Printf("  %s服务: %s%s (未连接)%s\n", dim, yellow, apiURL, reset)
	}
	fmt.Println()

	// 快捷命令
	fmt.Printf("  %s快捷命令%s\n", bold, reset)
	fmt.Printf("    %s直接输入问题%s  基于文献提问\n", cyan, reset)
	fmt.Printf("    %scite N%s        打开第 N 条引用 PDF\n", cyan, reset)
	fmt.Printf("    %singest%s        重建索引\n", cyan, reset)
	fmt.Printf("    %sexit%s          退出\n", cyan, reset)
	fmt.Println()
}

// Prompt 返回 REPL 输入提示符（青色 ›）。
func Prompt() string {
	return fmt.Sprintf("%s›%s ", cyan, reset)
}

// PrintBanner 短横幅，重复进入时用。
func PrintBanner() {
	fmt.Printf("%s%s thz %s— ready%s\n", white, bold, reset, reset)
}

// termWidth 读终端列宽；优先 COLUMNS 环境变量，否则 80。
func termWidth() int {
	if w, ok := os.LookupEnv("COLUMNS"); ok {
		var n int
		if _, err := fmt.Sscanf(w, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 80
}

// center 在 width 内空格填充使 s 大致居中。
func center(s string, width int) string {
	if width <= 0 || len(s) >= width {
		return s
	}
	pad := (width - len(s)) / 2
	return strings.Repeat(" ", pad) + s
}
