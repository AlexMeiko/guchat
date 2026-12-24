package stream

import (
	"reflect"
	"testing"
)

func TestTaskRoundsAndChunksSnapshot(t *testing.T) {
	task := NewTask("msg-1", nil)
	if !task.Start() {
		t.Fatal("expected Start to succeed")
	}

	task.BeginRound(1)
	task.AppendReasoningContent("先思考")
	task.AppendReasoningContent("一下")
	task.AppendContent("查一下")
	task.AppendContent("天气。")
	task.AppendContentMarker("\n\n<!--tool_call:call_1-->\n\n")

	task.BeginRound(2)
	task.AppendReasoningContent("整理结果")
	task.AppendContent("今天晴天。")

	snap := task.Snapshot()

	wantContent := "查一下天气。\n\n<!--tool_call:call_1-->\n\n今天晴天。"
	if snap.Content != wantContent {
		t.Fatalf("Content = %q, want %q", snap.Content, wantContent)
	}

	wantReasoning := "先思考一下整理结果"
	if snap.ReasoningContent != wantReasoning {
		t.Fatalf("ReasoningContent = %q, want %q", snap.ReasoningContent, wantReasoning)
	}

	wantRounds := []RoundSnapshot{
		{
			Round:            1,
			Content:          "查一下天气。",
			ReasoningContent: "先思考一下",
		},
		{
			Round:            2,
			Content:          "今天晴天。",
			ReasoningContent: "整理结果",
		},
	}
	if !reflect.DeepEqual(snap.Rounds, wantRounds) {
		t.Fatalf("Rounds = %+v, want %+v", snap.Rounds, wantRounds)
	}

	wantContentChunks := []StreamChunk{
		{Round: 1, Data: "查一下天气。"},
		{Round: 0, Data: "\n\n<!--tool_call:call_1-->\n\n"},
		{Round: 2, Data: "今天晴天。"},
	}
	if !reflect.DeepEqual(snap.ContentChunks, wantContentChunks) {
		t.Fatalf("ContentChunks = %+v, want %+v", snap.ContentChunks, wantContentChunks)
	}

	wantReasoningChunks := []StreamChunk{
		{Round: 1, Data: "先思考一下"},
		{Round: 2, Data: "整理结果"},
	}
	if !reflect.DeepEqual(snap.ReasoningChunks, wantReasoningChunks) {
		t.Fatalf("ReasoningChunks = %+v, want %+v", snap.ReasoningChunks, wantReasoningChunks)
	}
}

func TestTaskRoundsReasoningOnlyAndEmpty(t *testing.T) {
	task := NewTask("msg-2", nil)
	if snap := task.Snapshot(); snap.Rounds != nil {
		t.Fatalf("expected nil Rounds on empty task, got %+v", snap.Rounds)
	}

	task.BeginRound(1)
	task.AppendReasoningContent("只思考不说话")
	task.AppendContentMarker("\n\n<!--tool_call:call_1-->\n\n")
	task.BeginRound(2)
	task.AppendContent("直接回答")

	snap := task.Snapshot()
	wantRounds := []RoundSnapshot{
		{Round: 1, ReasoningContent: "只思考不说话"},
		{Round: 2, Content: "直接回答"},
	}
	if !reflect.DeepEqual(snap.Rounds, wantRounds) {
		t.Fatalf("Rounds = %+v, want %+v", snap.Rounds, wantRounds)
	}
}
