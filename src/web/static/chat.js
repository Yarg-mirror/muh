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

function createChatState() {
  return {
    localName: '',
    peerList: [],
    contactList: [],
    cachedViews: null,
    selectedContactID: null,
    peerRenderTimer: 0,
    allMessages: [],
    messageIndex: new Map(),
    notificationAsked: false,
    stream: null,
    elements: {},
  };
}

function captureFormElements(state) {
  const byID = function (id) {
    return document.getElementById(id);
  };
  state.elements.peerForm = byID('peer-form');
  state.elements.peerAddressInput = byID('peer-address');
  state.elements.peerStatusElement = byID('peer-status');
  state.elements.contactForm = byID('contact-form');
  state.elements.contactPubkeyInput = byID('contact-pubkey');
  state.elements.contactPubkeyFileInput = byID('contact-pubkey-file');
  state.elements.contactStatusElement = byID('contact-status');
  state.elements.renameForm = byID('rename-form');
  state.elements.renameInput = byID('rename-input');
  state.elements.renameStatusElement = byID('rename-status');
  state.elements.statusElement = byID('status');
}

function captureComposeElements(state) {
  const byID = function (id) {
    return document.getElementById(id);
  };
  state.elements.sendForm = byID('send-form');
  state.elements.messageInput = byID('message');
  state.elements.counterElement = byID('counter');
  state.elements.composeTarget = byID('compose-target');
  state.elements.chatTitle = byID('chat-title');
  state.elements.chatSubtitle = byID('chat-subtitle');
  state.elements.refreshButton = byID('refresh');
  state.elements.sendButton = byID('send-button');
}

function captureChatElements(state) {
  const nameElement = document.getElementById('node-name-value');
  state.localName = nameElement ? nameElement.textContent.trim() : '';
  captureFormElements(state);
  captureComposeElements(state);
}

// invalidateContactViews drops the cached contact views; the
// next currentContactViews call rebuilds them from the lists.
function invalidateContactViews(state) {
  state.cachedViews = null;
}

function currentContactViews(state) {
  if (!state.cachedViews) {
    state.cachedViews = contactViews(state.contactList, state.peerList);
  }
  return state.cachedViews;
}

function selectedContact(state) {
  return currentContactViews(state).find(function (view) {
    return view.id === state.selectedContactID;
  }) || null;
}

function selectedPeer(state) {
  const contact = selectedContact(state);
  if (!contact) return null;
  const peer = state.peerList.find(function (peer) {
    return peer.id === contact.id;
  }) || null;
  if (!peer || peer.mode === 'headless') return null;
  return peer;
}

// sendTarget is the connected peer, or an accepted offline
// contact addressed by fingerprint. A known headless-mode peer
// stays excluded from chat targets.
function sendTarget(state) {
  const peer = selectedPeer(state);
  if (peer) return { address: peer.address, peer };
  const contact = selectedContact(state);
  if (!contact || contact.state !== 'accepted') return null;
  const known = state.peerList.find((item) => item.id === contact.id);
  if (known) return null;
  return { address: contact.id, peer: contact };
}

function messageFilterPeer(state) {
  const contact = selectedContact(state);
  if (!contact) return null;
  return selectedPeer(state) || { id: contact.id, name: contact.name, address: '' };
}

function contactActionHint(contact) {
  if (contact.state === 'incoming') {
    return t('chat.contact_offer_received',
      '{name} wants to add you as a contact.',
      { name: displayContactName(contact) });
  }
  if (contact.state === 'candidate') {
    return t('chat.contact_candidate_hint',
      'This contact has not received your offer yet.');
  }
  if (contact.state === 'outgoing') {
    return t('chat.contact_outgoing_hint',
      'Offer sent, awaiting acceptance from {name}.',
      { name: displayContactName(contact) });
  }
  return '';
}

function contactActionText(contact) {
  const textElement = document.createElement('span');
  textElement.className = 'contact-action-text';
  textElement.textContent = contactActionHint(contact);
  return textElement;
}

