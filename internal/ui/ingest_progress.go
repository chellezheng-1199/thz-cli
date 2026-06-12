// Package ui — ingest 进度单行刷新与旋转动画。
package ui

import (
	"fmt"
	"strings"

	"thz-cli/internal/api"
)

// braille 旋转帧（10 帧循环）。
var brailleSpinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// ingestProgressUI 在终端同一行刷新进度，避免 parsing/embedding 重复换行。
type ingestProgressUI struct {
	frame    int
	active   bool // 当前是否有未收尾的进度行
}

func (u *ingestProgressUI) tick() string {
	f := brailleSpinner[u.frame%len(brailleSpinner)]
	u.frame++
	return f
}

func (u *ingestProgressUI) clearLine() {
	if u.active {
		fmt.Print("\r\033[K")
		u.active = false
	}
}

func (u *ingestProgressUI) writeLine(line string) {
	fmt.Printf("\r\033[K  %s", line)
	u.active = true
}

func (u *ingestProgressUI) finishLine(line string) {
	u.clearLine()
	fmt.Println(line)
}

// render 根据 ingest 阶段更新显示。
func (u *ingestProgressUI) render(p api.IngestProgress) {
	spin := u.tick()

	switch p.Stage {
	case "scanning":
		u.writeLine(fmt.Sprintf("%s%s %s%s", cyan, spin, p.Message, reset))

	case "parsing", "embedding":
		label := "解析"
		if p.Stage == "embedding" {
			label = "嵌入"
		}
		bar := progressBar(p.Current, p.Total, 20)
		file := truncateMiddle(p.File, 42)
		u.writeLine(fmt.Sprintf("%s%s %s%s %s %s%s",
			cyan, spin, label, reset, bar, dim, file+reset))

	case "flushing":
		u.writeLine(fmt.Sprintf("%s%s %s%s", cyan, spin, p.Message, reset))

	case "done":
		u.finishLine(fmt.Sprintf("%s✓%s %s", bold, reset, p.Message))

	case "error":
		u.finishLine(fmt.Sprintf("%s✗%s %s", bold, reset, p.Message))
	}
}

func progressBar(current, total, width int) string {
	if total <= 0 {
		return strings.Repeat("░", width)
	}
	filled := current * width / total
	if filled > width {
		filled = width
	}
	return fmt.Sprintf("[%s%s] %d/%d",
		strings.Repeat("█", filled),
		strings.Repeat("░", width-filled),
		current, total)
}

// truncateMiddle 过长文件名保留首尾，中间用 … 省略。
func truncateMiddle(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	keep := (maxRunes - 1) / 2
	if keep < 1 {
		return string(runes[:maxRunes])
	}
	return string(runes[:keep]) + "…" + string(runes[len(runes)-keep:])
}
