// Package ui 提供终端交互：启动画面、行编辑、REPL、答案渲染。
package ui

import (
	"context"  // 控制 Ask 请求超时
	"errors"   // errors.Is 用于判断特定错误类型
	"fmt"      // 格式化打印
	"io"       // io.EOF 等标准 IO 接口
	"strings"  // 字符串处理：TrimSpace、ToLower、HasPrefix
	"time"     // 120 秒 Ask 超时

	"thz-cli/internal/api"    // AskResponse、StatusResponse 等类型
	"thz-cli/internal/client" // RAGClient、Config
)

// REPLConfig 是 RunREPL 的配置结构体。
// 大写字段名表示「导出字段」，包外可访问。
type REPLConfig struct {
	Client    *client.RAGClient // RAG HTTP 客户端；nil 时进入 demo 模式
	ClientCfg client.Config     // BaseURL、PDFRoot 等
	Status    *api.StatusResponse // 启动时拉取的服务状态，可为 nil
}

// RunREPL 启动交互式命令行循环（Read-Eval-Print Loop）。
func RunREPL(cfg REPLConfig) {
	// 创建支持上下键历史的行输入器。
	reader := NewLineReader()

	// lastAnswer 保存最近一次成功问答，供 cite 命令打开 PDF。
	var lastAnswer *api.AskResponse

	// 无限循环，直到用户 exit 或 EOF。
	for {
		// ReadLine 阻塞等待用户输入一行；Prompt() 返回带颜色的 › 提示符。
		line, err := reader.ReadLine(Prompt())
		if err != nil {
			// Ctrl+C 取消当前行时返回 errLineCancelled，继续下一轮而不退出。
			if errors.Is(err, errLineCancelled) {
				continue
			}
			// EOF（Ctrl+D 空行）时可能不是 io.EOF 包装的，先换行再 return。
			if err != io.EOF {
				fmt.Println()
			}
			return // 退出 REPL
		}

		// 去掉首尾空白；空行直接跳过。
		cmdLine := strings.TrimSpace(line)
		if cmdLine == "" {
			continue
		}

		// 命令匹配不区分大小写。
		lower := strings.ToLower(cmdLine)

		// switch 无表达式形式：每个 case 是布尔条件，类似 if-else if 链。
		switch {
		case lower == "exit" || lower == "quit" || lower == "q":
			fmt.Printf("%s再见，期待下次在终端相遇。%s\n", gray, reset)
			return

		case lower == "help" || lower == "?":
			printHelp(cfg.Client != nil) // 有 RAG 客户端时显示 cite 等命令

		case lower == "clear" || lower == "cls":
			// ANSI：清屏并光标回到左上角。
			fmt.Print("\033[2J\033[H")
			RenderSplashWithStatus(cfg.Status, cfg.ClientCfg.BaseURL)

		case lower == "version" || lower == "ver":
			fmt.Printf("thz %s\n", version)

		case strings.HasPrefix(lower, "cite "):
			// "cite 1" 或 "cite cite-2" 打开引用 PDF。
			if cfg.Client != nil {
				handleCite(cfg.ClientCfg, strings.TrimSpace(cmdLine[4:]), lastAnswer)
			} else {
				echo(cmdLine) // demo 模式提示未连接
			}

		case lower == "ingest":
			// 触发 ingest 并实时显示进度。
			if cfg.Client == nil {
				echo(cmdLine)
				continue
			}
			handleIngest(cfg)

		default:
			// 非内置命令：当作 THz 问题发给 RAG。
			if cfg.Client == nil {
				echo(cmdLine)
				continue
			}

			// 问答可能较慢，给 120 秒超时。
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)

			var streamUI askStreamUI
			streamUI.start()
			res, err := cfg.Client.AskStream(ctx, cmdLine, streamUI.onStatus, streamUI.onDelta)
			cancel()
			streamUI.finish()

			if err != nil {
				fmt.Printf("  %s请求失败: %v%s\n", gray, err, reset)
				continue
			}

			// HTTP 502 时 res.Err 非 nil（LLM 不可用）。
			if res.Err != nil {
				RenderLLMError(res.Err)
				continue
			}

			// 检索不足或校验失败时的拒答。
			if res.Refusal != nil {
				RenderRefusal(res.Refusal)
				lastAnswer = nil // 拒答无可用引用
				continue
			}

			if res.Answer != nil {
				if streamUI.streaming {
					// 答案正文已流式输出，仅补充引用与元信息。
					RenderAnswerCitations(res.Answer)
				} else {
					RenderAnswer(res.Answer)
				}
				lastAnswer = res.Answer // 供后续 cite 使用
			}
		}
	}
}

// RunREPLDemo 无 RAG 客户端的演示模式（兼容旧调用）。
func RunREPLDemo() {
	RunREPL(REPLConfig{}) // 零值 Config，Client 为 nil
}

// printHelp 打印内置命令帮助。
func printHelp(ragEnabled bool) {
	fmt.Println()
	fmt.Printf("  %s命令%s\n", bold, reset)
	fmt.Printf("  %shelp%s     显示帮助\n", cyan, reset)
	fmt.Printf("  %sclear%s    清屏并重新显示启动画面\n", cyan, reset)
	fmt.Printf("  %sversion%s  版本信息\n", cyan, reset)
	if ragEnabled {
		fmt.Printf("  %s<问题>%s  提交 THz 问题\n", cyan, reset)
		fmt.Printf("  %scite N%s   打开第 N 条引用 PDF\n", cyan, reset)
		fmt.Printf("  %singest%s   触发索引构建并实时显示进度\n", cyan, reset)
	}
	fmt.Printf("  %sexit%s     退出\n", cyan, reset)
	fmt.Println()
}

// echo demo 模式下回显用户输入并提示如何连接 RAG。
func echo(msg string) {
	fmt.Printf("  %s（demo）收到：%s%s\n", magenta, msg, reset)
	fmt.Printf("  %s未连接 RAG 服务，请设置 THZ_API_URL 并启动 thz-server。%s\n", dim, reset)
}

// handleIngest 触发 ingest 并实时显示进度条（单行刷新，避免重复行）。
func handleIngest(cfg REPLConfig) {
	fmt.Printf("\n  %s开始构建索引…%s\n", bold, reset)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	var ui ingestProgressUI
	err := cfg.Client.IngestAndWatch(ctx, func(p api.IngestProgress) {
		ui.render(p)
	})
	ui.clearLine()

	if err != nil {
		fmt.Printf("  %s请求失败: %v%s\n", gray, err, reset)
	}
	fmt.Println()
}
