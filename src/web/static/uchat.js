const MAX_BYTES = {{MAX_MESSAGE_SIZE}};

function byteLength(s) {
  return new TextEncoder().encode(s).length;
}

function updateCounter(messageEl, counterEl) {
  const bytes = byteLength(messageEl.value);
  counterEl.textContent = t('chat.bytes', '{bytes} / {max} bytes', {
    bytes,
    max: MAX_BYTES,
  });
  counterEl.classList.toggle('over', bytes > MAX_BYTES);
  return bytes <= MAX_BYTES;
}

async function loadJSON(path) {
  const res = await fetch(path);
  if (!res.ok) throw new Error('HTTP ' + res.status);
  return await res.json();
}

function renderPeers(peers) {
  const peerSelect = document.getElementById('peer');
  const status = document.getElementById('status');
  peerSelect.textContent = '';
  const placeholder = document.createElement('option');
  placeholder.value = '';
  placeholder.disabled = true;
  placeholder.selected = true;
  placeholder.textContent = t('chat.choose_peer', 'Choose a peer…');
  peerSelect.appendChild(placeholder);
  for (const p of peers) {
    const status = p.status || 'online';
    const label = p.name || p.address;
    const statusLabel = t(
      'chat.status_' + status,
      status
    );
    const opt = document.createElement('option');
    opt.value = p.address;
    opt.dataset.label = label;
    opt.dataset.status = status;
    opt.textContent = label + ' — ' + statusLabel;
    opt.title = p.address + ' · ' + statusLabel;
    if (p.mode) {
      opt.title += ' · ' + p.mode;
    }
    peerSelect.appendChild(opt);
  }
  const noPeers = t('chat.no_peers', 'No known peers yet.');
  if (!peers.length) {
    status.textContent = noPeers;
    status.className = 'status error';
  } else if (status.textContent === noPeers) {
    status.textContent = '';
    status.className = 'status';
  }
}

async function refreshPeers() {
  const peerSelect = document.getElementById('peer');
  const selected = peerSelect.value;
  try {
    renderPeers(await loadJSON('/api/v1/peers'));
  } catch (err) {
    return;
  }
  if (selected) {
    const option = Array.from(peerSelect.options).find(o => o.value === selected);
    if (option) peerSelect.value = selected;
  }
  peerSelect.dispatchEvent(new Event('change'));
}

function render(items) {
  const list = document.getElementById('messages');
  const scrollTop = list.scrollTop;
  const atBottom = scrollTop + list.clientHeight >= list.scrollHeight - 1;
  list.textContent = '';
  if (!items.length) {
    const li = document.createElement('li');
    li.className = 'empty';
    li.textContent = t('chat.no_messages', 'No messages yet.');
    list.appendChild(li);
    return;
  }
  for (const m of items) {
    const li = document.createElement('li');
    li.className = 'msg';

    const meta = document.createElement('div');
    meta.className = 'meta';

    const sender = document.createElement('span');
    sender.className = 'sender';
    sender.textContent = m.sender;

    const delivery = document.createElement('span');
    delivery.className = 'delivery ' + (m.delivered ? 'ok' : 'pending');
    delivery.textContent = m.delivered
      ? t('chat.delivered', 'delivered')
      : t('chat.pending_ack', 'pending MSG_ACK');
    if (m.checksum) {
      delivery.title = t('chat.checksum', 'checksum: {checksum}', {
        checksum: m.checksum,
      });
    }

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
    list.appendChild(li);
  }
  list.scrollTop = atBottom ? list.scrollHeight : scrollTop;
}

// refreshMessages re-renders the feed only, leaving the peer select and
// status line untouched, so delivery flags update as ACKs arrive.
async function refreshMessages() {
  try {
    render(await loadJSON('/api/v1/messages'));
  } catch (err) {
    // keep showing the last known feed
  }
}

async function load(messageEl, counterEl) {
  const status = document.getElementById('status');
  try {
    const [msgs, peers] = await Promise.all([
      loadJSON('/api/v1/messages'),
      loadJSON('/api/v1/peers'),
    ]);
    render(msgs);
    renderPeers(peers);
    updateCounter(messageEl, counterEl);
  } catch (err) {
    status.textContent = t('chat.load_failed', 'Failed to load: {error}', {
      error: err.message,
    });
    status.className = 'status error';
  }
}

function init() {
  const form = document.getElementById('send-form');
  const peerForm = document.getElementById('peer-form');
  const peerSelect = document.getElementById('peer');
  const peerAddress = document.getElementById('peer-address');
  const peerStatus = document.getElementById('peer-status');
  const status = document.getElementById('status');
  const messageEl = document.getElementById('message');
  const counterEl = document.getElementById('counter');
  const sendBtn = form.querySelector('button[type="submit"]');

  function updateSendButton() {
    const address = peerSelect.value.trim();
    const message = messageEl.value.trim();
    sendBtn.disabled = !address || !message;
  }

  messageEl.addEventListener('input', () => {
    updateCounter(messageEl, counterEl);
    updateSendButton();
  });
  peerSelect.addEventListener('change', updateSendButton);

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
      await refreshPeers();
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
        'Message too large: {bytes} bytes (max {max}).',
        { bytes: byteLength(messageEl.value), max: MAX_BYTES }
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
      await load(messageEl, counterEl);
    } catch (err) {
      status.textContent = t('chat.send_failed', 'Send failed: {error}', {
        error: err.message,
      });
      status.className = 'status error';
    }
  });

  updateCounter(messageEl, counterEl);
  updateSendButton();
  load(messageEl, counterEl);
  setInterval(refreshMessages, 3000);
  setInterval(refreshPeers, 3000);
}

init();
