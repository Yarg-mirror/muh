package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/store"
)

type fakePeers struct {
	list []mesh.PeerInfo
}

func (f *fakePeers) PeerInfos() []mesh.PeerInfo { return f.list }
func (f *fakePeers) Connect(string) error       { return nil }

type fakeSender struct{}

func (fakeSender) SendMsg(string, string) error { return nil }
func (fakeSender) Connect(string) error         { return nil }

type fakeMessages struct{}

func (fakeMessages) Messages(int, int) ([]store.Message, error) { return nil, nil }
func (fakeMessages) MessagesLimboBySender(string) ([]store.Message, error) {
	return []store.Message{}, nil
}

func (fakeMessages) MessagesDesc(int, int) ([]store.Message, error) {
	return nil, nil
}

type fakeLogs struct{}

func (fakeLogs) Recent(int) []json.RawMessage { return nil }

func newEventWeb(t *testing.T, broker *Broker, peers *fakePeers, apiOnly bool) *http.Server {
	t.Helper()
	return New("", fakeSender{}, nil, nil, fakeMessages{}, nil, peers, fakeLogs{},
		broker, "node", apiOnly, nil)
}

func readLine(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read SSE line: %v", err)
	}
	return strings.TrimSuffix(line, "\n")
}

func readFrame(t *testing.T, reader *bufio.Reader) []string {
	t.Helper()
	var lines []string
	for {
		line := readLine(t, reader)
		if line == "" {
			return lines
		}
		lines = append(lines, line)
	}
}

func TestBrokerPublishSubscribe(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()

	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("first subscription refused")
	}
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"id":1}`)})

	select {
	case event := <-events:
		if event.ID != 1 || event.Type != mesh.EventMessage ||
			string(event.Data) != `{"id":1}` {
			t.Fatalf("unexpected event: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("event not delivered")
	}

	unsubscribe()
	if _, open := <-events; open {
		t.Fatal("channel still open after unsubscribe")
	}
	unsubscribe()
}

func TestBrokerForwardsMessageFailed(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()

	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	defer unsubscribe()

	broker.Publish(Event{
		Type: mesh.EventMessageFailed,
		Data: json.RawMessage(`{"checksum":"sum"}`),
	})
	select {
	case event := <-events:
		if event.Type != mesh.EventMessageFailed {
			t.Fatalf("event type = %q", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("failure event not delivered")
	}
}

func TestBrokerRefusesFifthStream(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()

	closes := make([]func(), 0, maxEventClients)
	for i := range maxEventClients {
		_, unsubscribe, ok := broker.Subscribe()
		if !ok {
			t.Fatalf("subscription %d refused", i+1)
		}
		closes = append(closes, unsubscribe)
	}
	if _, _, ok := broker.Subscribe(); ok {
		t.Fatal("fifth stream accepted")
	}
	for _, unsubscribe := range closes {
		unsubscribe()
	}
}

func TestBrokerClosesSlowSubscriber(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()

	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	defer unsubscribe()
	for range 2048 {
		broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{}`)})
	}

	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, open := <-events:
			if !open {
				return
			}
		case <-timeout:
			t.Fatal("slow subscriber was not closed")
		}
	}
}

func TestBrokerClose(t *testing.T) {
	broker := NewBroker()
	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	broker.Close()
	if _, open := <-events; open {
		t.Fatal("channel still open after Close")
	}
	broker.Publish(Event{Type: mesh.EventLog, Data: json.RawMessage(`{}`)})
	unsubscribe()
	if _, _, ok := broker.Subscribe(); ok {
		t.Fatal("subscription accepted after Close")
	}
}

