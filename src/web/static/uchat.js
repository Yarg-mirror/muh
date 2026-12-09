// Chat page
// Shared tunables (mirror server constants: maxMessagesLimit, SSE retry,
// coalesce delay, log history are defined in Go; keep values in sync).
const PAGE_SIZE = 200;
const STALE_HEARTBEAT_MS = 45000; // 3x the 15s server heartbeat
const RECONNECT_MS = 3000; // mirrors server SSE retry frame
const FALLBACK_REFRESH_MS = 60000;
const COALESCE_MS = 250; // mirrors server event coalesce delay
(function initChat() {
  if (!document.getElementById('send-form')) return;

  const MAX_BYTES = {{MAX_MESSAGE_SIZE}};
  const BINARY_HEADER_SIZE = {{BINARY_HEADER_SIZE}};
  const localName =
    document.getElementById('node-name-value')?.textContent.trim() || '';

  function byteLength(text) {
    return new TextEncoder().encode(text).length;
  }

  const timeFormat = new Intl.DateTimeFormat(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });
  const dateTimeFormat = new Intl.DateTimeFormat(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });

  // UTC timestamps become local times in the user's locale.
  function formatTimestamp(value) {
    if (!value) return '';
    const date = new Date(value);
    if (isNaN(date.getTime())) return '';
    const now = new Date();
    const sameDay =
      date.getFullYear() === now.getFullYear() &&
      date.getMonth() === now.getMonth() &&
      date.getDate() === now.getDate();
    return (sameDay ? timeFormat : dateTimeFormat).format(date);
  }

  // The wire envelope is a 102-byte binary header followed by the raw payload.
  function envelopeBytes(message) {
    return BINARY_HEADER_SIZE + byteLength(message);
  }

  function updateCounter(messageInput, counterElement) {
    const bytes = envelopeBytes(messageInput.value);
    counterElement.textContent = t(
      'chat.envelope_bytes',
      '{bytes} / {max} envelope bytes',
      { bytes, max: MAX_BYTES }
    );
    counterElement.classList.toggle('over', bytes > MAX_BYTES);
    return bytes <= MAX_BYTES;
  }

  async function loadJSON(path) {
    const response = await fetch(path);
    if (!response.ok) throw new Error('HTTP ' + response.status);
    return await response.json();
  }

  let peerList = [];
  let selectedAddress = null;
  let peerRenderTimer = 0;

  function visiblePeers() {
    return peerList.filter(peer => peer.mode !== 'headless');
  }

  function selectedPeer() {
    return visiblePeers().find(peer => peer.address === selectedAddress) || null;
  }

  function peerPort(peer) {
    const colon = peer.address.lastIndexOf(':');
    return colon >= 0 ? Number(peer.address.slice(colon + 1)) : 0;
  }

  function renderPeerList() {
    const list = document.getElementById('peer-list');
    const count = document.getElementById('peer-count');
    if (!list) return;

    const peers = visiblePeers();
    if (count) count.textContent = String(peers.length);
    list.textContent = '';

    const all = document.createElement('button');
    all.type = 'button';
    all.className = 'peer-item all';
    if (!selectedPeer()) all.classList.add('selected');
    all.addEventListener('click', () => selectPeer(null));
    const allName = document.createElement('span');
    allName.className = 'peer-name';
    allName.textContent = t('chat.all_messages', 'All messages');
    all.appendChild(allName);
    list.appendChild(all);

    if (!peers.length) {
      const empty = document.createElement('p');
      empty.className = 'empty';
      empty.textContent = t(
        'chat.no_chat_peers',
        'No peers available for chat.'
      );
      list.appendChild(empty);
      return;
    }

    for (const peer of peers) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'peer-item';
      button.title = peer.address;
      if (peer.address === selectedAddress) {
        button.classList.add('selected');
      }
      button.addEventListener('click', () => selectPeer(peer.address));

      const dot = document.createElement('span');
      dot.className = 'peer-dot';
      dot.setAttribute('aria-hidden', 'true');

      const copy = document.createElement('span');
      copy.className = 'peer-copy';
      const name = document.createElement('span');
      name.className = 'peer-name';
      name.textContent = peer.name || peer.address;
      const address = document.createElement('span');
      address.className = 'peer-address';
      address.textContent = peer.address;
      copy.append(name, address);

      const latency = document.createElement('span');
      latency.className = 'peer-latency';
      latency.textContent = peer.latency || '';
      button.append(dot, copy, latency);
      list.appendChild(button);
    }
  }

  function ensureSelection() {
    if (!selectedAddress || selectedPeer()) return false;
    selectedAddress = null;
    return true;
  }

  function selectPeer(address) {
    selectedAddress = address;
    renderPeerList();
    renderMessages();
    updateCompose();
    if (address) messageInput.focus();
  }

  // schedulePeerRender coalesces peer bursts into one DOM update per 250 ms.
  function schedulePeerRender() {
    if (peerRenderTimer) return;
    peerRenderTimer = setTimeout(function () {
      peerRenderTimer = 0;
      const changed = ensureSelection();
      renderPeerList();
      if (changed) renderMessages();
      updateCompose();
    }, COALESCE_MS);
  }

  function replacePeers(peers) {
    peerList = Array.isArray(peers) ? peers : [];
    schedulePeerRender();
  }

  function upsertPeer(peer) {
    if (!peer || !peer.address) return;
    const index = peerList.findIndex(existing => existing.address === peer.address);
    if (index >= 0) {
      peerList[index] = peer;
    } else {
      peerList.push(peer);
    }
    peerList.sort((first, second) =>
      peerPort(first) - peerPort(second) ||
      first.address.localeCompare(second.address)
    );
    schedulePeerRender();
  }

  async function refreshPeers() {
    try {
      peerList = await loadJSON('/api/v1/peers');
      const changed = ensureSelection();
      renderPeerList();
      if (changed) renderMessages();
      updateCompose();
    } catch (err) {
      // keep the last known list
    }
  }

  let allMessages = [];
  const messageIndex = new Map();

  function messageKey(message) {
    if (message.checksum) return message.checksum;
    if (message.id) return 'id:' + message.id;
    return message.sender + '\n' + message.received_at + '\n' + message.message;
  }

  function compareMessages(first, second) {
    if (first.received_at !== second.received_at) {
      return String(first.received_at).localeCompare(String(second.received_at));
    }
    return (first.id || 0) - (second.id || 0);
  }

  function messageMatchesPeer(message, peer) {
    if (!peer) return true;
    const values = [peer.name, peer.address].filter(Boolean);
    return values.includes(message.sender) || values.includes(message.recipient);
  }

  function visibleMessages() {
    const peer = selectedPeer();
    if (!peer) return allMessages;
    return allMessages.filter(message => messageMatchesPeer(message, peer));
  }

  function deliveryState(message) {
    if (message.delivered) return 'delivered';
    return message.failed ? 'failed' : 'retrying';
  }

  function deliveryText(state) {
    switch (state) {
      case 'delivered':
        return t('chat.delivered', 'delivered');
      case 'failed':
        return t('chat.retry_failed', 'retry abandoned');
      default:
        return t('chat.retrying', 'retry in progress');
    }
  }

  function setDelivery(delivery, state, checksum, receivedAt) {
    if (!delivery) return;
    delivery.className = 'delivery ' + state;
    delivery.setAttribute('aria-label', deliveryText(state));
    const tooltip = [];
    const received = formatTimestamp(receivedAt);
    if (received) {
      tooltip.push(t('chat.received_at', 'received: {time}', {
        time: received,
      }));
    }
    if (checksum) {
      tooltip.push(t('chat.checksum', 'checksum: {checksum}', { checksum }));
    }
    delivery.title = tooltip.join('\n');
  }

  function createMessageElement(message) {
    const outgoing = Boolean(localName) && message.sender === localName;
    const allView = !selectedPeer();
    const item = document.createElement('li');
    item.className = outgoing ? 'msg outgoing' : 'msg';

    const meta = document.createElement('div');
    meta.className = 'meta';

    const sender = document.createElement('span');
    sender.className = 'sender';
    sender.textContent = allView && outgoing && message.recipient
      ? message.sender + ' → ' + message.recipient
      : message.sender;

    let delivery = null;
    if (outgoing) {
      delivery = document.createElement('span');
      setDelivery(
        delivery,
        deliveryState(message),
        message.checksum,
        message.received_at
      );
      const right = document.createElement('span');
      right.className = 'meta-right';
      right.append(delivery);
      meta.append(sender, right);
    } else {
      meta.append(sender);
    }

    const times = document.createElement('div');
    times.className = 'times';
    const sent = formatTimestamp(message.sent_at);
    times.textContent = sent ||
      t('chat.sent_unknown', 'sent: unknown');

    const body = document.createElement('p');
    body.className = 'body';
    body.textContent = message.message;

    item.append(meta, times, body);
    return { item, delivery };
  }

  function atBottom(list) {
    return list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
  }

  function renderMessages() {
    const messages = visibleMessages();
    const list = document.getElementById('messages');
    const scrollTop = list.scrollTop;
    const stickToBottom = atBottom(list);
    list.textContent = '';
    messageIndex.clear();
    if (!messages.length) {
      const item = document.createElement('li');
      item.className = 'empty';
      item.textContent = selectedPeer()
        ? t('chat.no_messages_peer', 'No messages with this peer yet.')
        : t('chat.no_messages', 'No messages yet.');
      list.appendChild(item);
      return;
    }
    for (const message of messages) {
      const entry = createMessageElement(message);
      list.appendChild(entry.item);
      messageIndex.set(messageKey(message), entry);
    }
    list.scrollTop = stickToBottom ? list.scrollHeight : scrollTop;
  }

  // appendMessage adds one live message and deduplicates by checksum.
  function appendMessage(message) {
    const key = messageKey(message);
    const index = allMessages.findIndex(item => messageKey(item) === key);
    if (index >= 0) {
      allMessages[index] = message;
    } else {
      allMessages.push(message);
      allMessages.sort(compareMessages);
    }
    if (!messageMatchesPeer(message, selectedPeer())) {
      return;
    }
    const existing = messageIndex.get(key);
    if (existing) {
      setDelivery(
        existing.delivery,
        deliveryState(message),
        message.checksum,
        message.received_at
      );
      return;
    }
    const list = document.getElementById('messages');
    const empty = list.querySelector('.empty');
    if (empty) empty.remove();
    const stickToBottom = atBottom(list);
    const entry = createMessageElement(message);
    list.appendChild(entry.item);
    messageIndex.set(key, entry);
    if (stickToBottom) list.scrollTop = list.scrollHeight;
  }

  function updateDelivered(checksum, delivered) {
    let receivedAt = '';
    let state = 'retrying';
    for (const message of allMessages) {
      if (message.checksum === checksum) {
        message.delivered = delivered;
        if (delivered) message.failed = false;
        receivedAt = message.received_at;
        state = deliveryState(message);
      }
    }
    const entry = messageIndex.get(checksum);
    if (entry && entry.delivery) {
      setDelivery(entry.delivery, state, checksum, receivedAt);
    }
  }

  function markMessageFailed(checksum) {
    let receivedAt = '';
    let state = null;
    for (const message of allMessages) {
      if (message.checksum !== checksum) continue;
      if (message.delivered) return;
      message.failed = true;
      receivedAt = message.received_at;
      state = deliveryState(message);
    }
    if (!state) return;
    const entry = messageIndex.get(checksum);
    if (entry && entry.delivery) {
      setDelivery(entry.delivery, state, checksum, receivedAt);
    }
  }

  async function loadMessages() {
    try {
      const loaded = [];
      const seen = new Set();
      let offset = 0;
      for (;;) {
        const page = await loadJSON(
          '/api/v1/messages?limit=' + PAGE_SIZE + '&offset=' + offset
        );
        for (const message of page) {
          const key = messageKey(message);
          if (seen.has(key)) continue;
          seen.add(key);
          loaded.push(message);
        }
        if (page.length < PAGE_SIZE) break;
        offset += page.length;
      }
      const byKey = new Map(
        allMessages.map(message => [messageKey(message), message])
      );
      for (const message of loaded) {
        byKey.set(messageKey(message), message);
      }
      allMessages = Array.from(byKey.values()).sort(compareMessages);
      renderMessages();
    } catch (err) {
      // keep showing the last known feed
    }
  }

  async function refreshAll() {
    await loadMessages();
    await refreshPeers();
  }

  let eventSource = null;
  let fallbackTimer = 0;
  let openedOnce = false;
  let lastHeartbeatAt = 0;
  let reconnectTimer = 0;
  let notificationAsked = false;

  function streamOpen() {
    return eventSource && eventSource.readyState === EventSource.OPEN;
  }

  function setStreamStatus(text, className) {
    const statusElement = document.getElementById('stream-status');
    if (!statusElement) return;
    statusElement.className = 'status-dot ' + className;
    statusElement.title = text;
    statusElement.setAttribute('aria-label', text);
  }

  function startFallback() {
    const refreshButton = document.getElementById('refresh');
    if (refreshButton) refreshButton.hidden = false;
    if (!fallbackTimer) {
      refreshAll();
      fallbackTimer = setInterval(refreshAll, FALLBACK_REFRESH_MS);
    }
  }

  function stopFallback() {
    const refreshButton = document.getElementById('refresh');
    if (refreshButton) refreshButton.hidden = true;
    if (fallbackTimer) {
      clearInterval(fallbackTimer);
      fallbackTimer = 0;
    }
  }

  function parseEvent(event) {
    try {
      return JSON.parse(event.data);
    } catch (err) {
      return null;
    }
  }

  function startStream() {
    if (typeof EventSource === 'undefined') {
      setStreamStatus(
        t('chat.stream_unsupported', 'Live updates are not supported by this browser.'),
        'error'
      );
      startFallback();
      return;
    }
    eventSource = new EventSource('/api/v1/events');
    eventSource.onopen = function () {
      if (
        !notificationAsked &&
        typeof Notification !== 'undefined' &&
        Notification.permission === 'default'
      ) {
        notificationAsked = true;
        Notification.requestPermission();
      }
      stopFallback();
      lastHeartbeatAt = Date.now();
      setStreamStatus(t('chat.live', 'Live updates connected.'), 'ok');
      if (openedOnce) {
        loadMessages();
      }
      openedOnce = true;
    };
    eventSource.onerror = function () {
      const failed = eventSource;
      setStreamStatus(
        t('chat.stream_lost', 'Live updates unavailable; reconnecting…'),
        'error'
      );
      startFallback();
      if (failed.readyState === EventSource.CLOSED) scheduleReconnect(failed);
    };
    eventSource.addEventListener('heartbeat', function () {
      lastHeartbeatAt = Date.now();
    });
    eventSource.addEventListener('message', function (event) {
      const message = parseEvent(event);
      if (message) {
        appendMessage(message);
        notifyMessage(message);
      }
    });
    eventSource.addEventListener('message_ack', function (event) {
      const ack = parseEvent(event);
      if (ack && ack.checksum) {
        updateDelivered(ack.checksum, ack.delivered);
      }
    });
    eventSource.addEventListener('message_failed', function (event) {
      const failed = parseEvent(event);
      if (failed && failed.checksum) {
        markMessageFailed(failed.checksum);
      }
    });
    eventSource.addEventListener('peer', function (event) {
      const peer = parseEvent(event);
      if (peer) upsertPeer(peer);
    });
    eventSource.addEventListener('peers', function (event) {
      const peers = parseEvent(event);
      if (peers) replacePeers(peers);
    });
  }

  // A stream closed while the tab was hidden (throttled or discarded by
  // the browser) is recreated on return. CONNECTING is left alone: the
  // browser's native retry is already armed.
  function resumeStream() {
    if (!eventSource || typeof EventSource === 'undefined') return;
    if (eventSource.readyState === EventSource.CLOSED) {
      eventSource.close();
      eventSource = null;
      startStream();
    } else if (
      eventSource.readyState === EventSource.OPEN &&
      lastHeartbeatAt > 0 &&
      Date.now() - lastHeartbeatAt > STALE_HEARTBEAT_MS
    ) {
      // Frozen socket: readyState lies, heartbeats stopped. Recreate.
      eventSource.close();
      eventSource = null;
      startStream();
    }
  }

  // CLOSED means the browser gave up retrying: recreate once after 3s,
  // unless resumeStream already replaced this stream in the meantime.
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

  // Desktop notification for incoming messages while the tab is hidden.
  // Permission is requested once when the stream first opens; without
  // it (refused or unsupported) this is a no-op.
  function notifyMessage(message) {
    if (!document.hidden) return;
    if (typeof Notification === 'undefined') return;
    if (Notification.permission !== 'granted') return;
    const notification = new Notification(
      message.sender || localName || 'uchat',
      { body: message.message || '' }
    );
    notification.onclick = function () {
      window.focus();
      notification.close();
    };
  }

  document.addEventListener('visibilitychange', function () {
    if (!document.hidden) resumeStream();
  });
  window.addEventListener('pageshow', resumeStream);

  const sendForm = document.getElementById('send-form');
  const peerForm = document.getElementById('peer-form');
  const peerAddressInput = document.getElementById('peer-address');
  const peerStatusElement = document.getElementById('peer-status');
  const statusElement = document.getElementById('status');
  const messageInput = document.getElementById('message');
  const counterElement = document.getElementById('counter');
  const composeTarget = document.getElementById('compose-target');
  const chatTitle = document.getElementById('chat-title');
  const chatSubtitle = document.getElementById('chat-subtitle');
  const refreshButton = document.getElementById('refresh');
  const sendButton = document.getElementById('send-button');

  function updateSendButton() {
    const message = messageInput.value.trim();
    const bytes = envelopeBytes(messageInput.value);
    sendButton.disabled = !selectedPeer() || !message || bytes > MAX_BYTES;
  }

  function updateCompose() {
    const peer = selectedPeer();
    const enabled = Boolean(peer);
    messageInput.disabled = !enabled;
    messageInput.placeholder = enabled
      ? t('chat.placeholder', 'Type something…')
      : t('chat.select_peer', 'Select a peer to send a message…');
    if (composeTarget) {
      composeTarget.textContent = enabled
        ? t('chat.message_to', 'Message to {peer}', {
          peer: peer.name || peer.address,
        })
        : t('chat.select_peer', 'Select a peer to send a message…');
    }
    if (chatTitle) {
      chatTitle.textContent = enabled
        ? (peer.name || peer.address)
        : t('chat.all_messages', 'All messages');
    }
    if (chatSubtitle) {
      chatSubtitle.textContent = enabled
        ? [peer.address, peer.latency].filter(Boolean).join(' · ')
        : t('chat.all_peers', 'all peers · history');
    }
    updateSendButton();
  }

  messageInput.addEventListener('input', () => {
    updateCounter(messageInput, counterElement);
    updateSendButton();
  });

  if (refreshButton) {
    refreshButton.addEventListener('click', refreshAll);
  }

  peerForm.addEventListener('submit', async function (event) {
    event.preventDefault();
    const address = peerAddressInput.value.trim();
    if (!address) return;
    try {
      const response = await fetch('/api/v1/peer', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ address }),
      });
      if (!response.ok) throw new Error(await response.text());
      peerAddressInput.value = '';
      peerStatusElement.textContent = t('chat.peer_added', 'Handshake sent to {peer}.', {
        peer: address,
      });
      peerStatusElement.className = 'status ok';
      if (!streamOpen()) {
        await refreshPeers();
      }
    } catch (err) {
      peerStatusElement.textContent = t(
        'chat.peer_add_failed',
        'Add failed: {error}',
        { error: err.message }
      );
      peerStatusElement.className = 'status error';
    }
  });

  sendForm.addEventListener('submit', async function (event) {
    event.preventDefault();
    const peer = selectedPeer();
    if (!peer) return;
    const address = peer.address;
    const message = messageInput.value.trim();
    if (!message) return;
    if (!updateCounter(messageInput, counterElement)) {
      statusElement.textContent = t(
        'chat.too_large',
        'Envelope too large: {bytes} bytes (max {max}).',
        {
          bytes: envelopeBytes(messageInput.value),
          max: MAX_BYTES,
        }
      );
      statusElement.className = 'status error';
      return;
    }
    try {
      const response = await fetch('/api/v1/message', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ address, message })
      });
      if (!response.ok) throw new Error(await response.text());
      messageInput.value = '';
      updateCounter(messageInput, counterElement);
      updateSendButton();
      const peerLabel = peer.name || address;
      statusElement.textContent = t('chat.sent_to', 'Message sent to {peer}.', {
        peer: peerLabel,
      });
      statusElement.className = 'status ok';
      if (!streamOpen()) {
        await loadMessages();
      }
    } catch (err) {
      statusElement.textContent = t('chat.send_failed', 'Send failed: {error}', {
        error: err.message,
      });
      statusElement.className = 'status error';
    }
  });

  renderPeerList();
  updateCounter(messageInput, counterElement);
  updateCompose();
  refreshAll();
  startStream();
})();

