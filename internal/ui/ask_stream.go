// Package ui — 问答流式显示：接收已提取的 answer 正文，打字机式输出。
package ui

import (
	"fmt"
	"os"

	"thz-cli/internal/api"
)

// askStreamUI 管理检索/生成等待动画与答案正文流式输出。
type askStreamUI struct {
	waiting   bool // 是否显示等待动画
	streaming bool // 是否已开始输出答案正文
	frame     int
}

func (u *askStreamUI) start() {
	u.waiting = true
	u.showWait("思考中")
}

func (u *askStreamUI) onStatus(stage string) {
	label := "思考中"
	switch stage {
	case "retrieving":
		label = "检索中"
	case "generating":
		label = "生成中"
	}
	u.showWait(label)
}

func (u *askStreamUI) onDelta(delta string) {
	if delta == "" {
		return
	}
	if !u.streaming {
		u.clearWait()
		fmt.Printf("\n  %s答案%s\n  ", bold, reset)
		u.streaming = true
	}
	fmt.Print(delta)
	_ = os.Stdout.Sync()
}

func (u *askStreamUI) finish() {
	u.clearWait()
	if u.streaming {
		fmt.Println()
	}
}

func (u *askStreamUI) showWait(label string) {
	spin := brailleSpinner[u.frame%len(brailleSpinner)]
	u.frame++
	u.waiting = true
	fmt.Printf("\r\033[K  %s%s %s…%s", cyan, spin, label, reset)
	_ = os.Stdout.Sync()
}

func (u *askStreamUI) clearWait() {
	if u.waiting {
		fmt.Print("\r\033[K")
		u.waiting = false
	}
}

// RenderAnswerCitations 渲染引用（答案正文已由流式输出）。
// 按文档分组，序号与 cite N 对应。
func RenderAnswerCitations(ans *api.AskResponse) {
	renderCitationsGrouped(ans.Citations)
	fmt.Println()
}
