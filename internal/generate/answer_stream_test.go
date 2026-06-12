package generate

import (
	"strings"
	"testing"
)

func TestAnswerStreamExtractor_Feed(t *testing.T) {
	var got strings.Builder
	ext := &AnswerStreamExtractor{}
	feed := func(s string) {
		if part := ext.Feed(s); part != "" {
			got.WriteString(part)
		}
	}

	feed(`{"claims":[{"text":"x","chunk_ids":["c1"]}],`)
	feed(`"answer":"第一段`)
	feed(`文字`)
	feed(`"}`)

	want := "第一段文字"
	if got.String() != want {
		t.Fatalf("got %q want %q", got.String(), want)
	}
}

func TestAnswerStreamExtractor_AnswerFirst(t *testing.T) {
	ext := &AnswerStreamExtractor{}
	out := ext.Feed(`{"answer":"你好`)
	if out != "你好" {
		t.Fatalf("got %q", out)
	}
	if ext.Feed(`世界"}`) != "世界" {
		t.Fatalf("second feed failed")
	}
}