// Logs page
(function initLogs() {
  if (!document.getElementById('logs')) return;

  const MAX_EVENTS = 80;

  function formatTime(value) {
    const date = new Date(value);
    return isNaN(date)
      ? value
      : date.toLocaleString(document.documentElement.lang || undefined);
  }

  function formatAttr(value) {
    return typeof value === 'string' ? value : JSON.stringify(value);
  }

  function render(entries) {
    const list = document.getElementById('logs');
    const counter = document.getElementById('count');
    const stickToBottom =
      list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
    const scrollTop = list.scrollTop;
    counter.textContent = t('logs.count', '{count} / {max} events', {
      count: entries.length,
      max: MAX_EVENTS,
    });
    list.textContent = '';

    if (!entries.length) {
      const item = document.createElement('li');
      item.className = 'empty';
      item.textContent = t('logs.empty', 'No log events yet.');
      list.appendChild(item);
      return;
    }

    for (const entry of entries.slice(-MAX_EVENTS)) {
      const item = document.createElement('li');
      item.className = 'log-entry';

      const time = document.createElement('time');
      time.className = 'log-time';
      time.textContent = formatTime(entry.time || '');
      if (entry.time) time.dateTime = entry.time;

      const level = document.createElement('span');
      level.className = 'log-level ' + String(entry.level || '').toLowerCase();
      level.textContent = entry.level || '';

      const main = document.createElement('div');
      main.className = 'log-main';

      const messageText = document.createElement('span');
      messageText.className = 'log-msg';
      messageText.textContent = entry.msg || '';
      main.appendChild(messageText);

      const attrs = Object.entries(entry)
        .filter(([key]) => key !== 'time' && key !== 'level' && key !== 'msg')
        .map(([key, value]) => key + '=' + formatAttr(value));
      if (attrs.length) {
        const code = document.createElement('code');
        code.className = 'log-attrs';
        code.textContent = attrs.join(' ');
        main.appendChild(code);
      }

      item.append(time, level, main);
      list.appendChild(item);
    }

    list.scrollTop = stickToBottom ? list.scrollHeight : scrollTop;
  }

  let entries = [];
  let paused = false;
  let renderTimer = 0;
  let lastRender = 0;
  let eventSource = null;
  let fallbackTimer = 0;
  let openedOnce = false;
  let lastHeartbeatAt = 0;
  let reconnectTimer = 0;

  function selectedSeconds() {
    const select = document.getElementById('refresh');
    return select ? Number(select.value) : 5;
  }

  // scheduleRender coalesces bursty log events and respects the visual cadence.
  function scheduleRender() {
    if (paused || renderTimer) return;
    const cadence = selectedSeconds() * 1000;
    const wait = Math.max(COALESCE_MS, cadence - (Date.now() - lastRender));
    renderTimer = setTimeout(function () {
      renderTimer = 0;
      lastRender = Date.now();
      render(entries);
    }, wait);
  }

  function addEntry(entry) {
    entries.push(entry);
    if (entries.length > MAX_EVENTS) {
      entries = entries.slice(-MAX_EVENTS);
    }
    scheduleRender();
  }

  function setStatus(text, className) {
    const statusElement = document.getElementById('status');
    if (!statusElement) return;
    statusElement.textContent = text;
    statusElement.className = 'status ' + className;
  }

  async function load() {
    try {
      const response = await fetch('/api/v1/logs');
      if (!response.ok) throw new Error('HTTP ' + response.status);
      entries = (await response.json()).slice(-MAX_EVENTS);
      setStatus('', '');
      if (!paused) {
        lastRender = Date.now();
        render(entries);
      }
    } catch (err) {
      setStatus(
        t('logs.load_failed', 'Failed to load logs: {error}', {
          error: err.message,
        }),
        'error'
      );
    }
  }

  function startFallback() {
    if (!fallbackTimer) {
      fallbackTimer = setInterval(load, FALLBACK_REFRESH_MS);
    }
  }

  function stopFallback() {
    if (fallbackTimer) {
      clearInterval(fallbackTimer);
      fallbackTimer = 0;
    }
  }

  function startStream() {
    if (typeof EventSource === 'undefined') {
      setStatus(
        t('logs.stream_unsupported', 'Live updates are not supported by this browser.'),
        'error'
      );
      startFallback();
      return;
    }
    eventSource = new EventSource('/api/v1/events');
    eventSource.onopen = function () {
      stopFallback();
      lastHeartbeatAt = Date.now();
      setStatus(t('logs.live', 'Live updates connected.'), 'ok');
      if (openedOnce) {
        load();
      }
      openedOnce = true;
    };
    eventSource.onerror = function () {
      const failed = eventSource;
      setStatus(
        t('logs.stream_lost', 'Live updates unavailable; reconnecting…'),
        'error'
      );
      startFallback();
      if (failed.readyState === EventSource.CLOSED) scheduleReconnect(failed);
    };
    eventSource.addEventListener('heartbeat', function () {
      lastHeartbeatAt = Date.now();
    });
    eventSource.addEventListener('log', function (event) {
      let entry;
      try {
        entry = JSON.parse(event.data);
      } catch (err) {
        return;
      }
      addEntry(entry);
    });
  }

  // A stream closed while the tab was hidden (throttled or discarded by
  // the browser) is recreated on return. CONNECTING is left alone: the
  // browser's native retry is already armed.
  function resumeStream() {
    if (!eventSource || typeof EventSource === 'undefined') return;
    if (eventSource.readyState === EventSource.CLOSED) {
      eventSource.close();
      eventSource = null;
      startStream();
    } else if (
      eventSource.readyState === EventSource.OPEN &&
      lastHeartbeatAt > 0 &&
      Date.now() - lastHeartbeatAt > STALE_HEARTBEAT_MS
    ) {
      // Frozen socket: readyState lies, heartbeats stopped. Recreate.
      eventSource.close();
      eventSource = null;
      startStream();
    }
  }

  // CLOSED means the browser gave up retrying: recreate once after 3s,
  // unless resumeStream already replaced this stream in the meantime.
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

  document.getElementById('refresh').addEventListener('change', function () {
    paused = selectedSeconds() === 0;
    if (renderTimer) {
      clearTimeout(renderTimer);
      renderTimer = 0;
    }
    if (!paused) {
      lastRender = Date.now();
      render(entries);
    }
    load();
  });

  load();
  startStream();
})();

