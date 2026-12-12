// Shared client code for every page, loaded before its page script
// (/chat.js, /logs.js, /peers.js); tunables mirror Go constants.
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

// streamAction decides resumeStream's move: 'recreate' for CLOSED or a
// frozen OPEN zombie (no heartbeat), else 'wait' (native retry). Pure.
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

// missedIncomingMessages returns loaded messages neither known nor outgoing.
// Pure: caller snapshots knownKeys before merging the reload.
function missedIncomingMessages(loaded, knownKeys, localName) {
  return loaded.filter(message =>
    !knownKeys.has(messageKey(message)) &&
    !(localName && message.sender === localName)
  );
}

// compareMessages orders by received_at then id (arrival order).
function compareMessages(first, second) {
  if (first.received_at !== second.received_at) {
    return String(first.received_at).localeCompare(String(second.received_at));
  }
  return (first.id || 0) - (second.id || 0);
}

// chatSenderKey is the grouping key of a message in chat order: the
// authenticated sender fingerprint when known, else the sender name.
function chatSenderKey(message) {
  return message.sender_id || message.sender || '';
}

// chatRanks assigns each message its (epoch, seq) rank in arrival
// order: a seq below the last seen for a sender opens a new epoch
// (the sender restarted its emission counter).
function chatRanks(arrival) {
  const ranks = new Map();
  const lastSeq = new Map();
  const epochs = new Map();
  for (const message of arrival) {
    const key = chatSenderKey(message);
    const seq = message.seq || 0;
    const seen = lastSeq.get(key);
    if (seq > 0 && seen !== undefined && seen > seq) {
      epochs.set(key, (epochs.get(key) || 0) + 1);
    }
    if (seq > 0) lastSeq.set(key, seq);
    ranks.set(message, [epochs.get(key) || 0, seq]);
  }
  return ranks;
}

function compareChatMessages(first, second, ranks) {
  const bySender = chatSenderKey(first).localeCompare(chatSenderKey(second));
  if (bySender !== 0) return bySender;
  const rankFirst = ranks.get(first);
  const rankSecond = ranks.get(second);
  if (rankFirst[0] !== rankSecond[0]) return rankFirst[0] - rankSecond[0];
  if (rankFirst[1] !== rankSecond[1]) return rankFirst[1] - rankSecond[1];
  return compareMessages(first, second);
}

// sortChatMessages orders the feed by (sender fingerprint, emission
// seq) with reset epochs, arrival order as tiebreak. Returns a new
// array; the input is not mutated.
function sortChatMessages(messages) {
  const ranks = chatRanks([...messages].sort(compareMessages));
  return [...messages].sort((first, second) =>
    compareChatMessages(first, second, ranks));
}

// messageMatchesPeer: null peer (all view) matches everything; otherwise
// the peer's name or address must appear as sender or recipient.
function messageMatchesPeer(message, peer) {
  if (!peer) return true;
  const values = [peer.name, peer.address].filter(Boolean);
  return values.includes(message.sender) || values.includes(message.recipient);
}

// displayContactName picks the sidebar label: nickname first,
// then the announced name, then the fingerprint itself.
function displayContactName(view) {
  return view.nickname || view.name || view.id;
}

function compareContactViews(first, second) {
  return displayContactName(first).localeCompare(displayContactName(second)) ||
    first.id.localeCompare(second.id);
}

// contactViews merges stored contacts with connected peers by
// fingerprint id: a connected peer marks presence and brings its
// address and latency; absent contacts stay listed, offline.
function peersByID(peers) {
  const byID = new Map();
  for (const peer of peers || []) {
    if (peer && peer.id) byID.set(peer.id, peer);
  }
  return byID;
}

function contactViewFor(contact, peer) {
  return {
    id: contact.id,
    nickname: contact.nickname || '',
    name: contact.name || (peer ? peer.name || '' : ''),
    state: contact.state || 'candidate',
    present: peer !== null,
    address: peer ? peer.address : '',
    latency: peer ? peer.latency || '' : '',
  };
}

function contactViews(contacts, peers) {
  const byID = peersByID(peers);
  const views = [];
  for (const contact of contacts || []) {
    views.push(contactViewFor(contact, byID.get(contact.id) || null));
  }
  views.sort(compareContactViews);
  return views;
}

// deliveryState maps a message's status to its UI delivery state.
function deliveryState(message) {
  if (message.status === 'delivered') return 'delivered';
  return message.status === 'failed' ? 'failed' : 'retrying';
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

function createStreamState(options) {
  return {
    options,
    eventSource: null,
    reconnectTimer: 0,
    lastHeartbeatAt: 0,
  };
}

function streamIsOpen(state) {
  return !!state.eventSource && state.eventSource.readyState === STREAM_OPEN;
}

function bindStreamHandlers(state, source) {
  source.onopen = function () {
    state.lastHeartbeatAt = Date.now();
    if (state.options.onOpen) state.options.onOpen();
  };
  source.onerror = function () {
    if (state.options.onError) state.options.onError();
    if (source.readyState === STREAM_CLOSED) scheduleReconnect(state, source);
  };
  source.addEventListener('heartbeat', function () {
    state.lastHeartbeatAt = Date.now();
  });
}

function bindNamedHandlers(state, source) {
  const handlers = state.options.handlers || {};
  for (const name of Object.keys(handlers)) {
    source.addEventListener(name, function (event) {
      const data = parseStreamEvent(event);
      if (data !== null) handlers[name](data);
    });
  }
}

function startStream(state) {
  if (typeof EventSource === 'undefined') {
    if (state.options.onUnsupported) state.options.onUnsupported();
    return;
  }
  state.eventSource = new EventSource('/api/v1/events');
  bindStreamHandlers(state, state.eventSource);
  bindNamedHandlers(state, state.eventSource);
}

// A stream closed while the tab was hidden (throttled or discarded by
// the browser) is recreated on return.
function resumeStream(state) {
  if (!state.eventSource || typeof EventSource === 'undefined') return;
  const action = streamAction(state.eventSource.readyState, state.lastHeartbeatAt, Date.now());
  if (action === 'recreate') {
    state.eventSource.close();
    state.eventSource = null;
    startStream(state);
  }
}

// CLOSED means the browser gave up retrying: recreate once after the
// retry delay, unless resumeStream already replaced this stream.
function scheduleReconnect(state, failed) {
  if (state.reconnectTimer) return;
  state.reconnectTimer = setTimeout(function () {
    state.reconnectTimer = 0;
    if (state.eventSource === failed) {
      state.eventSource = null;
      startStream(state);
    }
  }, RECONNECT_MS);
}

// connectEvents owns the SSE lifecycle for all pages: guard, heartbeat,
// CLOSED reconnect, visibility resume. Pages supply callbacks + handlers.
function connectEvents(options) {
  const state = createStreamState(options);
  document.addEventListener('visibilitychange', function () {
    if (!document.hidden) resumeStream(state);
  });
  window.addEventListener('pageshow', function () {
    resumeStream(state);
  });
  startStream(state);
  return {
    isOpen: function () {
      return streamIsOpen(state);
    },
  };
}