func TestWriteEventFrame(t *testing.T) {
	rec := httptest.NewRecorder()
	err := streamSink{w: rec, flusher: rec}.writeEvent(Event{
		ID:   7,
		Type: mesh.EventMessage,
		Data: json.RawMessage(`{"id":1}`),
	})
	if err != nil {
		t.Fatalf("writeEvent: %v", err)
	}
	want := "id: 7\nevent: message\ndata: {\"id\":1}\n\n"
	if got := rec.Body.String(); got != want {
		t.Fatalf("frame = %q, want %q", got, want)
	}

	rec = httptest.NewRecorder()
	if err := (streamSink{w: rec, flusher: rec}).writeEvent(Event{Type: "heartbeat"}); err != nil {
		t.Fatalf("writeEvent heartbeat: %v", err)
	}
	if got, want := rec.Body.String(), "event: heartbeat\ndata: {}\n\n"; got != want {
		t.Fatalf("heartbeat = %q, want %q", got, want)
	}
}

func TestEventStreamInitialPeersAndMessage(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	peers := &fakePeers{list: []mesh.PeerInfo{
		{Address: "127.0.0.1:9999", Name: "bob"},
	}}
	webServer := newEventWeb(t, broker, peers, false)
	testServer := httptest.NewServer(webServer.Handler)
	defer testServer.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(testServer.URL + "/api/v1/events")
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Fatalf("content-type = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("cache-control = %q", got)
	}
	if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("x-accel-buffering = %q", got)
	}

	reader := bufio.NewReader(resp.Body)
	if got := readFrame(t, reader); len(got) != 1 || got[0] != "retry: 3000" {
		t.Fatalf("retry frame = %q", got)
	}
	frame := readFrame(t, reader)
	if len(frame) != 3 || frame[1] != "event: peers" {
		t.Fatalf("initial frame = %q", frame)
	}
	if !strings.Contains(frame[2], `"address":"127.0.0.1:9999"`) {
		t.Fatalf("initial peers data = %q", frame[2])
	}

	broker.Publish(Event{
		Type: mesh.EventMessage,
		Data: json.RawMessage(`{"id":2,"message":"hi"}`),
	})
	frame = readFrame(t, reader)
	if len(frame) != 3 || frame[1] != "event: message" ||
		frame[2] != `data: {"id":2,"message":"hi"}` {
		t.Fatalf("message frame = %q", frame)
	}
}

func TestEventStreamRefusesFifthClient(t *testing.T) {
	logStore := log.NewStore(log.HistorySize)
	previousLogger := slog.Default()
	log.SetDefault(log.NewLoggerWithStore(io.Discard, logStore, "debug"))
	defer slog.SetDefault(previousLogger)

	broker := NewBroker()
	defer broker.Close()
	peers := &fakePeers{}
	webServer := newEventWeb(t, broker, peers, false)

	closes := make([]func(), 0, maxEventClients)
	for i := range maxEventClients {
		_, unsubscribe, ok := broker.Subscribe()
		if !ok {
			t.Fatalf("subscription %d refused", i+1)
		}
		closes = append(closes, unsubscribe)
	}
	defer func() {
		for _, unsubscribe := range closes {
			unsubscribe()
		}
	}()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	found := false
	for _, record := range logStore.Recent(0) {
		if strings.Contains(string(record), "event stream refused") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("refused event stream was not logged")
	}
}