function contactActionButton(state, actionName, label) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'contact-action-button';
  button.textContent = label;
  button.addEventListener('click', function () {
    runContactAction(state, actionName, state.selectedContactID);
  });
  return button;
}

async function runContactAction(state, actionName, contactID) {
  if (!contactID) return;
  try {
    const response = await fetch(
      '/api/v1/contact/' + contactID + '/' + actionName,
      { method: 'POST' }
    );
    if (!response.ok) throw new Error(await response.text());
    await refreshContacts(state);
  } catch (err) {
    const statusElement = state.elements.contactStatusElement;
    statusElement.textContent = t(
      'chat.contact_action_failed',
      'Action failed: {error}',
      { error: String(err.message || err) }
    );
    statusElement.className = 'status error';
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

function appendContactActions(state, actionsElement, contact) {
  const knownState = contact.state === 'incoming' ||
    contact.state === 'candidate' || contact.state === 'outgoing';
  if (!knownState) return;
  actionsElement.appendChild(contactActionText(contact));
  if (contact.state === 'incoming') {
    actionsElement.appendChild(
      contactActionButton(state, 'accept', t('chat.accept_contact', 'Accept'))
    );
    actionsElement.appendChild(
      contactActionButton(state, 'refuse', t('chat.refuse_contact', 'Refuse'))
    );
  }
  actionsElement.hidden = false;
}

function renderContactActions(state) {
  const actionsElement = ensureContactActionsElement();
  if (!actionsElement) return;
  const contact = selectedContact(state);
  actionsElement.textContent = '';
  actionsElement.hidden = true;
  if (contact) appendContactActions(state, actionsElement, contact);
}

function createAllPeerButton(state) {
  const all = document.createElement('button');
  all.type = 'button';
  all.className = 'peer-item all';
  if (!selectedContact(state)) all.classList.add('selected');
  all.addEventListener('click', function () {
    selectContact(state, null);
  });
  const allName = document.createElement('span');
  allName.className = 'peer-name';
  allName.textContent = t('chat.all_messages', 'All messages');
  all.appendChild(allName);
  return all;
}

function createPeerCopy(view) {
  const copy = document.createElement('span');
  copy.className = 'peer-copy';
  const name = document.createElement('span');
  name.className = 'peer-name';
  name.textContent = displayContactName(view);
  const fingerprint = document.createElement('span');
  fingerprint.className = 'peer-fingerprint';
  fingerprint.textContent = view.id;
  const stateLabel = translatedContactState(view.state);
  if (stateLabel) {
    const peerState = document.createElement('span');
    peerState.className = 'peer-state';
    peerState.textContent = stateLabel;
    copy.append(name, fingerprint, peerState);
  } else {
    copy.append(name, fingerprint);
  }
  return copy;
}

function createPeerButton(state, view) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'peer-item';
  button.title = view.id;
  if (view.id === state.selectedContactID) {
    button.classList.add('selected');
  }
  button.addEventListener('click', function () {
    selectContact(state, view.id);
  });
  const latency = document.createElement('span');
  latency.className = 'peer-latency';
  latency.textContent = view.latency || '';
  button.append(createPeerDot(view), createPeerCopy(view), latency);
  return button;
}

function createPeerDot(view) {
  const dot = document.createElement('span');
  dot.className = 'peer-dot';
  if (!view.present) dot.classList.add('offline');
  dot.setAttribute('aria-hidden', 'true');
  return dot;
}

function appendEmptyPeers(list) {
  const empty = document.createElement('p');
  empty.className = 'empty';
  empty.textContent = t('chat.no_contacts', 'No contacts yet.');
  list.appendChild(empty);
}

function renderPeerList(state) {
  const list = document.getElementById('peer-list');
  const count = document.getElementById('peer-count');
  if (!list) return;
  const contacts = currentContactViews(state);
  if (count) count.textContent = String(contacts.length);
  list.textContent = '';
  list.appendChild(createAllPeerButton(state));
  if (!contacts.length) {
    appendEmptyPeers(list);
    return;
  }
  for (const view of contacts) {
    list.appendChild(createPeerButton(state, view));
  }
}

function ensureSelection(state) {
  if (!state.selectedContactID || selectedContact(state)) return false;
  state.selectedContactID = null;
  return true;
}

function selectContact(state, contactID) {
  state.selectedContactID = contactID;
  renderPeerList(state);
  renderMessages(state);
  updateCompose(state);
  if (contactID) state.elements.messageInput.focus();
}

// schedulePeerRender coalesces peer bursts into one DOM update per 250 ms.
function schedulePeerRender(state) {
  if (state.peerRenderTimer) return;
  state.peerRenderTimer = setTimeout(function () {
    state.peerRenderTimer = 0;
    const changed = ensureSelection(state);
    renderPeerList(state);
    if (changed) renderMessages(state);
    updateCompose(state);
  }, COALESCE_MS);
}

function replacePeers(state, peers) {
  state.peerList = Array.isArray(peers) ? peers : [];
  invalidateContactViews(state);
  schedulePeerRender(state);
}

function upsertPeer(state, peer) {
  if (!peer || !peer.address) return;
  const index = state.peerList.findIndex(
    existing => existing.address === peer.address
  );
  if (index >= 0) {
    state.peerList[index] = peer;
  } else {
    state.peerList.push(peer);
  }
  state.peerList.sort((first, second) =>
    peerPort(first) - peerPort(second) ||
    first.address.localeCompare(second.address)
  );
  invalidateContactViews(state);
  schedulePeerRender(state);
}

function applyLoadedList(state, key, loaded) {
  state[key] = loaded;
  invalidateContactViews(state);
  const changed = ensureSelection(state);
  renderPeerList(state);
  if (changed) renderMessages(state);
  updateCompose(state);
}

async function refreshPeers(state) {
  try {
    applyLoadedList(state, 'peerList', await loadJSON('/api/v1/peers'));
  } catch (err) {
    // keep the last known list
  }
}

async function refreshContacts(state) {
  try {
    applyLoadedList(state, 'contactList', await loadJSON('/api/v1/contacts'));
  } catch (err) {
    // keep the last known list
  }
}

function visibleMessages(state) {
  const peer = messageFilterPeer(state);
  if (!peer) return sortMessagesByReceipt(state.allMessages);
  return state.allMessages.filter(
    message => messageMatchesPeer(message, peer)
  );
}

function createDeliverySpan(message) {
  const delivery = document.createElement('span');
  setDelivery(
    delivery,
    deliveryState(message),
    message.checksum,
    message.received_at
  );
  return delivery;
}

function createMessageMeta(message, outgoing, allView) {
  const meta = document.createElement('div');
  meta.className = 'meta';
  const sender = document.createElement('span');
  sender.className = 'sender';
  sender.textContent = allView && outgoing && message.recipient
    ? message.sender + ' → ' + message.recipient
    : message.sender;
  if (!outgoing) {
    meta.append(sender);
    return { meta, delivery: null };
  }
  const delivery = createDeliverySpan(message);
  const right = document.createElement('span');
  right.className = 'meta-right';
  right.append(delivery);
  meta.append(sender, right);
  return { meta, delivery };
}

function createMessageTimes(message) {
  const times = document.createElement('div');
  times.className = 'times';
  const sent = formatTimestamp(message.sent_at);
  times.textContent = sent || t('chat.sent_unknown', 'sent: unknown');
  return times;
}

function createMessageBody(message) {
  const body = document.createElement('p');
  body.className = 'body';
  body.textContent = message.message;
  return body;
}

function createMessageElement(state, message) {
  const outgoing = Boolean(state.localName) &&
    message.sender === state.localName;
  const allView = !selectedContact(state);
  const item = document.createElement('li');
  item.className = outgoing ? 'msg outgoing' : 'msg';
  const parts = createMessageMeta(message, outgoing, allView);
  item.append(
    parts.meta,
    createMessageTimes(message),
    createMessageBody(message)
  );
  return { item, delivery: parts.delivery };
}

function renderEmptyMessages(state, list) {
  const item = document.createElement('li');
  item.className = 'empty';
  item.textContent = selectedContact(state)
    ? t('chat.no_messages_peer', 'No messages with this peer yet.')
    : t('chat.no_messages', 'No messages yet.');
  list.appendChild(item);
}

function renderMessages(state) {
  const messages = visibleMessages(state);
  const list = document.getElementById('messages');
  const scrollTop = list.scrollTop;
  const stickToBottom = atBottom(list);
  list.textContent = '';
  state.messageIndex.clear();
  if (!messages.length) {
    renderEmptyMessages(state, list);
    return;
  }
  for (const message of messages) {
    const entry = createMessageElement(state, message);
    list.appendChild(entry.item);
    state.messageIndex.set(messageKey(message), entry);
  }
  list.scrollTop = stickToBottom ? list.scrollHeight : scrollTop;
}

function storeMessage(state, message) {
  const key = messageKey(message);
  const index = state.allMessages.findIndex(
    item => messageKey(item) === key
  );
  if (index >= 0) {
    state.allMessages[index] = message;
  } else {
    state.allMessages.push(message);
    state.allMessages = sortChatMessages(state.allMessages);
  }
  return key;
}

function appendMessageElement(state, message, key) {
  const existing = state.messageIndex.get(key);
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
  const entry = createMessageElement(state, message);
  list.appendChild(entry.item);
  state.messageIndex.set(key, entry);
  if (stickToBottom) list.scrollTop = list.scrollHeight;
}

// appendMessage adds one live message and deduplicates by checksum.
function appendMessage(state, message) {
  const key = storeMessage(state, message);
  if (!messageMatchesPeer(message, messageFilterPeer(state))) {
    return;
  }
  appendMessageElement(state, message, key);
}

function updateDelivered(state, checksum, delivered) {
  let receivedAt = '';
  let deliveryStatus = 'retrying';
  for (const message of state.allMessages) {
    if (message.checksum !== checksum) continue;
    if (delivered) {
      message.status = 'delivered';
    } else if (message.status === 'delivered') {
      message.status = 'pending';
    }
    receivedAt = message.received_at;
    deliveryStatus = deliveryState(message);
  }
  const entry = state.messageIndex.get(checksum);
  if (entry && entry.delivery) {
    setDelivery(entry.delivery, deliveryStatus, checksum, receivedAt);
  }
}

function markMessageFailed(state, checksum) {
  let receivedAt = '';
  let deliveryStatus = null;
  for (const message of state.allMessages) {
    if (message.checksum !== checksum) continue;
    if (message.status === 'delivered') return;
    message.status = 'failed';
    receivedAt = message.received_at;
    deliveryStatus = deliveryState(message);
  }
  if (!deliveryStatus) return;
  const entry = state.messageIndex.get(checksum);
  if (entry && entry.delivery) {
    setDelivery(entry.delivery, deliveryStatus, checksum, receivedAt);
  }
}

function collectMessagePage(loaded, seen, page) {
  for (const message of page) {
    const key = messageKey(message);
    if (seen.has(key)) continue;
    seen.add(key);
    loaded.push(message);
  }
}

async function fetchAllMessagePages() {
  const loaded = [];
  const seen = new Set();
  let offset = 0;
  for (;;) {
    const page = await loadJSON(
      '/api/v1/messages?limit=' + PAGE_SIZE + '&offset=' + offset
    );
    collectMessagePage(loaded, seen, page);
    if (page.length >= PAGE_SIZE) {
      offset += page.length;
      continue;
    }
    break;
  }
  return loaded;
}

function mergeLoadedMessages(state, loaded) {
  const knownBefore = new Set(
    state.allMessages.map(message => messageKey(message))
  );
  const byKey = new Map(
    state.allMessages.map(message => [messageKey(message), message])
  );
  for (const message of loaded) {
    byKey.set(messageKey(message), message);
  }
  state.allMessages = sortChatMessages(Array.from(byKey.values()));
  return knownBefore;
}

// announceMissed is set only for the reload after a stream reopen:
// outage arrivals (absent from the feed before load) get one notification.
async function loadMessages(state, announceMissed = false) {
  try {
    const loaded = await fetchAllMessagePages();
    const knownBefore = mergeLoadedMessages(state, loaded);
    if (announceMissed) {
      notifyMissed(
        state,
        missedIncomingMessages(loaded, knownBefore, state.localName)
      );
    }
    renderMessages(state);
  } catch (err) {
    // keep showing the last known feed
  }
}

async function refreshAll(state) {
  await loadMessages(state);
  await refreshPeers(state);
  await refreshContacts(state);
}

function setStreamStatus(text, className) {
  const statusElement = document.getElementById('stream-status');
  if (!statusElement) return;
  statusElement.className = 'status-dot ' + className;
  statusElement.title = text;
  statusElement.setAttribute('aria-label', text);
}

function setRefreshVisible(visible) {
  const refreshButton = document.getElementById('refresh');
  if (refreshButton) refreshButton.hidden = !visible;
}

function askNotificationPermission(state) {
  if (state.notificationAsked) return;
  if (typeof Notification === 'undefined') return;
  if (Notification.permission !== 'default') return;
  state.notificationAsked = true;
  Notification.requestPermission();
}

function onChatUnsupported(state) {
  setStreamStatus(
    t('chat.stream_unsupported', 'Live updates are not supported by this browser.'),
    'error'
  );
}

function onChatOpen(state, reopened) {
  askNotificationPermission(state);
  setStreamStatus(t('chat.live', 'Live updates connected.'), 'ok');
  if (reopened) {
    loadMessages(state, true);
  }
}

function onChatError(state) {
  setStreamStatus(
    t('chat.stream_lost', 'Live updates unavailable; reconnecting…'),
    'error'
  );
}

function chatEventHandlers(state) {
  return {
    message: function (message) {
      appendMessage(state, message);
      notifyMessage(state, message);
    },
    message_ack: function (ack) {
      if (ack.checksum) updateDelivered(state, ack.checksum, true);
    },
    message_failed: function (failed) {
      if (failed.checksum) markMessageFailed(state, failed.checksum);
    },
    peer: function (peer) { upsertPeer(state, peer); },
    peers: function (peers) { replacePeers(state, peers); },
    contact: function () { refreshContacts(state); },
  };
}

function chatStreamOptions(state) {
  return {
    onUnsupported: () => onChatUnsupported(state),
    onOpen: (reopened) => onChatOpen(state, reopened),
    onError: () => onChatError(state),
    pollFallback: () => refreshAll(state),
    immediateFallbackPoll: true,
    onFallbackStart: () => setRefreshVisible(true),
    onFallbackStop: () => setRefreshVisible(false),
    handlers: chatEventHandlers(state),
  };
}

function connectChatEvents(state) {
  state.stream = connectEvents(chatStreamOptions(state));
}

// Desktop notification for incoming messages while the tab is hidden.
// Permission requested once at stream open; refused/unsupported = no-op.
function notifyMessage(state, message) {
  if (!document.hidden) return;
  const sender = message.sender || state.localName || 'uchat';
  notifyDesktop(sender, message.message || '');
}

// Grouped notification for outage arrivals reloaded on stream reopen:
// fires while visible, one notification titled by the first sender.
function notifyMissed(state, messages) {
  if (!messages.length) return;
  const sender = messages[0].sender || state.localName || 'uchat';
  notifyDesktop(
    sender,
    t('chat.new_messages_count', '{count} new messages', {
      count: messages.length,
    })
  );
}

function updateSendButton(state) {
  const messageInput = state.elements.messageInput;
  const message = messageInput.value.trim();
  const bytes = envelopeBytes(messageInput.value);
  const disabled = !sendTarget(state) || !message || bytes > MAX_BYTES;
  state.elements.sendButton.disabled = disabled;
}

function updateMessagePlaceholder(state, enabled) {
  const messageInput = state.elements.messageInput;
  messageInput.disabled = !enabled;
  messageInput.placeholder = enabled
    ? t('chat.placeholder', 'Type something…')
    : t('chat.select_peer', 'Select a peer to send a message…');
}

function updateComposeTarget(state, enabled, label) {
  const composeTarget = state.elements.composeTarget;
  if (!composeTarget) return;
  composeTarget.textContent = enabled
    ? t('chat.message_to', 'Message to {peer}', { peer: label })
    : t('chat.select_peer', 'Select a peer to send a message…');
}

function updateChatHeadings(state, contact, peer, label) {
  const elements = state.elements;
  if (elements.chatTitle) {
    elements.chatTitle.textContent = contact
      ? label
      : t('chat.all_messages', 'All messages');
  }
  if (elements.chatSubtitle) {
    elements.chatSubtitle.textContent = contact
      ? [contact.id, peer ? peer.latency : ''].filter(Boolean).join(' · ')
      : t('chat.all_peers', 'all peers · history');
  }
}

function updateCompose(state) {
  const contact = selectedContact(state);
  const peer = selectedPeer(state);
  const enabled = Boolean(sendTarget(state));
  const label = contact ? displayContactName(contact) : '';
  updateMessagePlaceholder(state, enabled);
  updateComposeTarget(state, enabled, label);
  updateChatHeadings(state, contact, peer, label);
  renderContactActions(state);
  updateSendButton(state);
}

function bindMessageInput(state) {
  state.elements.messageInput.addEventListener('input', function () {
    updateCounter(
      state.elements.messageInput,
      state.elements.counterElement
    );
    updateSendButton(state);
  });
  state.elements.messageInput.addEventListener('keydown', function (event) {
    if (event.key !== 'Enter' || event.shiftKey) return;
    event.preventDefault();
    state.elements.sendForm.requestSubmit();
  });
}

function bindRefreshButton(state) {
  const refreshButton = state.elements.refreshButton;
  if (!refreshButton) return;
  refreshButton.addEventListener('click', function () {
    refreshAll(state);
  });
}

function showChatStatus(element, text, className) {
  element.textContent = text;
  element.className = className;
}

async function postJSON(path, payload) {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!response.ok) throw new Error(await response.text());
  return response;
}

