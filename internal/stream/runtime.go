package stream

import (
	"context"
	"strings"
	"sync"

	"github.com/AlexMeiko/guchat/internal/entity"
)

type ToolCallSnapshot struct {
	ID           int64
	ProviderID   string
	Name         string
	Arguments    string
	Result       string
	Status       string
	ErrorMessage string
	Round        int
	Seq          int
}

type RoundSnapshot struct {
	Round            int
	Content          string
	ReasoningContent string
}

type StreamChunk struct {
	Round int
	Data  string
}

type chunkBuilder struct {
	round int
	data  strings.Builder
}

type Snapshot struct {
	MessageID        string
	Status           string
	Content          string
	ReasoningContent string
	Rounds           []RoundSnapshot
	ContentChunks    []StreamChunk
	ReasoningChunks  []StreamChunk
	ToolCalls        []ToolCallSnapshot
	ErrorMessage     string
}

type Task struct {
	mu               sync.RWMutex
	messageID        string
	status           string
	currentRound     int
	content          strings.Builder
	reasoningContent strings.Builder
	contentChunks    []*chunkBuilder
	reasoningChunks  []*chunkBuilder
	toolCalls        []ToolCallSnapshot
	errorMessage     string
	cancel           context.CancelFunc
	hasSignal        bool
}

func NewTask(messageID string, cancel context.CancelFunc) *Task {
	return &Task{
		messageID: messageID,
		status:    entity.MessageStatusPending,
		cancel:    cancel,
	}
}

func (t *Task) Start() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.status != entity.MessageStatusPending {
		return false
	}

	t.status = entity.MessageStatusStreaming
	return true
}

func (t *Task) Cancel(errMsg string) {
	t.mu.Lock()

	if t.status == entity.MessageStatusDone || t.status == entity.MessageStatusFailed {
		t.mu.Unlock()
		return
	}

	t.status = entity.MessageStatusFailed
	t.errorMessage = errMsg
	cancel := t.cancel
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (t *Task) Done() {
	t.mu.Lock()
	defer t.mu.Unlock()

	// cancelled
	if t.status == entity.MessageStatusFailed {
		return
	}

	t.status = entity.MessageStatusDone
	t.errorMessage = ""
}

func (t *Task) Failed(errMsg string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// cancelled
	if t.status == entity.MessageStatusFailed && t.errorMessage != "" {
		return
	}

	t.status = entity.MessageStatusFailed
	t.errorMessage = errMsg
}

func (t *Task) Signal() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.hasSignal = true
}

func (t *Task) ConsumeSignal() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.hasSignal {
		return false
	}

	t.hasSignal = false
	return true
}

func appendChunk(chunks *[]*chunkBuilder, round int, delta string) {
	if len(*chunks) > 0 && (*chunks)[len(*chunks)-1].round == round {
		(*chunks)[len(*chunks)-1].data.WriteString(delta)
		return
	}
	b := &chunkBuilder{round: round}
	b.data.WriteString(delta)
	*chunks = append(*chunks, b)
}

