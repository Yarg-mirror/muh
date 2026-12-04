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
    const opt = document.createElement('option');
    opt.value = p.address;
    opt.textContent = p.name || p.address;
    if (p.mode) {
      opt.title = p.address + ' · ' + p.mode;
    }
    peerSelect.appendChild(opt);
  }
  if (!peers.length) {
    status.textContent = t('chat.no_peers', 'No known peers yet.');
    status.className = 'status error';
  }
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

    const time = document.createElement('span');
    time.className = 'time';
    time.textContent = m.timestamp;

    const delivery = document.createElement('span');
    delivery.className = 'delivery ' + (m.delivered ? 'ok' : 'pending');
    delivery.textContent = m.delivered
      ? t('chat.delivered', 'delivered')
      : t('chat.pending_ack', 'pending ACK');
    if (m.checksum) {
      delivery.title = t('chat.checksum', 'checksum: {checksum}', {
        checksum: m.checksum,
      });
    }

    const right = document.createElement('span');
    right.className = 'meta-right';
    right.append(delivery, time);

    meta.append(sender, right);

    const body = document.createElement('p');
    body.className = 'body';
    body.textContent = m.message;

    li.append(meta, body);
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
  const peerSelect = document.getElementById('peer');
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
        peerSelect.selectedOptions[0]?.textContent || address;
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
}

init();