function markPeerAdded(state, address) {
  state.elements.peerAddressInput.value = '';
  showChatStatus(
    state.elements.peerStatusElement,
    t('chat.peer_added', 'Handshake sent to {peer}.', { peer: address }),
    'status ok'
  );
}

async function onPeerSubmit(state, event) {
  event.preventDefault();
  const address = state.elements.peerAddressInput.value.trim();
  if (!address) return;
  try {
    await postJSON('/api/v1/peer', { address });
    markPeerAdded(state, address);
    if (!state.stream.isOpen()) {
      await refreshPeers(state);
    }
  } catch (err) {
    showChatStatus(
      state.elements.peerStatusElement,
      t('chat.peer_add_failed', 'Add failed: {error}', {
        error: err.message,
      }),
      'status error'
    );
  }
}

function bindRenameForm(state) {
  if (!state.elements.renameForm) return;
  state.elements.renameForm.addEventListener('submit', function (event) {
    return onRenameSubmit(state, event);
  });
}

async function onRenameSubmit(state, event) {
  event.preventDefault();
  const name = state.elements.renameInput.value.trim();
  try {
    await postJSON('/api/v1/name', { name: name });
    state.localName = name;
    const nameElement = document.getElementById('node-name-value');
    if (nameElement) nameElement.textContent = name;
    showChatStatus(state.elements.renameStatusElement,
      t('chat.renamed', 'Renamed to {name}.', { name: name }), 'status ok');
  } catch (err) {
    showChatStatus(state.elements.renameStatusElement,
      t('chat.rename_failed', 'Rename failed: {error}', { error: err.message }), 'status error');
  }
}

