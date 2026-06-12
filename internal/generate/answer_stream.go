// Package generate — 从流式 JSON token 中增量提取 answer 字段正文。
package generate

import "strings"

// AnswerStreamExtractor 累积 LLM 流式 JSON 片段，仅输出 answer 字符串的新增部分。
type AnswerStreamExtractor struct {
	buf           strings.Builder
	answerEmitted int // 已输出的 answer 字符数（rune）
}

// Feed 喂入一段原始 JSON token，返回本次新增的 answer 正文（可能为空）。
func (e *AnswerStreamExtractor) Feed(delta string) string {
	if delta == "" {
		return ""
	}
	e.buf.WriteString(delta)
	return e.extractNew()
}

func (e *AnswerStreamExtractor) extractNew() string {
	raw := e.buf.String()
	start := findAnswerValueStart(raw)
	if start < 0 {
		return ""
	}
	partial := decodePartialJSONString(raw[start:])
	runes := []rune(partial)
	if len(runes) <= e.answerEmitted {
		return ""
	}
	out := string(runes[e.answerEmitted:])
	e.answerEmitted = len(runes)
	return out
}

// findAnswerValueStart 定位 "answer":" 后字符串内容的起始下标。
func findAnswerValueStart(s string) int {
	key := `"answer"`
	idx := strings.Index(s, key)
	if idx < 0 {
		return -1
	}
	i := idx + len(key)
	for i < len(s) && isJSONSpace(s[i]) {
		i++
	}
	if i >= len(s) || s[i] != ':' {
		return -1
	}
	i++
	for i < len(s) && isJSONSpace(s[i]) {
		i++
	}
	if i >= len(s) || s[i] != '"' {
		return -1
	}
	return i + 1
}

func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\n' || b == '\r' || b == '\t'
}

// decodePartialJSONString 解码 JSON 字符串值（可未完成，无收尾引号）。
func decodePartialJSONString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			if i+1 >= len(s) {
				break
			}
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			default:
				b.WriteByte(s[i+1])
			}
			i++
			continue
		}
		if c == '"' {
			break
		}
		b.WriteByte(c)
	}
	return b.String()
}
