package messaging

import (
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
)

func TestStorelessNodeRejectsMsgWithoutAck(t *testing.T) {
	fc := newFakeConn()
	service := bareService(fc, nil, nil)
	remote := mustUDPAddr(t, "127.0.0.1:9801")
	env := envelope.New(envelope.MSG)
	env.Payload = []byte("hi")

	service.handleMsg(remote, env, []byte("raw"))

	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.REJECT {
		t.Fatalf("writes = %v, want [REJECT] only", envelopeTypes(writes))
	}
	reason, err := envelope.DecodeReject(writes[0].Payload)
	if err != nil || reason != envelope.RejectUnknownSender {
		t.Fatalf("reject reason = %d err=%v, want unknown_sender", reason, err)
	}
}
