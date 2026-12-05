// Chat page
(function initChat() {
  if (!document.getElementById('send-form')) return;

  const MAX_BYTES = {{MAX_MESSAGE_SIZE}};
  const BINARY_FORMAT = {{BINARY_FORMAT}};
  const BINARY_HEADER_SIZE = 102;

  function byteLength(s) {
    return new TextEncoder().encode(s).length;
  }

  // goJSONStringLength mirrors encoding/json with HTML escaping enabled.
  function goJSONStringLength(value) {
    const bytes = new TextEncoder().encode(value);
    let n = 2; // quotes
    for (let i = 0; i < bytes.length; i++) {
      const b = bytes[i];
      if (b === 0x22 || b === 0x5c) {
        n += 2;
      } else if (b === 0x08 || b === 0x09 || b === 0x0a ||
                 b === 0x0c || b === 0x0d) {
        n += 2;
      } else if (b < 0x20 || b === 0x3c || b === 0x3e || b === 0x26) {
        n += 6;
      } else if (b === 0xe2 && i + 2 < bytes.length &&
                 bytes[i + 1] === 0x80 &&
                 (bytes[i + 2] === 0xa8 || bytes[i + 2] === 0xa9)) {
        n += 6; // U+2028 / U+2029
        i += 2;
      } else {
        n += 1;
      }
    }
    return n;
  }

  // The server stores timestamps as RFC3339Nano, typically 30 bytes. Using the
  // maximum length keeps the client counter conservative.
  const ENVELOPE_TIMESTAMP_BYTES = 30;
  const ENVELOPE_CHECKSUM_BYTES = 64;
  const ENVELOPE_PREFIX = '{"type":"MSG","payload":';
  const ENVELOPE_SENDER = ',"sender":';
  const ENVELOPE_RECIPIENT = ',"recipient":';
  const ENVELOPE_TIMESTAMP = ',"timestamp":"';
  const ENVELOPE_SEQ = '","seq":0,"checksum":"';
  const ENVELOPE_SUFFIX = '"}';

  function envelopeBytes(message, sender, recipient) {
    if (BINARY_FORMAT) {
      return BINARY_HEADER_SIZE + byteLength(message);
    }
    return ENVELOPE_PREFIX.length + goJSONStringLength(message) +
      ENVELOPE_SENDER.length + goJSONStringLength(sender) +
      ENVELOPE_RECIPIENT.length + goJSONStringLength(recipient) +
      ENVELOPE_TIMESTAMP.length + ENVELOPE_TIMESTAMP_BYTES +
      ENVELOPE_SEQ.length + ENVELOPE_CHECKSUM_BYTES +
      ENVELOPE_SUFFIX.length;
  }

  function nodeName() {
    const name = document.querySelector('#node-name span:last-child');
    return name ? name.textContent : '';
  }

  function selectedPeerLabel() {
    const peerSelect = document.getElementById('peer');
    return peerSelect?.selectedOptions[0]?.dataset.label || '';
  }

  function updateCounter(messageEl, counterEl) {
    const bytes = envelopeBytes(
      messageEl.value,
      nodeName(),
      selectedPeerLabel()
    );
    counterEl.textContent = t(
      'chat.envelope_bytes',
      '{bytes} / {max} envelope bytes',
      { bytes, max: MAX_BYTES }
    );
    counterEl.classList.toggle('over', bytes > MAX_BYTES);
    return bytes <= MAX_BYTES;
  }

  async function loadJSON(path) {
    const res = await fetch(path);
    if (!res.ok) throw new Error('HTTP ' + res.status);
    return await res.json();
  }

  let peerList = [];
  let peerRenderTimer = 0;

  function renderPeers(peers) {
    const peerSelect = document.getElementById('peer');
    const status = document.getElementById('status');
    const selected = peerSelect.value;
    peerSelect.textContent = '';
    const placeholder = document.createElement('option');
    placeholder.value = '';
    placeholder.disabled = true;
    placeholder.textContent = t('chat.choose_peer', 'Choose a peer…');
    peerSelect.appendChild(placeholder);
    for (const p of peers) {
      const state = p.status || 'online';
      const label = p.name || p.address;
      const statusLabel = t('chat.status_' + state, state);
      const opt = document.createElement('option');
      opt.value = p.address;
      opt.dataset.label = label;
      opt.dataset.status = state;
      opt.textContent = label + ' — ' + statusLabel;
      opt.title = p.address + ' · ' + statusLabel;
      if (p.mode) {
        opt.title += ' · ' + p.mode;
      }
      peerSelect.appendChild(opt);
    }
    const selectedOption = Array.from(peerSelect.options)
      .find(option => option.value === selected);
    if (selectedOption) {
      peerSelect.value = selected;
    } else {
      placeholder.selected = true;
    }
    const noPeers = t('chat.no_peers', 'No known peers yet.');
    if (!peers.length) {
      status.textContent = noPeers;
      status.className = 'status error';
    } else if (status.textContent === noPeers) {
      status.textContent = '';
      status.className = 'status';
    }
    peerSelect.dispatchEvent(new Event('change'));
  }

  // schedulePeerRender coalesces peer bursts into one DOM update per 250 ms.
  function schedulePeerRender() {
    if (peerRenderTimer) return;
    peerRenderTimer = setTimeout(function () {
      peerRenderTimer = 0;
      renderPeers(peerList);
    }, 250);
  }

  function replacePeers(peers) {
    peerList = Array.isArray(peers) ? peers : [];
    schedulePeerRender();
  }

  function peerPort(peer) {
    const colon = peer.address.lastIndexOf(':');
    return colon >= 0 ? Number(peer.address.slice(colon + 1)) : 0;
  }

  function upsertPeer(peer) {
    if (!peer || !peer.address) return;
    const index = peerList.findIndex(p => p.address === peer.address);
    if (index >= 0) {
      peerList[index] = peer;
    } else {
      peerList.push(peer);
    }
    peerList.sort((a, b) =>
      peerPort(a) - peerPort(b) || a.address.localeCompare(b.address)
    );
    schedulePeerRender();
  }

  async function refreshPeers() {
    try {
      peerList = await loadJSON('/api/v1/peers');
      renderPeers(peerList);
    } catch (err) {
      // keep the last known list
    }
  }

  const messageIndex = new Map();

  function messageKey(m) {
    if (m.checksum) return m.checksum;
    if (m.id) return 'id:' + m.id;
    return m.sender + '\n' + m.received_at + '\n' + m.message;
  }

  function deliveryText(delivered) {
    return delivered
      ? t('chat.delivered', 'delivered')
      : t('chat.pending_ack', 'pending MSG_ACK');
  }

  function setDelivery(delivery, delivered, checksum) {
    delivery.className = 'delivery ' + (delivered ? 'ok' : 'pending');
    delivery.textContent = deliveryText(delivered);
    if (checksum) {
      delivery.title = t('chat.checksum', 'checksum: {checksum}', {
        checksum,
      });
    }
  }

  function createMessageElement(m) {
    const li = document.createElement('li');
    li.className = 'msg';

    const meta = document.createElement('div');
    meta.className = 'meta';

    const sender = document.createElement('span');
    sender.className = 'sender';
    sender.textContent = m.sender;

    const delivery = document.createElement('span');
    setDelivery(delivery, Boolean(m.delivered), m.checksum);

    const right = document.createElement('span');
    right.className = 'meta-right';
    right.append(delivery);

    meta.append(sender, right);

    const times = document.createElement('div');
    times.className = 'times';
    const sent = m.sent_at
      ? t('chat.sent_at', 'sent: {time}', { time: m.sent_at })
      : t('chat.sent_unknown', 'sent: unknown');
    const received = t('chat.received_at', 'received: {time}', {
      time: m.received_at,
    });
    times.textContent = sent + ' · ' + received;

    const body = document.createElement('p');
    body.className = 'body';
    body.textContent = m.message;

    li.append(meta, times, body);
    return { li, delivery };
  }

  function atBottom(list) {
    return list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
  }

  function render(items) {
    const list = document.getElementById('messages');
    const scrollTop = list.scrollTop;
    const stick = atBottom(list);
    list.textContent = '';
    messageIndex.clear();
    if (!items.length) {
      const li = document.createElement('li');
      li.className = 'empty';
      li.textContent = t('chat.no_messages', 'No messages yet.');
      list.appendChild(li);
      return;
    }
    for (const m of items) {
      const entry = createMessageElement(m);
      list.appendChild(entry.li);
      messageIndex.set(messageKey(m), entry);
    }
    list.scrollTop = stick ? list.scrollHeight : scrollTop;
  }

  // appendMessage adds one live message and deduplicates by checksum.
  function appendMessage(m) {
    const list = document.getElementById('messages');
    const key = messageKey(m);
    const existing = messageIndex.get(key);
    if (existing) {
      setDelivery(existing.delivery, Boolean(m.delivered), m.checksum);
      return;
    }
    const empty = list.querySelector('.empty');
    if (empty) empty.remove();
    const stick = atBottom(list);
    const entry = createMessageElement(m);
    list.appendChild(entry.li);
    messageIndex.set(key, entry);
    if (stick) list.scrollTop = list.scrollHeight;
  }

  function updateDelivered(checksum, delivered) {
    const entry = messageIndex.get(checksum);
    if (entry) {
      setDelivery(entry.delivery, Boolean(delivered), checksum);
    }
  }

  async function refreshMessages() {
    try {
      render(await loadJSON('/api/v1/messages'));
    } catch (err) {
      // keep showing the last known feed
    }
  }

  async function refreshAll() {
    await refreshMessages();
    await refreshPeers();
  }

  let eventSource = null;
  let fallbackTimer = 0;
  let openedOnce = false;

  function streamOpen() {
    return eventSource && eventSource.readyState === EventSource.OPEN;
  }

  function setStreamStatus(text, cls) {
    const status = document.getElementById('stream-status');
    if (!status) return;
    status.textContent = text;
    status.className = 'status ' + cls;
  }

  function startFallback() {
    const button = document.getElementById('refresh');
    if (button) button.hidden = false;
    if (!fallbackTimer) {
      refreshAll();
      fallbackTimer = setInterval(refreshAll, 60000);
    }
  }

  function stopFallback() {
    const button = document.getElementById('refresh');
    if (button) button.hidden = true;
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
      stopFallback();
      setStreamStatus(t('chat.live', 'Live updates connected.'), 'ok');
      if (openedOnce) {
        refreshMessages();
      }
      openedOnce = true;
    };
    eventSource.onerror = function () {
      setStreamStatus(
        t('chat.stream_lost', 'Live updates unavailable; reconnecting…'),
        'error'
      );
      startFallback();
    };
    eventSource.addEventListener('message', function (event) {
      const message = parseEvent(event);
      if (message) appendMessage(message);
    });
    eventSource.addEventListener('message_ack', function (event) {
      const ack = parseEvent(event);
      if (ack && ack.checksum) {
        updateDelivered(ack.checksum, ack.delivered);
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

  const form = document.getElementById('send-form');
  const peerForm = document.getElementById('peer-form');
  const peerSelect = document.getElementById('peer');
  const peerAddress = document.getElementById('peer-address');
  const peerStatus = document.getElementById('peer-status');
  const status = document.getElementById('status');
  const messageEl = document.getElementById('message');
  const counterEl = document.getElementById('counter');
  const refresh = document.getElementById('refresh');
  const sendBtn = form.querySelector('button[type="submit"]');

  function updateSendButton() {
    const address = peerSelect.value.trim();
    const message = messageEl.value.trim();
    const bytes = envelopeBytes(
      messageEl.value,
      nodeName(),
      selectedPeerLabel()
    );
    sendBtn.disabled = !address || !message || bytes > MAX_BYTES;
  }

  messageEl.addEventListener('input', () => {
    updateCounter(messageEl, counterEl);
    updateSendButton();
  });
  peerSelect.addEventListener('change', () => {
    updateCounter(messageEl, counterEl);
    updateSendButton();
  });

  if (refresh) {
    refresh.addEventListener('click', refreshAll);
  }

  peerForm.addEventListener('submit', async function (e) {
    e.preventDefault();
    const address = peerAddress.value.trim();
    if (!address) return;
    try {
      const res = await fetch('/api/v1/peer', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ adresse: address }),
      });
      if (!res.ok) throw new Error(await res.text());
      peerAddress.value = '';
      peerStatus.textContent = t('chat.peer_added', 'Peer {peer} added.', {
        peer: address,
      });
      peerStatus.className = 'status ok';
      if (!streamOpen()) {
        await refreshPeers();
      }
    } catch (err) {
      peerStatus.textContent = t(
        'chat.peer_add_failed',
        'Add failed: {error}',
        { error: err.message }
      );
      peerStatus.className = 'status error';
    }
  });

  form.addEventListener('submit', async function (e) {
    e.preventDefault();
    const address = peerSelect.value.trim();
    const message = messageEl.value.trim();
    if (!address || !message) return;
    if (!updateCounter(messageEl, counterEl)) {
      status.textContent = t(
        'chat.too_large',
        'Envelope too large: {bytes} bytes (max {max}).',
        {
          bytes: envelopeBytes(
            messageEl.value,
            nodeName(),
            selectedPeerLabel()
          ),
          max: MAX_BYTES,
        }
      );
      status.className = 'status error';
      return;
    }
    try {
      const res = await fetch('/api/v1/message', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ adresse: address, message: message })
      });
      if (!res.ok) throw new Error(await res.text());
      messageEl.value = '';
      updateCounter(messageEl, counterEl);
      updateSendButton();
      const peerLabel =
        peerSelect.selectedOptions[0]?.dataset.label || address;
      status.textContent = t('chat.sent_to', 'Message sent to {peer}.', {
        peer: peerLabel,
      });
      status.className = 'status ok';
      if (!streamOpen()) {
        await refreshMessages();
      }
    } catch (err) {
      status.textContent = t('chat.send_failed', 'Send failed: {error}', {
        error: err.message,
      });
      status.className = 'status error';
    }
  });

  updateCounter(messageEl, counterEl);
  updateSendButton();
  refreshMessages();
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
    const count = document.getElementById('count');
    const atBottom = list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
    const scrollTop = list.scrollTop;
    count.textContent = t('logs.count', '{count} / {max} events', {
      count: entries.length,
      max: MAX_EVENTS,
    });
    list.textContent = '';

    if (!entries.length) {
      const li = document.createElement('li');
      li.className = 'empty';
      li.textContent = t('logs.empty', 'No log events yet.');
      list.appendChild(li);
      return;
    }

    for (const entry of entries.slice(-MAX_EVENTS)) {
      const li = document.createElement('li');
      li.className = 'log-entry';

      const time = document.createElement('time');
      time.className = 'log-time';
      time.textContent = formatTime(entry.time || '');
      if (entry.time) time.dateTime = entry.time;

      const level = document.createElement('span');
      level.className = 'log-level ' + String(entry.level || '').toLowerCase();
      level.textContent = entry.level || '';

      const main = document.createElement('div');
      main.className = 'log-main';

      const msg = document.createElement('span');
      msg.className = 'log-msg';
      msg.textContent = entry.msg || '';
      main.appendChild(msg);

      const attrs = Object.entries(entry)
        .filter(([key]) => key !== 'time' && key !== 'level' && key !== 'msg')
        .map(([key, value]) => key + '=' + formatAttr(value));
      if (attrs.length) {
        const code = document.createElement('code');
        code.className = 'log-attrs';
        code.textContent = attrs.join(' ');
        main.appendChild(code);
      }

      li.append(time, level, main);
      list.appendChild(li);
    }

    list.scrollTop = atBottom ? list.scrollHeight : scrollTop;
  }

  let entries = [];
  let paused = false;
  let renderTimer = 0;
  let lastRender = 0;
  let eventSource = null;
  let fallbackTimer = 0;
  let openedOnce = false;

  function selectedSeconds() {
    const select = document.getElementById('refresh');
    return select ? Number(select.value) : 5;
  }

  // scheduleRender coalesces bursty log events and respects the visual cadence.
  function scheduleRender() {
    if (paused || renderTimer) return;
    const cadence = selectedSeconds() * 1000;
    const wait = Math.max(250, cadence - (Date.now() - lastRender));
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

  function setStatus(text, cls) {
    const status = document.getElementById('status');
    if (!status) return;
    status.textContent = text;
    status.className = 'status ' + cls;
  }

  async function load() {
    try {
      const res = await fetch('/api/v1/logs');
      if (!res.ok) throw new Error('HTTP ' + res.status);
      entries = (await res.json()).slice(-MAX_EVENTS);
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
      fallbackTimer = setInterval(load, 60000);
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
      setStatus(t('logs.live', 'Live updates connected.'), 'ok');
      if (openedOnce) {
        load();
      }
      openedOnce = true;
    };
    eventSource.onerror = function () {
      setStatus(
        t('logs.stream_lost', 'Live updates unavailable; reconnecting…'),
        'error'
      );
      startFallback();
    };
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

  function formatMode(mode) {
    return mode === 'headless' ? 'server' : 'personne';
  }

  function addRow(table, peer) {
    const row = table.insertRow();
    const values = [peer.address, peer.name, formatMode(peer.mode),
                    peer.status, peer.latency || '-'];
    values.forEach((text, index) => {
      const cell = row.insertCell();
      cell.textContent = text;
      if (index === 3) {
        cell.className = 'peer-status ' + peer.status;
      }
    });
  }

  function renderPeers(peers) {
    const table = document.getElementById('peers-table').getElementsByTagName('tbody')[0];
    table.innerHTML = ''; // clear existing rows
    peers.forEach(peer => addRow(table, peer));
  }

  function updatePeer(peerInfo) {
    const table = document.getElementById('peers-table').getElementsByTagName('tbody')[0];
    const rows = table.getElementsByTagName('tr');
    for (const row of rows) {
      const addrCell = row.cells[0];
      if (addrCell && addrCell.textContent === peerInfo.address) {
        row.cells[1].textContent = peerInfo.name;
        row.cells[2].textContent = formatMode(peerInfo.mode);
        row.cells[3].textContent = peerInfo.status;
        row.cells[3].className = 'peer-status ' + peerInfo.status;
        row.cells[4].textContent = peerInfo.latency || '-';
        return;
      }
    }
    addRow(table, peerInfo);
  }

  // Initial fetch of peers
  fetch('/api/v1/peers')
    .then(response => response.json())
    .then(peers => renderPeers(peers))
    .catch(err => console.error('Failed to fetch peers:', err));

  // Live updates: the server sends named SSE events, not default ones.
  const source = new EventSource('/api/v1/events');
  source.addEventListener('peers', function (event) {
    renderPeers(JSON.parse(event.data));
  });
  source.addEventListener('peer', function (event) {
    updatePeer(JSON.parse(event.data));
  });
})();