func TestEventStreamMethodRejected(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	webServer := newEventWeb(t, broker, &fakePeers{}, false)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestEventStreamAvailableInAPIMode(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	webServer := newEventWeb(t, broker, &fakePeers{}, true)
	testServer := httptest.NewServer(webServer.Handler)
	defer testServer.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(testServer.URL + "/api/v1/events")
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	if got := readFrame(t, reader); len(got) != 1 || got[0] != "retry: 3000" {
		t.Fatalf("retry frame = %q", got)
	}
}

func TestEventStreamUnavailableWithoutBroker(t *testing.T) {
	webServer := newEventWeb(t, nil, &fakePeers{}, false)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestBrokerHandlesPeerBurst(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()

	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	defer unsubscribe()

	const peers = 200
	for i := range peers {
		data := json.RawMessage(fmt.Sprintf(
			`{"address":"127.0.0.1:%d","status":"online"}`, 20000+i))
		broker.Publish(Event{Type: mesh.EventPeer, Data: data})
	}

	seen := make(map[string]bool, peers)
	timeout := time.After(2 * time.Second)
	for len(seen) < peers {
		select {
		case event := <-events:
			if event.Type != mesh.EventPeer {
				continue
			}
			var info struct {
				Address string `json:"address"`
			}
			if err := json.Unmarshal(event.Data, &info); err != nil {
				t.Fatalf("unmarshal peer event: %v", err)
			}
			seen[info.Address] = true
		case <-timeout:
			t.Fatalf("received %d/%d peer events", len(seen), peers)
		}
	}
}

func TestMessagePostPublishesOnce(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv, err := mesh.New(0, "alice", mesh.ModeNode)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	service := messaging.New(srv, st, st)
	defer srv.Close()

	broker := NewBroker()
	defer broker.Close()
	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	defer unsubscribe()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("connect: %v", err)
	}
	srv.SetEventSink(broker)

	webServer := New("", service, service, service, st, st, srv, fakeLogs{}, broker, "alice", false, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/message",
		strings.NewReader(`{"address":"127.0.0.1:59999","message":"hi"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	webServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	select {
	case event := <-events:
		if event.Type != mesh.EventMessage {
			t.Fatalf("event type = %q, want message", event.Type)
		}
		var msg store.Message
		if err := json.Unmarshal(event.Data, &msg); err != nil {
			t.Fatalf("unmarshal message: %v", err)
		}
		if msg.Message != "hi" || msg.ID == 0 {
			t.Fatalf("unexpected message event: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("message event not published")
	}

	select {
	case event := <-events:
		t.Fatalf("duplicate event published: %+v", event)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestBrokerFlushesBufferedLogEvents(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	events, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	defer unsubscribe()
	for n := 1; n <= 3; n++ {
		broker.Publish(Event{
			Type: mesh.EventLog,
			Data: json.RawMessage(fmt.Sprintf(`{"n":%d}`, n)),
		})
	}
	for n := 1; n <= 3; n++ {
		select {
		case event := <-events:
			if event.Type != mesh.EventLog || string(event.Data) != fmt.Sprintf(`{"n":%d}`, n) {
				t.Fatalf("event %d = %+v, want log n=%d", n, event, n)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for log event %d", n)
		}
	}
}

func TestPendingEventsLogOverflowKeepsNewest(t *testing.T) {
	pending := newPendingEvents()
	total := maxPendingLogs + 10
	for n := range total {
		pending.addLog(Event{
			Type: mesh.EventLog,
			Data: json.RawMessage(fmt.Sprintf(`{"n":%d}`, n)),
		})
	}
	if len(pending.logs) != maxPendingLogs {
		t.Fatalf("buffered logs = %d, want %d", len(pending.logs), maxPendingLogs)
	}
	first := string(pending.logs[0].Data)
	last := string(pending.logs[len(pending.logs)-1].Data)
	if first != `{"n":10}` || last != fmt.Sprintf(`{"n":%d}`, total-1) {
		t.Fatalf("kept range %s..%s, want {\"n\":10}..{\"n\":%d}", first, last, total-1)
	}
}

type errWriter struct{ header http.Header }

func (w *errWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}
func (w *errWriter) Write([]byte) (int, error) { return 0, errors.New("write boom") }
func (w *errWriter) WriteHeader(int)           {}
func (w *errWriter) Flush()                    {}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	buf := &bytes.Buffer{}
	log.SetDefault(log.NewLoggerWithStore(buf, io.Discard, "debug"))
	return buf
}

func TestEventLoopLogsClientDisconnect(t *testing.T) {
	buf := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		eventLoop(newStreamSink(rec, rec), make(chan Event), req)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("eventLoop did not exit on context cancel")
	}
	out := buf.String()
	if !strings.Contains(out, "event stream closed") || !strings.Contains(out, "client disconnected") {
		t.Fatalf("log = %q, want client disconnected exit line", out)
	}
}

func TestEventLoopLogsBrokerClosed(t *testing.T) {
	buf := captureLog(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	rec := httptest.NewRecorder()
	events := make(chan Event)
	close(events)
	eventLoop(newStreamSink(rec, rec), events, req)
	if out := buf.String(); !strings.Contains(out, "broker closed") {
		t.Fatalf("log = %q, want broker closed exit line", out)
	}
}

func TestEventLoopLogsWriteFailure(t *testing.T) {
	buf := captureLog(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	events := make(chan Event, 1)
	events <- Event{Type: mesh.EventMessage, Data: json.RawMessage(`{}`)}
	eventLoop(streamSink{w: &errWriter{}, flusher: &errWriter{}}, events, req)
	out := buf.String()
	if !strings.Contains(out, "event stream write failed") || !strings.Contains(out, "write boom") {
		t.Fatalf("log = %q, want write failure with error", out)
	}
}

func TestSubscriberCount(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	if got := broker.subscriberCount(); got != 0 {
		t.Fatalf("empty count = %d, want 0", got)
	}
	_, unsubscribe, ok := broker.Subscribe()
	if !ok {
		t.Fatal("subscription refused")
	}
	if got := broker.subscriberCount(); got != 1 {
		t.Fatalf("count after subscribe = %d, want 1", got)
	}
	unsubscribe()
	if got := broker.subscriberCount(); got != 0 {
		t.Fatalf("count after unsubscribe = %d, want 0", got)
	}
}

func TestBrokerReplayReturnsMissedEventsAtomically(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"n":1}`)})
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"n":2}`)})
	sub, ok := broker.subscribeReplay(1)
	if !ok || !sub.initial.resumed() || sub.initial.snapshotID != 0 {
		t.Fatalf("subscribeReplay ok=%v initial=%+v, want resume with snapshotID 0", ok, sub.initial)
	}
	defer sub.unsubscribe()
	ch := sub.events
	replay := sub.initial.replay
	if len(replay) != 1 || replay[0].ID != 2 || string(replay[0].Data) != `{"n":2}` {
		t.Fatalf("replay = %+v, want [event 2]", replay)
	}
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"n":3}`)})
	select {
	case live := <-ch:
		if live.ID != 3 {
			t.Fatalf("live after replay ID = %d, want 3 (no dup of replayed 2)", live.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no live event after replay subscribe")
	}
}

func TestBrokerReplayGapFallsBackToSnapshot(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	for range replayBufferSize + 10 {
		broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{}`)})
	}
	sub, ok := broker.subscribeReplay(1)
	defer sub.unsubscribe()
	if !ok || sub.initial.resumed() || sub.initial.replay != nil {
		t.Fatalf("gap subscribe ok=%v initial=%+v, want snapshot fallback", ok, sub.initial)
	}
	snapshotID := sub.initial.snapshotID
	if want := uint64(replayBufferSize + 11); snapshotID != want {
		t.Fatalf("snapshotID = %d, want next ID %d", snapshotID, want)
	}
	future, _ := broker.subscribeReplay(999999)
	defer future.unsubscribe()
	if future.initial.resumed() || snapshotID >= future.initial.snapshotID {
		t.Fatalf("future ID initial=%+v, want fallback with larger snapshot ID", future.initial)
	}
}

func TestParseLastEventID(t *testing.T) {
	for header, want := range map[string]uint64{"": 0, "abc": 0, "-1": 0, " 42 ": 42, "7": 7} {
		if got := parseLastEventID(header); got != want {
			t.Errorf("parseLastEventID(%q) = %d, want %d", header, got, want)
		}
	}
}

func TestEventStreamReplaysMissedEvents(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"id":1}`)})
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"id":2}`)})
	webServer := newEventWeb(t, broker, &fakePeers{}, false)
	testServer := httptest.NewServer(webServer.Handler)
	defer testServer.Close()

	req, err := http.NewRequest(http.MethodGet, testServer.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Last-Event-ID", "1")
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	if got := readFrame(t, reader); len(got) != 1 || got[0] != "retry: 3000" {
		t.Fatalf("retry frame = %q", got)
	}
	frame := readFrame(t, reader)
	if len(frame) != 3 || frame[0] != "id: 2" || frame[1] != "event: message" ||
		frame[2] != `data: {"id":2}` {
		t.Fatalf("replayed frame = %q, want id2 message (no snapshot frame)", frame)
	}
	broker.Publish(Event{Type: mesh.EventMessage, Data: json.RawMessage(`{"id":3}`)})
	frame = readFrame(t, reader)
	if len(frame) != 3 || frame[0] != "id: 3" || frame[2] != `data: {"id":3}` {
		t.Fatalf("live frame after replay = %q, want id3", frame)
	}
}

func peerEventForTest(t *testing.T, address, name string) Event {
	t.Helper()
	data, err := json.Marshal(mesh.PeerInfo{Address: address, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return Event{Type: mesh.EventPeer, Data: data}
}

func TestPendingEventsCoalescesPeersByAddress(t *testing.T) {
	pending := newPendingEvents()
	first := peerEventForTest(t, "1.1.1.1:1", "a")
	pending.addPeer(first)
	pending.addPeer(peerEventForTest(t, "2.2.2.2:2", "b"))
	pending.addPeer(peerEventForTest(t, "1.1.1.1:1", "a-updated"))
	if len(pending.peers) != 2 {
		t.Fatalf("peers buffered = %d, want 2 distinct addresses", len(pending.peers))
	}
	keyFirst := peerEventKey(first.Data)
	if len(pending.order) != 2 || pending.order[0] != keyFirst {
		t.Fatalf("order = %v, want first-seen %q first", pending.order, keyFirst)
	}
	var latest mesh.PeerInfo
	if err := json.Unmarshal(pending.peers[keyFirst].Data, &latest); err != nil {
		t.Fatal(err)
	}
	if latest.Name != "a-updated" {
		t.Fatalf("coalesced peer name = %q, want latest update wins", latest.Name)
	}
}

func TestPendingEventsFlushPeersBeforeLogs(t *testing.T) {
	pending := newPendingEvents()
	pending.addLog(Event{Type: mesh.EventLog, Data: json.RawMessage(`{"n":1}`)})
	pending.addPeer(peerEventForTest(t, "1.1.1.1:1", "a"))
	pending.addLog(Event{Type: mesh.EventLog, Data: json.RawMessage(`{"n":2}`)})
	sub := newSubscriber()
	defer close(sub.quit)
	if !pending.flush(sub) {
		t.Fatal("flush = false, want true")
	}
	if len(pending.peers) != 0 || len(pending.order) != 0 || len(pending.logs) != 0 {
		t.Fatalf("pending not drained after flush: %+v", pending)
	}
	wantTypes := []string{mesh.EventPeer, mesh.EventLog, mesh.EventLog}
	for i, want := range wantTypes {
		select {
		case got := <-sub.events:
			if got.Type != want {
				t.Fatalf("flushed[%d] type = %q, want %q (peers before logs)", i, got.Type, want)
			}
		default:
			t.Fatalf("flushed[%d] missing, want %q", i, want)
		}
	}
}

func TestPendingHandleRoutesImmediateVsBuffered(t *testing.T) {
	pending := newPendingEvents()
	sub := newSubscriber()
	defer close(sub.quit)
	if !pending.handle(sub, Event{Type: mesh.EventMessage, Data: json.RawMessage(`{}`)}) {
		t.Fatal("handle(message) = false")
	}
	if len(sub.events) != 1 {
		t.Fatalf("events after immediate = %d, want 1 queued live", len(sub.events))
	}
	if !pending.handle(sub, peerEventForTest(t, "1.1.1.1:1", "a")) {
		t.Fatal("handle(peer) = false")
	}
	if !pending.handle(sub, Event{Type: mesh.EventLog, Data: json.RawMessage(`{}`)}) {
		t.Fatal("handle(log) = false")
	}
	if len(sub.events) != 1 {
		t.Fatalf("events after buffered = %d, want still 1 (peer/log coalesced)", len(sub.events))
	}
	if len(pending.peers) != 1 || len(pending.logs) != 1 {
		t.Fatalf("buffered peers=%d logs=%d, want 1,1", len(pending.peers), len(pending.logs))
	}
}
