function byteLength(text) {
  return new TextEncoder().encode(text).length;
}

async function loadJSON(path) {
  const response = await fetch(path);
  if (!response.ok) throw new Error('HTTP ' + response.status);
  return await response.json();
}

function peerPort(peer) {
  const colon = peer.address.lastIndexOf(':');
  return colon >= 0 ? Number(peer.address.slice(colon + 1)) : 0;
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

function atBottom(list) {
  return list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
}

const MAX_BYTES = {{MAX_MESSAGE_SIZE}};
const BINARY_HEADER_SIZE = {{BINARY_HEADER_SIZE}};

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

function notifyDesktop(title, body) {
  if (typeof Notification === 'undefined') return;
  if (Notification.permission !== 'granted') return;
  const notification = new Notification(title, { body });
  notification.onclick = function () {
    window.focus();
    notification.close();
  };
}

(function initChat() {
  if (!document.getElementById('send-form')) return;

  const localName =
    document.getElementById('node-name-value')?.textContent.trim() || '';

  let peerList = [];
  let contactList = [];
  let selectedContactID = null;
  let peerRenderTimer = 0;

  function currentContactViews() {
    return contactViews(contactList, peerList);
  }

  function selectedContact() {
    return currentContactViews().find(function (view) {
      return view.id === selectedContactID;
    }) || null;
  }

  function selectedPeer() {
    const contact = selectedContact();
    if (!contact) return null;
    const peer = peerList.find(function (peer) {
      return peer.id === contact.id;
    }) || null;
    if (!peer || peer.mode === 'headless') return null;
    return peer;
  }

  function messageFilterPeer() {
    const contact = selectedContact();
    if (!contact) return null;
    return selectedPeer() || { name: contact.name, address: '' };
  }

  function contactStateLabel(state) {
    if (state === 'candidate') return t('chat.contact_candidate', 'to propose');
    if (state === 'outgoing') return t('chat.contact_outgoing', 'offer sent');
    if (state === 'incoming') return t('chat.contact_incoming', 'request received');
    return '';
  }

  function contactActionText(contact) {
    const textElement = document.createElement('span');
    textElement.className = 'contact-action-text';
    if (contact.state === 'incoming') {
      textElement.textContent = t('chat.contact_offer_received', '{name} wants to add you as a contact.', { name: displayContactName(contact) });
    }
    if (contact.state === 'candidate') {
      textElement.textContent = t('chat.contact_candidate_hint', 'This contact has not received your offer yet.');
    }
    if (contact.state === 'outgoing') {
      textElement.textContent = t('chat.contact_outgoing_hint', 'Offer sent, awaiting acceptance from {name}.', { name: displayContactName(contact) });
    }
    return textElement;
  }

  function contactActionButton(actionName, label) {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'contact-action-button';
    button.textContent = label;
    button.addEventListener('click', function () {
      runContactAction(actionName, selectedContactID);
    });
    return button;
  }

  async function runContactAction(actionName, contactID) {
    if (!contactID) return;
    try {
      const response = await fetch('/api/v1/contact/' + contactID + '/' + actionName, { method: 'POST' });
      if (!response.ok) throw new Error(await response.text());
      await refreshContacts();
    } catch (err) {
      contactStatusElement.textContent = t('chat.contact_action_failed', 'Action failed: {error}', { error: String(err.message || err) });
      contactStatusElement.className = 'status error';
    }
  }

  function ensureContactActionsElement() {
    let actionsElement = document.getElementById('contact-actions');
    if (actionsElement) return actionsElement;
    const feedElement = document.querySelector('.chat-feed');
    if (!feedElement) return null;
    actionsElement = document.createElement('div');
    actionsElement.id = 'contact-actions';
    actionsElement.className = 'contact-actions';
    feedElement.before(actionsElement);
    return actionsElement;
  }

  function renderContactActions() {
    const actionsElement = ensureContactActionsElement();
    if (!actionsElement) return;
    const contact = selectedContact();
    actionsElement.textContent = '';
    actionsElement.hidden = true;
    if (!contact) return;
    if (contact.state === 'incoming') {
      actionsElement.appendChild(contactActionText(contact));
      actionsElement.appendChild(contactActionButton('accept', t('chat.accept_contact', 'Accept')));
      actionsElement.appendChild(contactActionButton('refuse', t('chat.refuse_contact', 'Refuse')));
      actionsElement.hidden = false;
    }
    if (contact.state === 'candidate') {
      actionsElement.appendChild(contactActionText(contact));
      const proposeButton = contactActionButton('propose', t('chat.propose_contact', 'Propose'));
      proposeButton.disabled = !contact.present;
      actionsElement.appendChild(proposeButton);
      actionsElement.hidden = false;
    }
    if (contact.state === 'outgoing') {
      actionsElement.appendChild(contactActionText(contact));
      actionsElement.hidden = false;
    }
  }
  function renderPeerList() {
    const list = document.getElementById('peer-list');
    const count = document.getElementById('peer-count');
    if (!list) return;

    const contacts = currentContactViews();
    if (count) count.textContent = String(contacts.length);
    list.textContent = '';

    const all = document.createElement('button');
    all.type = 'button';
    all.className = 'peer-item all';
    if (!selectedContact()) all.classList.add('selected');
    all.addEventListener('click', () => selectContact(null));
    const allName = document.createElement('span');
    allName.className = 'peer-name';
    allName.textContent = t('chat.all_messages', 'All messages');
    all.appendChild(allName);
    list.appendChild(all);

    if (!contacts.length) {
      const empty = document.createElement('p');
      empty.className = 'empty';
      empty.textContent = t(
        'chat.no_contacts',
        'No contacts yet.'
      );
      list.appendChild(empty);
      return;
    }

    for (const view of contacts) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'peer-item';
      button.title = view.id;
      if (view.id === selectedContactID) {
        button.classList.add('selected');
      }
      button.addEventListener('click', () => selectContact(view.id));

      const dot = document.createElement('span');
      dot.className = 'peer-dot';
      if (!view.present) dot.classList.add('offline');
      dot.setAttribute('aria-hidden', 'true');

      const copy = document.createElement('span');
      copy.className = 'peer-copy';
      const name = document.createElement('span');
      name.className = 'peer-name';
      name.textContent = displayContactName(view);
      const fingerprint = document.createElement('span');
      fingerprint.className = 'peer-fingerprint';
      fingerprint.textContent = view.id;
      const stateLabel = contactStateLabel(view.state);
      if (stateLabel) {
        const peerState = document.createElement('span');
        peerState.className = 'peer-state';
        peerState.textContent = stateLabel;
        copy.append(name, fingerprint, peerState);
      } else {
        copy.append(name, fingerprint);
      }

      const latency = document.createElement('span');
      latency.className = 'peer-latency';
      latency.textContent = view.latency || '';
      button.append(dot, copy, latency);
      list.appendChild(button);
    }
  }

  function ensureSelection() {
    if (!selectedContactID || selectedContact()) return false;
    selectedContactID = null;
    return true;
  }

  function selectContact(contactID) {
    selectedContactID = contactID;
    renderPeerList();
    renderMessages();
    updateCompose();
    if (contactID) messageInput.focus();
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

  async function refreshContacts() {
    try {
      contactList = await loadJSON('/api/v1/contacts');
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




  function visibleMessages() {
    const peer = messageFilterPeer();
    if (!peer) return allMessages;
    return allMessages.filter(message => messageMatchesPeer(message, peer));
  }

  function createMessageElement(message) {
    const outgoing = Boolean(localName) && message.sender === localName;
    const allView = !selectedContact();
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
      item.textContent = selectedContact()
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
    if (!messageMatchesPeer(message, messageFilterPeer())) {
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

  // announceMissed is set only for the reload after a stream reopen:
  // outage arrivals (absent from the feed before load) get one notification.
  async function loadMessages(announceMissed = false) {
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
      const knownBefore = new Set(allMessages.map(message => messageKey(message)));
      const byKey = new Map(
        allMessages.map(message => [messageKey(message), message])
      );
      for (const message of loaded) {
        byKey.set(messageKey(message), message);
      }
      allMessages = Array.from(byKey.values()).sort(compareMessages);
      if (announceMissed) {
        notifyMissed(missedIncomingMessages(loaded, knownBefore, localName));
      }
      renderMessages();
    } catch (err) {
      // keep showing the last known feed
    }
  }

  async function refreshAll() {
    await loadMessages();
    await refreshPeers();
    await refreshContacts();
  }

  let fallbackTimer = 0;
  let openedOnce = false;
  let notificationAsked = false;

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

  const stream = connectEvents({
    onUnsupported: function () {
      setStreamStatus(
        t('chat.stream_unsupported', 'Live updates are not supported by this browser.'),
        'error'
      );
      startFallback();
    },
    onOpen: function () {
      if (
        !notificationAsked &&
        typeof Notification !== 'undefined' &&
        Notification.permission === 'default'
      ) {
        notificationAsked = true;
        Notification.requestPermission();
      }
      stopFallback();
      setStreamStatus(t('chat.live', 'Live updates connected.'), 'ok');
      if (openedOnce) {
        loadMessages(true);
      }
      openedOnce = true;
    },
    onError: function () {
      setStreamStatus(
        t('chat.stream_lost', 'Live updates unavailable; reconnecting…'),
        'error'
      );
      startFallback();
    },
    handlers: {
      message: function (message) {
        appendMessage(message);
        notifyMessage(message);
      },
      message_ack: function (ack) {
        if (ack.checksum) updateDelivered(ack.checksum, ack.delivered);
      },
      message_failed: function (failed) {
        if (failed.checksum) markMessageFailed(failed.checksum);
      },
      peer: function (peer) {
        upsertPeer(peer);
      },
      peers: function (peers) {
        replacePeers(peers);
      },
      contact: function () {
        refreshContacts();
      },
    },
  });

  // Desktop notification for incoming messages while the tab is hidden.
  // Permission requested once at stream open; refused/unsupported = no-op.
  function notifyMessage(message) {
    if (!document.hidden) return;
    notifyDesktop(message.sender || localName || 'uchat', message.message || '');
  }

  // Grouped notification for outage arrivals reloaded on stream reopen:
  // fires while visible, one notification titled by the first sender.
  function notifyMissed(messages) {
    if (!messages.length) return;
    notifyDesktop(
      messages[0].sender || localName || 'uchat',
      t('chat.new_messages_count', '{count} new messages', {
        count: messages.length,
      })
    );
  }

  const sendForm = document.getElementById('send-form');
  const peerForm = document.getElementById('peer-form');
  const peerAddressInput = document.getElementById('peer-address');
  const peerStatusElement = document.getElementById('peer-status');
  const contactForm = document.getElementById('contact-form');
  const contactPubkeyInput = document.getElementById('contact-pubkey');
  const contactPubkeyFileInput = document.getElementById('contact-pubkey-file');
  const contactStatusElement = document.getElementById('contact-status');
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
    const contact = selectedContact();
    const peer = selectedPeer();
    const enabled = Boolean(peer);
    const label = contact ? displayContactName(contact) : '';
    messageInput.disabled = !enabled;
    messageInput.placeholder = enabled
      ? t('chat.placeholder', 'Type something…')
      : t('chat.select_peer', 'Select a peer to send a message…');
    if (composeTarget) {
      composeTarget.textContent = enabled
        ? t('chat.message_to', 'Message to {peer}', { peer: label })
        : t('chat.select_peer', 'Select a peer to send a message…');
    }
    if (chatTitle) {
      chatTitle.textContent = contact
        ? label
        : t('chat.all_messages', 'All messages');
    }
    if (chatSubtitle) {
      chatSubtitle.textContent = contact
        ? [contact.id, peer ? peer.latency : ''].filter(Boolean).join(' · ')
          : t('chat.all_peers', 'all peers · history');
    }
    renderContactActions();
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
      if (!stream.isOpen()) {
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

  contactForm.addEventListener('submit', async function (event) {
    event.preventDefault();
    const pubkey = contactPubkeyInput.value.trim();
    if (!pubkey) return;
    try {
      const response = await fetch('/api/v1/contact', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ pubkey }),
      });
      if (!response.ok) throw new Error(await response.text());
      const result = await response.json().catch(function () {
        return {};
      });
      contactPubkeyInput.value = '';
      contactStatusElement.textContent = t(
        'chat.contact_added',
        'Contact added: {id}.',
        { id: result.id || pubkey }
      );
      contactStatusElement.className = 'status ok';
      await refreshContacts();
    } catch (err) {
      contactStatusElement.textContent = t(
        'chat.contact_add_failed',
        'Contact add failed: {error}',
        { error: err.message }
      );
      contactStatusElement.className = 'status error';
    }
  });

  contactPubkeyFileInput.addEventListener('change', async function () {
    const selectedFile = contactPubkeyFileInput.files[0];
    contactPubkeyFileInput.value = '';
    if (!selectedFile) return;
    try {
      contactPubkeyInput.value = (await selectedFile.text()).trim();
      contactForm.requestSubmit();
    } catch (err) {
      contactStatusElement.textContent = t(
        'chat.contact_add_failed',
        'Contact add failed: {error}',
        { error: err.message }
      );
      contactStatusElement.className = 'status error';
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
      const selectedView = selectedContact();
      const peerLabel = selectedView
        ? displayContactName(selectedView)
        : peer.name || address;
      statusElement.textContent = t('chat.sent_to', 'Message sent to {peer}.', {
        peer: peerLabel,
      });
      statusElement.className = 'status ok';
      if (!stream.isOpen()) {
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
})();
