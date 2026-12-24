package handler

import (
	"reflect"
	"testing"

	"github.com/AlexMeiko/guchat/internal/entity"
	"github.com/AlexMeiko/guchat/internal/model"
)

func TestBuildMessageRoundsUTF8AndMarkers(t *testing.T) {
	r1Content := "先查一下资料 🔍"
	marker := "\n\n<!--tool_call:call_1-->\n\n"
	r2Content := "查到了：结果正常 ✅"
	fullContent := r1Content + marker + r2Content

	r1Reasoning := "第一轮推理：需要调用搜索工具。"
	r2Reasoning := "第二轮推理：根据结果汇总。"
	fullReasoning := r1Reasoning + r2Reasoning

	records := []entity.GenerationRound{
		{
			Round:                1,
			ContentStartOffset:   0,
			ContentEndOffset:     len(r1Content),
			ReasoningStartOffset: 0,
			ReasoningEndOffset:   len(r1Reasoning),
		},
		{
			Round:                2,
			ContentStartOffset:   len(r1Content) + len(marker),
			ContentEndOffset:     len(fullContent),
			ReasoningStartOffset: len(r1Reasoning),
			ReasoningEndOffset:   len(fullReasoning),
		},
	}

	got := buildMessageRounds(fullContent, fullReasoning, records)
	want := []model.MessageRound{
		{
			Round:            1,
			Content:          r1Content,
			ReasoningContent: r1Reasoning,
		},
		{
			Round:            2,
			Content:          r2Content,
			ReasoningContent: r2Reasoning,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildMessageRounds() = %+v, want %+v", got, want)
	}
}

func TestBuildMessageRoundsFallbackOnInvalidOffsets(t *testing.T) {
	if got := buildMessageRounds("hello", "", nil); got != nil {
		t.Fatalf("expected nil for empty records, got %+v", got)
	}

	// Out of bounds (e.g., streaming message whose DB content is still empty)
	outOfBounds := []entity.GenerationRound{
		{Round: 1, ContentStartOffset: 0, ContentEndOffset: 10},
	}
	if got := buildMessageRounds("", "", outOfBounds); got != nil {
		t.Fatalf("expected nil for out-of-bounds offset, got %+v", got)
	}

	// Mid-UTF-8 rune boundary (Chinese char "中" is 3 bytes)
	midRune := []entity.GenerationRound{
		{Round: 1, ContentStartOffset: 0, ContentEndOffset: 1},
	}
	if got := buildMessageRounds("中文", "", midRune); got != nil {
		t.Fatalf("expected nil for invalid UTF-8 slice, got %+v", got)
	}
}
