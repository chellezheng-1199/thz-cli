// Package ui — 本文件实现终端行输入（含历史、Backspace、方向键）。
package ui

import (
	"bufio"   // 带缓冲的 Reader，ReadRune/ReadString
	"errors"  // 自定义 errLineCancelled
	"fmt"     // 格式化输出、Sprintf
	"io"      // io.EOF
	"os"      // os.Stdin
	"strings" // TrimRight

	"golang.org/x/term" // 跨平台终端 raw 模式（x/term 扩展库）
)

// errLineCancelled 表示用户 Ctrl+C 取消了当前行输入（非退出 REPL）。
var errLineCancelled = errors.New("line cancelled")

// LineReader 封装带命令历史的行输入逻辑。
type LineReader struct {
	history []string     // 已提交过的非空行，按时间顺序 append
	histIdx int          // 浏览历史时的索引；-1 表示未在浏览历史
	draft   string       // 按「上键」进入历史前，当前行未提交的草稿
	in      *bufio.Reader // 从 stdin 读 rune 的缓冲 reader
}

// NewLineReader 构造 LineReader，histIdx 初始 -1 表示「未浏览历史」。
func NewLineReader() *LineReader {
	return &LineReader{
		histIdx: -1,
		in:      bufio.NewReader(os.Stdin), // 包装标准输入
	}
}

// ReadLine 读一行用户输入；TTY 下支持 raw 模式与方向键历史。
func (r *LineReader) ReadLine(prompt string) (string, error) {
	fd := int(os.Stdin.Fd()) // Unix 文件描述符，term 包需要 int
	if !term.IsTerminal(fd) {
		return readLineFallback(prompt) // 管道/重定向：简单 ReadString('\n')
	}

	// MakeRaw 关闭行缓冲与回显处理，按键立即可读；失败则降级。
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return readLineFallback(prompt)
	}
	defer term.Restore(fd, oldState) // defer 保证函数返回时恢复终端，避免 shell 乱码

	var buf []rune // 当前行字符缓冲区，用 rune 支持中文
	r.histIdx = -1
	r.draft = ""

	// 闭包 refresh：重绘「提示符 + 当前 buf」整行（\r 回行首，\033[K 清到行尾）。
	refresh := func() {
		fmt.Print("\r\033[K" + prompt + string(buf))
	}

	fmt.Print(prompt)
	for {
		ch, _, err := r.in.ReadRune() // 读一个 Unicode 码点
		if err != nil {
			fmt.Println()
			return "", err
		}

		switch ch {
		case '\r', '\n': // 回车/换车：提交
			fmt.Println()
			line := string(buf)
			r.pushHistory(line)
			return line, nil

		case 3: // ASCII ETX = Ctrl+C
			if len(buf) > 0 {
				buf = buf[:0] // 清空 slice 但保留底层数组容量
				r.histIdx = -1
				r.draft = ""
				fmt.Print("\r\033[K^C\r\n")
				return "", errLineCancelled
			}
			fmt.Print("\r\033[K^C\r\n")
			return "", io.EOF // 空行 Ctrl+C 视为退出

		case 4: // Ctrl+D
			if len(buf) == 0 {
				fmt.Println()
				return "", io.EOF
			}
			buf = buf[:len(buf)-1] // 删最后一个 rune
			refresh()

		case 127, 8: // DEL 或 Backspace
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				refresh()
			}

		case 27: // ESC，方向键序列为 ESC [ A/B
			seq, err := readEscapeSeq(r.in)
			if err != nil {
				return "", err
			}
			switch seq {
			case "[A": // 上键
				if len(r.history) == 0 {
					continue
				}
				if r.histIdx == -1 {
					r.draft = string(buf)
					r.histIdx = len(r.history) // 从「最新一条的下一格」开始，第一次 -- 到 n-1
				}
				if r.histIdx > 0 {
					r.histIdx--
					buf = []rune(r.history[r.histIdx])
					refresh()
				}
			case "[B": // 下键
				if r.histIdx == -1 {
					continue
				}
				if r.histIdx < len(r.history)-1 {
					r.histIdx++
					buf = []rune(r.history[r.histIdx])
				} else {
					r.histIdx = -1
					buf = []rune(r.draft)
				}
				refresh()
			}

		default:
			if ch >= 32 && ch != 127 { // 可打印 ASCII 及以上（含中文 rune）
				buf = append(buf, ch)
				fmt.Print(string(ch)) // 即时回显
			}
		}
	}
}

// pushHistory 将非空且不重复于上一条的历史写入 history。
func (r *LineReader) pushHistory(line string) {
	line = trimLine(line)
	if line == "" {
		return
	}
	n := len(r.history)
	if n > 0 && r.history[n-1] == line {
		return // 与最后一条相同则不重复存
	}
	r.history = append(r.history, line) // append 可能触发 slice 扩容
}

// readEscapeSeq 读取 ESC 后的 CSI，如 [A（上键）。
func readEscapeSeq(r *bufio.Reader) (string, error) {
	next, _, err := r.ReadRune()
	if err != nil {
		return "", err
	}
	if next != '[' {
		return "", nil // 非标准方向键序列，忽略
	}
	final, _, err := r.ReadRune()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("[%c", final), nil
}

// readLineFallback 非 TTY 时的简单行读（无历史、无 raw）。
func readLineFallback(prompt string) (string, error) {
	fmt.Print(prompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil // Windows 可能是 \r\n
}

// trimLine 去掉行首行尾空白与换行（不 trim 中间空格）。
func trimLine(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end] // 子串切片，共享底层字节数组
}