function bindPeerForm(state) {
  state.elements.peerForm.addEventListener('submit', function (event) {
    return onPeerSubmit(state, event);
  });
}

function markContactAdded(state, result, pubkey) {
  state.elements.contactPubkeyInput.value = '';
  showChatStatus(
    state.elements.contactStatusElement,
    t('chat.contact_added', 'Contact added: {id}.', {
      id: result.id || pubkey,
    }),
    'status ok'
  );
}

async function onContactSubmit(state, event) {
  event.preventDefault();
  const pubkey = state.elements.contactPubkeyInput.value.trim();
  if (!pubkey) return;
  try {
    const response = await postJSON('/api/v1/contact', { pubkey });
    const result = await response.json().catch(function () {
      return {};
    });
    markContactAdded(state, result, pubkey);
    await refreshContacts(state);
  } catch (err) {
    failContactSubmit(state, err);
  }
}

function failContactSubmit(state, err) {
  showChatStatus(
    state.elements.contactStatusElement,
    t('chat.contact_add_failed', 'Contact add failed: {error}', {
      error: err.message,
    }),
    'status error'
  );
}

async function onContactFileChange(state) {
  const fileInput = state.elements.contactPubkeyFileInput;
  const selectedFile = fileInput.files[0];
  fileInput.value = '';
  if (!selectedFile) return;
  try {
    const text = await selectedFile.text();
    state.elements.contactPubkeyInput.value = text.trim();
    state.elements.contactForm.requestSubmit();
  } catch (err) {
    showChatStatus(
      state.elements.contactStatusElement,
      t('chat.contact_add_failed', 'Contact add failed: {error}', {
        error: err.message,
      }),
      'status error'
    );
  }
}