func (t *Task) BeginRound(round int) {
	if round <= 0 {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.currentRound = round
}

func (t *Task) AppendContent(delta string) {
	if delta == "" {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.content.WriteString(delta)
	appendChunk(&t.contentChunks, t.currentRound, delta)
}

// AppendContentMarker 写入仅用于兼容旧前端的标记（例如 <!--tool_call:...-->），
// 不归属任何具体生成轮次（round=0），避免污染按轮切分的正文。
func (t *Task) AppendContentMarker(marker string) {
	if marker == "" {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.content.WriteString(marker)
	appendChunk(&t.contentChunks, 0, marker)
}

func (t *Task) AppendReasoningContent(delta string) {
	if delta == "" {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.reasoningContent.WriteString(delta)
	appendChunk(&t.reasoningChunks, t.currentRound, delta)
}

func (t *Task) AddToolCall(call ToolCallSnapshot) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.toolCalls = append(t.toolCalls, call)
}

func (t *Task) UpdateToolCallRunning(id int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for i := range t.toolCalls {
		if t.toolCalls[i].ID == id {
			t.toolCalls[i].Status = entity.ToolCallStatusRunning
			return
		}
	}
}

func (t *Task) UpdateToolCallDone(id int64, result string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for i := range t.toolCalls {
		if t.toolCalls[i].ID == id {
			t.toolCalls[i].Status = entity.ToolCallStatusDone
			t.toolCalls[i].Result = result
			return
		}
	}
}

func (t *Task) UpdateToolCallFailed(id int64, result string, errorMessage string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for i := range t.toolCalls {
		if t.toolCalls[i].ID == id {
			t.toolCalls[i].Status = entity.ToolCallStatusFailed
			t.toolCalls[i].Result = result
			t.toolCalls[i].ErrorMessage = errorMessage
			return
		}
	}
}

func snapshotChunks(builders []*chunkBuilder) []StreamChunk {
	if len(builders) == 0 {
		return nil
	}
	out := make([]StreamChunk, len(builders))
	for i, b := range builders {
		out[i] = StreamChunk{
			Round: b.round,
			Data:  b.data.String(),
		}
	}
	return out
}

func buildRoundSnapshots(contentChunks, reasoningChunks []StreamChunk) []RoundSnapshot {
	if len(contentChunks) == 0 && len(reasoningChunks) == 0 {
		return nil
	}

	byRound := make(map[int]*RoundSnapshot)
	order := make([]int, 0)
	ensure := func(round int) *RoundSnapshot {
		item, exists := byRound[round]
		if !exists {
			item = &RoundSnapshot{Round: round}
			byRound[round] = item
			order = append(order, round)
		}
		return item
	}

	for _, chunk := range reasoningChunks {
		if chunk.Round <= 0 || chunk.Data == "" {
			continue
		}
		ensure(chunk.Round).ReasoningContent += chunk.Data
	}
	for _, chunk := range contentChunks {
		if chunk.Round <= 0 || chunk.Data == "" {
			continue
		}
		ensure(chunk.Round).Content += chunk.Data
	}

	if len(order) == 0 {
		return nil
	}

	// 插入排序保证按 Round 升序
	for i := 1; i < len(order); i++ {
		key := order[i]
		j := i - 1
		for j >= 0 && order[j] > key {
			order[j+1] = order[j]
			j--
		}
		order[j+1] = key
	}

	rounds := make([]RoundSnapshot, len(order))
	for i, round := range order {
		rounds[i] = *byRound[round]
	}
	return rounds
}

func (t *Task) Snapshot() Snapshot {
	t.mu.RLock()
	defer t.mu.RUnlock()

	toolCalls := make([]ToolCallSnapshot, len(t.toolCalls))
	copy(toolCalls, t.toolCalls)

	contentChunks := snapshotChunks(t.contentChunks)
	reasoningChunks := snapshotChunks(t.reasoningChunks)

	return Snapshot{
		MessageID:        t.messageID,
		Status:           t.status,
		Content:          t.content.String(),
		ReasoningContent: t.reasoningContent.String(),
		Rounds:           buildRoundSnapshots(contentChunks, reasoningChunks),
		ContentChunks:    contentChunks,
		ReasoningChunks:  reasoningChunks,
		ToolCalls:        toolCalls,
		ErrorMessage:     t.errorMessage,
	}
}

type Event struct {
	Type      EventType
	MessageID string
	Message   *entity.Message
	Task      *Task
}

type Manager struct {
	mu          sync.RWMutex
	tasks       map[string]*Task
	subscribers map[string]map[chan Event]struct{}
}

func NewManager() *Manager {
	return &Manager{
		tasks:       make(map[string]*Task),
		subscribers: make(map[string]map[chan Event]struct{}),
	}
}

func (m *Manager) Has(conversationID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ok := m.tasks[conversationID]
	return ok
}

func (m *Manager) Signal(conversationID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	task, ok := m.tasks[conversationID]
	if !ok {
		return false
	}

	task.Signal()
	return true
}

func (m *Manager) Create(conversationID, messageID string, cancel context.CancelFunc) *Task {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.tasks[conversationID] != nil {
		return nil
	}

	m.tasks[conversationID] = NewTask(messageID, cancel)
	return m.tasks[conversationID]
}

func (m *Manager) Switch(conversationID, messageID, nextMessageID string) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, ok := m.tasks[conversationID]
	if !ok || current.messageID != messageID {
		return nil, false
	}

	current.mu.RLock()
	next := NewTask(nextMessageID, current.cancel)
	next.hasSignal = current.hasSignal
	current.mu.RUnlock()

	m.tasks[conversationID] = next
	return next, true
}

func (m *Manager) Get(conversationID, messageID string) (*Task, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	task, ok := m.tasks[conversationID]
	if !ok || task.messageID != messageID {
		return nil, false
	}
	return task, ok
}

func (m *Manager) CancelIfCurrent(conversationID, messageID, msg string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	task, ok := m.tasks[conversationID]
	if !ok {
		return "", false
	}
	if task.messageID != messageID {
		return task.messageID, false
	}

	task.Cancel(msg)
	return task.messageID, true
}

func (m *Manager) Delete(conversationID, messageID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	task, ok := m.tasks[conversationID]
	if !ok || task.messageID != messageID {
		return false
	}

	delete(m.tasks, conversationID)
	return true
}

func (m *Manager) Subscribe(conversationID string) (
	current *Task,
	events <-chan Event,
	unsubscribe func(),
) {
	eventChan := make(chan Event, 16)

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.subscribers[conversationID] == nil {
		m.subscribers[conversationID] = make(map[chan Event]struct{})
	}

	m.subscribers[conversationID][eventChan] = struct{}{}
	var once sync.Once

	unsubscribe = func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()

			subscribers := m.subscribers[conversationID]
			if subscribers == nil {
				return
			}

			if _, ok := subscribers[eventChan]; !ok {
				// Publish 已经移除并关闭了这个 channel
				return
			}

			// 删对应的订阅 channel
			delete(subscribers, eventChan)

			//如果这个会话都没人订阅了，就直接把第二维map删掉
			if len(subscribers) == 0 {
				delete(m.subscribers, conversationID)
			}

			close(eventChan)
		})
	}

	current = m.tasks[conversationID]
	return current, eventChan, unsubscribe
}

func (m *Manager) Publish(conversationID string, event Event) {
	m.mu.Lock()
	defer m.mu.Unlock()

	subscribers := m.subscribers[conversationID]

	for eventChan := range subscribers {
		select {
		case eventChan <- event:
		default:
			// 慢连接无法继续接收，关闭它让客户端重连并重新同步
			delete(subscribers, eventChan)
			close(eventChan)
		}
	}

	if len(subscribers) == 0 {
		delete(m.subscribers, conversationID)
	}
}
