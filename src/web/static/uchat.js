// Shared client code loaded by every page before its page script
// (/chat.js, /logs.js, /peers.js). Shared tunables mirror server
// constants (maxMessagesLimit, SSE retry, coalesce delay, log history
// are defined in Go; keep values in sync).
const PAGE_SIZE = 200;
const STALE_HEARTBEAT_MS = 45000; // 3x the 15s server heartbeat
const RECONNECT_MS = 3000; // mirrors server SSE retry frame
const FALLBACK_REFRESH_MS = 60000;
const COALESCE_MS = 250; // mirrors server event coalesce delay
const MAX_EVENTS = 80; // mirrors server log history size

// EventSource readyState values, compared numerically so the resume
// decision stays testable without a DOM (see streamAction tests).
const STREAM_CONNECTING = 0;
const STREAM_OPEN = 1;
const STREAM_CLOSED = 2;

// streamAction decides what resumeStream should do with a stream:
// 'recreate' when the browser gave up (CLOSED) or the socket is a frozen
// zombie (OPEN but heartbeats stopped), 'wait' otherwise — CONNECTING
// keeps the browser's native retry. Pure: no DOM, no globals.
function streamAction(readyState, lastHeartbeatAt, now) {
  if (readyState === STREAM_CLOSED) return 'recreate';
  if (
    readyState === STREAM_OPEN &&
    lastHeartbeatAt > 0 &&
    now - lastHeartbeatAt > STALE_HEARTBEAT_MS
  ) {
    return 'recreate';
  }
  return 'wait';
}

// messageKey identifies a stored message for dedup: checksum first,
// then id, then a content composite for checksum-less rows.
function messageKey(message) {
  if (message.checksum) return message.checksum;
  if (message.id) return 'id:' + message.id;
  return message.sender + '\n' + message.received_at + '\n' + message.message;
}

// missedIncomingMessages returns loaded messages that are neither already
// known (knownKeys from before the reload) nor outgoing. Pure: the caller
// snapshots knownKeys before merging the reload into its feed.
function missedIncomingMessages(loaded, knownKeys, localName) {
  return loaded.filter(message =>
    !knownKeys.has(messageKey(message)) &&
    !(localName && message.sender === localName)
  );
}

// compareMessages orders by received_at then id (feed sort order).
function compareMessages(first, second) {
  if (first.received_at !== second.received_at) {
    return String(first.received_at).localeCompare(String(second.received_at));
  }
  return (first.id || 0) - (second.id || 0);
}

// messageMatchesPeer: null peer (all view) matches everything; otherwise
// the peer's name or address must appear as sender or recipient.
function messageMatchesPeer(message, peer) {
  if (!peer) return true;
  const values = [peer.name, peer.address].filter(Boolean);
  return values.includes(message.sender) || values.includes(message.recipient);
}

// deliveryState maps a message's flags to its UI delivery state.
function deliveryState(message) {
  if (message.delivered) return 'delivered';
  return message.failed ? 'failed' : 'retrying';
}

// parseStreamEvent parses one SSE data payload; malformed frames are
// skipped (null) instead of throwing inside the listener.
function parseStreamEvent(event) {
  try {
    return JSON.parse(event.data);
  } catch (err) {
    return null;
  }
}

// connectEvents owns the SSE stream lifecycle shared by all pages:
// unsupported-browser guard, heartbeat tracking, CLOSED reconnect,
// resume on visibilitychange/pageshow. Pages supply only callbacks:
// onUnsupported/onOpen/onError (status + fallback hooks) and handlers
// (event name -> function(parsedData)). Malformed frames never reach
// handlers. Returns { isOpen } for pages that gate sends on the stream.
function connectEvents(options) {
  let eventSource = null;
  let reconnectTimer = 0;
  let lastHeartbeatAt = 0;

  function startStream() {
    if (typeof EventSource === 'undefined') {
      if (options.onUnsupported) options.onUnsupported();
      return;
    }
    eventSource = new EventSource('/api/v1/events');
    eventSource.onopen = function () {
      lastHeartbeatAt = Date.now();
      if (options.onOpen) options.onOpen();
    };
    eventSource.onerror = function () {
      const failed = eventSource;
      if (options.onError) options.onError();
      if (failed.readyState === STREAM_CLOSED) scheduleReconnect(failed);
    };
    eventSource.addEventListener('heartbeat', function () {
      lastHeartbeatAt = Date.now();
    });
    for (const name of Object.keys(options.handlers || {})) {
      eventSource.addEventListener(name, function (event) {
        const data = parseStreamEvent(event);
        if (data !== null) options.handlers[name](data);
      });
    }
  }

  // A stream closed while the tab was hidden (throttled or discarded by
  // the browser) is recreated on return.
  function resumeStream() {
    if (!eventSource || typeof EventSource === 'undefined') return;
    if (streamAction(eventSource.readyState, lastHeartbeatAt, Date.now()) === 'recreate') {
      eventSource.close();
      eventSource = null;
      startStream();
    }
  }

  // CLOSED means the browser gave up retrying: recreate once after the
  // retry delay, unless resumeStream already replaced this stream.
  function scheduleReconnect(failed) {
    if (reconnectTimer) return;
    reconnectTimer = setTimeout(function () {
      reconnectTimer = 0;
      if (eventSource === failed) {
        eventSource = null;
        startStream();
      }
    }, RECONNECT_MS);
  }

  document.addEventListener('visibilitychange', function () {
    if (!document.hidden) resumeStream();
  });
  window.addEventListener('pageshow', resumeStream);
  startStream();

  return {
    isOpen: function () {
      return !!eventSource && eventSource.readyState === STREAM_OPEN;
    },
  };
}