// Peers page
(function initPeers() {
  if (!document.getElementById('peers-table')) return;

  const statusElement = document.getElementById('status');

  function setStatus(text, className) {
    if (!statusElement) return;
    statusElement.textContent = text;
    statusElement.className = 'status ' + className;
  }

  function formatMode(mode) {
    if (!mode) return '-';
    if (mode === 'headless') return t('peers.mode_server', 'server');
    return t('peers.mode_person', 'person');
  }

  function addRow(table, peer) {
    const row = table.insertRow();
    const values = [peer.address, peer.name, formatMode(peer.mode),
                    peer.peer_count ?? '-', peer.latency || '-'];
    for (const value of values) {
      const cell = row.insertCell();
      cell.textContent = value;
    }
  }

  function renderPeers(peers) {
    const table = document.querySelector('#peers-table tbody');
    table.replaceChildren();
    for (const peer of peers) {
      addRow(table, peer);
    }
  }

  function updatePeer(peerInfo) {
    const table = document.querySelector('#peers-table tbody');
    for (const row of table.rows) {
      if (row.cells[0].textContent === peerInfo.address) {
        row.cells[1].textContent = peerInfo.name;
        row.cells[2].textContent = formatMode(peerInfo.mode);
        row.cells[3].textContent = peerInfo.peer_count ?? '-';
        row.cells[4].textContent = peerInfo.latency || '-';
        return;
      }
    }
    addRow(table, peerInfo);
  }

  fetch('/api/v1/peers')
    .then(response => response.json())
    .then(peers => renderPeers(peers))
    .catch(err => {
      console.error('Failed to fetch peers:', err);
      setStatus(
        t('peers.load_failed', 'Failed to load peers: {error}', {
          error: err.message,
        }),
        'error'
      );
    });

  // Live updates: the server sends named SSE events, not default ones.
  let eventSource = null;
  let lastHeartbeatAt = 0;
  let reconnectTimer = 0;

  function setStreamDot(connected) {
    const dot = document.getElementById('stream-dot');
    if (!dot) return;
    dot.className = 'status-dot ' + (connected ? 'ok' : 'error');
    const text = connected
      ? t('peers.live', 'Live updates connected.')
      : t('peers.stream_lost', 'Live updates unavailable; reconnecting…');
    dot.title = text;
    dot.setAttribute('aria-label', text);
  }

  function startStream() {
    eventSource = new EventSource('/api/v1/events');
    eventSource.onopen = function () {
      setStreamDot(true);
      lastHeartbeatAt = Date.now();
    };
    eventSource.onerror = function () {
      const failed = eventSource;
      setStreamDot(false);
      if (failed.readyState === EventSource.CLOSED) scheduleReconnect(failed);
    };
    eventSource.addEventListener('heartbeat', function () {
      lastHeartbeatAt = Date.now();
    });
    eventSource.addEventListener('peers', function (event) {
      renderPeers(JSON.parse(event.data));
    });
    eventSource.addEventListener('peer', function (event) {
      updatePeer(JSON.parse(event.data));
    });
  }

  // A stream closed while the tab was hidden (throttled or discarded by
  // the browser) is recreated on return. CONNECTING is left alone: the
  // browser's native retry is already armed.
  function resumeStream() {
    if (!eventSource || typeof EventSource === 'undefined') return;
    if (eventSource.readyState === EventSource.CLOSED) {
      eventSource.close();
      eventSource = null;
      startStream();
    } else if (
      eventSource.readyState === EventSource.OPEN &&
      lastHeartbeatAt > 0 &&
      Date.now() - lastHeartbeatAt > STALE_HEARTBEAT_MS
    ) {
      // Frozen socket: readyState lies, heartbeats stopped. Recreate.
      eventSource.close();
      eventSource = null;
      startStream();
    }
  }

  // CLOSED means the browser gave up retrying: recreate once after 3s,
  // unless resumeStream already replaced this stream in the meantime.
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
})();