function bindContactForm(state) {
  state.elements.contactForm.addEventListener('submit', function (event) {
    return onContactSubmit(state, event);
  });
  const fileInput = state.elements.contactPubkeyFileInput;
  fileInput.addEventListener('change', function () {
    return onContactFileChange(state);
  });
}

function checkChatMessageSize(state) {
  const messageInput = state.elements.messageInput;
  const fits = updateCounter(messageInput, state.elements.counterElement);
  if (fits) return true;
  showChatStatus(
    state.elements.statusElement,
    t('chat.too_large', 'Envelope too large: {bytes} bytes (max {max}).', {
      bytes: envelopeBytes(messageInput.value),
      max: MAX_BYTES,
    }),
    'status error'
  );
  return false;
}

function markMessageSent(state, peer, address, queued) {
  const messageInput = state.elements.messageInput;
  messageInput.value = '';
  updateCounter(messageInput, state.elements.counterElement);
  updateSendButton(state);
  const selectedView = selectedContact(state);
  const peerLabel = selectedView
    ? displayContactName(selectedView)
    : peer.name || address;
  const text = queued
    ? t('chat.queued_to',
        'Message queued for {peer} — will be sent when they reconnect.',
        { peer: peerLabel })
    : t('chat.sent_to', 'Message sent to {peer}.', { peer: peerLabel });
  showChatStatus(state.elements.statusElement, text, 'status ok');
}

