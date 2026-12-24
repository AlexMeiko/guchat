package handler

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexMeiko/guchat/internal/model"
	"github.com/AlexMeiko/guchat/internal/stream"
	"github.com/gin-gonic/gin"
)

type parsedSSEEvent struct {
	Event string
	Raw   string
	Data  model.GenerationEvent
}

func parseSSEEvents(t *testing.T, body string) []parsedSSEEvent {
	t.Helper()
	blocks := strings.Split(strings.TrimSpace(body), "\n\n")
	if strings.TrimSpace(body) == "" {
		return nil
	}
	events := make([]parsedSSEEvent, 0, len(blocks))
	for _, block := range blocks {
		var ev parsedSSEEvent
		for _, line := range strings.Split(block, "\n") {
			if strings.HasPrefix(line, "event: ") {
				ev.Event = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				ev.Raw = strings.TrimPrefix(line, "data: ")
				if err := json.Unmarshal([]byte(ev.Raw), &ev.Data); err != nil {
					t.Fatalf("unmarshal SSE data %q: %v", ev.Raw, err)
				}
			}
		}
		events = append(events, ev)
	}
	return events
}

func TestWriteChunkDeltasMultiRoundAndReconnect(t *testing.T) {
	gin.SetMode(gin.TestMode)

	task := stream.NewTask("msg-1", nil)
	task.Start()

	task.BeginRound(1)
	task.AppendContent("前半句")

	// Simulate reconnect mid-Round-1: snapshot initializes cursor at end of current chunks.
	snap1 := task.Snapshot()
	cursor := cursorAtEnd(snap1.ContentChunks)

	// Before the next tick: Round 1 finishes, tool marker is written, Round 2 starts.
	task.AppendContent("后半句")
	task.AppendContentMarker("\n\n<!--tool_call:call_1-->\n\n")
	task.BeginRound(2)
	task.AppendContent("最终答复")

	snap2 := task.Snapshot()

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)

	if err := writeChunkDeltas(ctx, generationEventDelta, snap2.MessageID, snap2.ContentChunks, &cursor); err != nil {
		t.Fatalf("writeChunkDeltas error: %v", err)
	}

	events := parseSSEEvents(t, rec.Body.String())
	if len(events) != 3 {
		t.Fatalf("expected 3 delta events, got %d: %+v", len(events), events)
	}

	if events[0].Event != generationEventDelta || events[0].Data.Round != 1 || events[0].Data.Delta != "后半句" {
		t.Fatalf("event[0] = %+v, want round=1 delta='后半句'", events[0])
	}
	if events[1].Data.Round != 0 || events[1].Data.Delta != "\n\n<!--tool_call:call_1-->\n\n" {
		t.Fatalf("event[1] = %+v, want marker with round=0", events[1])
	}
	if strings.Contains(events[1].Raw, `"round"`) {
		t.Fatalf("expected marker delta JSON to omit round field, got %s", events[1].Raw)
	}
	if events[2].Data.Round != 2 || events[2].Data.Delta != "最终答复" {
		t.Fatalf("event[2] = %+v, want round=2 delta='最终答复'", events[2])
	}

	// Reconstructed content from initial snapshot + incremental deltas must match byte-for-byte.
	rebuilt := snap1.Content + events[0].Data.Delta + events[1].Data.Delta + events[2].Data.Delta
	if rebuilt != snap2.Content {
		t.Fatalf("rebuilt content %q != snapshot content %q", rebuilt, snap2.Content)
	}

	// Subsequent tick with no new data emits nothing.
	rec2 := httptest.NewRecorder()
	ctx2, _ := gin.CreateTestContext(rec2)
	if err := writeChunkDeltas(ctx2, generationEventDelta, snap2.MessageID, snap2.ContentChunks, &cursor); err != nil {
		t.Fatalf("second writeChunkDeltas error: %v", err)
	}
	if rec2.Body.Len() != 0 {
		t.Fatalf("expected empty output on unchanged chunks, got %q", rec2.Body.String())
	}
}

func TestNewGenerationSnapshotEventIncludesRounds(t *testing.T) {
	ev := newGenerationSnapshotEvent(
		"msg-1",
		"streaming",
		"r1\n\n<!--tool_call:c1-->\n\nr2",
		"t1t2",
		"",
		[]stream.RoundSnapshot{
			{Round: 1, Content: "r1", ReasoningContent: "t1"},
			{Round: 2, Content: "r2", ReasoningContent: "t2"},
		},
		nil,
	)

	if len(ev.Rounds) != 2 || ev.Rounds[0].Round != 1 || ev.Rounds[1].ReasoningContent != "t2" {
		t.Fatalf("unexpected snapshot rounds: %+v", ev.Rounds)
	}

	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if !strings.Contains(string(raw), `"rounds":[`) {
		t.Fatalf("expected rounds in snapshot JSON, got %s", string(raw))
	}
}
