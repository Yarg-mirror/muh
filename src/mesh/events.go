package mesh

import (
	"encoding/json"

	"github.com/Yarg-mirror/muh/src/log"
)

// SetEventSink installs the real-time event consumer. It may be called before
// Serve; events published without a sink are dropped.
func (s *Server) SetEventSink(sink EventSink) {
	s.sinkMu.Lock()
	s.sink = sink
	s.sinkMu.Unlock()
}

func (s *Server) eventSink() EventSink {
	s.sinkMu.RLock()
	defer s.sinkMu.RUnlock()
	return s.sink
}

// publish marshals payload and emits it. Publish never blocks on the sink, and
// no peer lock is held by callers.
func (s *Server) publish(kind string, payload any) {
	sink := s.eventSink()
	if sink == nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		log.Error("failed to marshal UI event", "type", kind, "error", err)
		return
	}
	sink.Publish(Event{Type: kind, Data: data})
}

// Publish marshals payload and emits it to the installed sink. It is the
// entry point exported for the messaging package.
func (s *Server) Publish(kind string, payload any) {
	s.publish(kind, payload)
}