async function postChatMessage(target, message) {
  const response = await postJSON('/api/v1/message', {
    address: target.address, message });
  const result = await response.json().catch(function () {
    return {};
  });
  return result.status === 'queued';
}

async function onSendSubmit(state, event) {
  event.preventDefault();
  const target = sendTarget(state);
  if (!target) return;
  const message = state.elements.messageInput.value.trim();
  if (!message) return;
  if (!checkChatMessageSize(state)) return;
  try {
    const queued = await postChatMessage(target, message);
    markMessageSent(state, target.peer, target.address, queued);
    if (!state.stream.isOpen()) {
      await loadMessages(state);
    }
  } catch (err) {
    failSendSubmit(state, err);
  }
}

function failSendSubmit(state, err) {
  showChatStatus(
    state.elements.statusElement,
    t('chat.send_failed', 'Send failed: {error}', { error: err.message }),
    'status error'
  );
}

function bindSendForm(state) {
  state.elements.sendForm.addEventListener('submit', function (event) {
    return onSendSubmit(state, event);
  });
}

function bindChatForms(state) {
  bindMessageInput(state);
  bindRefreshButton(state);
  bindPeerForm(state);
  bindRenameForm(state);
  bindContactForm(state);
  bindSendForm(state);
}

(function initChat() {
  if (!document.getElementById('send-form')) return;
  const state = createChatState();
  captureChatElements(state);
  bindChatForms(state);
  connectChatEvents(state);
  renderPeerList(state);
  updateCounter(
    state.elements.messageInput,
    state.elements.counterElement
  );
  updateCompose(state);
  refreshAll(state);
})();
