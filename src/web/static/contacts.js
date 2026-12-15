// Contacts page: list, states, accept/refuse, Demandes (limbo messages).
const statusElement = document.getElementById('status');

function setStatus(text, className) {
  if (!statusElement) return;
  statusElement.textContent = text;
  statusElement.className = 'status ' + className;
}

function contactStateLabel(state) {
  return translatedContactState(state) || state || '';
}

function contactTitle(contact) {
  return contact.nickname || contact.name || contact.id;
}
function makeActionButton(actionName, label, contactID) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'contact-action-button';
  button.textContent = label;
  button.addEventListener('click', () => {
    runContactAction(actionName, contactID);
  });
  return button;
}

async function runContactAction(actionName, contactID) {
  try {
    const response = await fetch('/api/v1/contact/' + contactID + '/' + actionName, { method: 'POST' });
    if (!response.ok) throw new Error(await response.text());
    await loadContacts();
  } catch (err) {
    setStatus(t('chat.contact_action_failed', 'Action failed: {error}', { error: String(err.message || err) }), 'error');
  }
}

function renderDemande(message) {
  const item = document.createElement('li');
  const seq = document.createElement('span');
  seq.className = 'demande-seq';
  seq.textContent = '#' + (message.seq || 0);
  item.appendChild(seq);
  item.appendChild(document.createTextNode(' ' + message.message));
  return item;
}
async function fetchDemandes(contact) {
  const response = await fetch('/api/v1/contact/' + contact.id + '/limbo-messages');
  if (!response.ok) throw new Error(await response.text());
  return await response.json();
}

function renderDemandesList(messages) {
  const list = document.createElement('ul');
  list.className = 'demandes';
  for (const message of messages) list.appendChild(renderDemande(message));
  if (messages.length === 0) {
    const empty = document.createElement('li');
    empty.textContent = t('contacts.no_demandes', 'No withheld messages.');
    list.appendChild(empty);
  }
  return list;
}

async function loadDemandes(contact, box) {
  const heading = document.createElement('h3');
  heading.textContent = t('contacts.demandes', 'Requests');
  box.appendChild(heading);
  try {
    const messages = await fetchDemandes(contact);
    box.appendChild(renderDemandesList(messages));
  } catch (err) {
    setStatus(t('contacts.load_failed', 'Failed to load requests: {error}', { error: String(err.message || err) }), 'error');
  }
}

function appendNicknameForm(entry, contact) {
  const form = document.createElement('form');
  form.className = 'add-nickname';
  const input = document.createElement('input');
  input.className = 'nickname-input';
  input.type = 'text';
  input.value = contact.nickname || '';
  input.placeholder = t('contacts.nickname_placeholder', 'Nickname');
  const button = document.createElement('button');
  button.type = 'submit';
  button.textContent = t('contacts.set_nickname', 'Save');
  form.appendChild(input);
  form.appendChild(button);
  form.addEventListener('submit', function (event) {
    return onNicknameSubmit(event, contact.id, input.value);
  });
  entry.appendChild(form);
}

async function onNicknameSubmit(event, contactID, nickname) {
  event.preventDefault();
  try {
    const response = await fetch('/api/v1/contact/' + contactID + '/nickname', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ nickname: nickname }),
    });
    if (!response.ok) throw new Error(await response.text());
    setStatus(t('contacts.nickname_saved', 'Nickname saved.'), 'status ok');
    await loadContacts();
  } catch (err) {
    setStatus(t('contacts.nickname_failed', 'Nickname failed: {error}', {
      error: String(err.message || err),
    }), 'status error');
  }
}

function renderContact(contact) {
  const entry = document.createElement('section');
  entry.className = 'contact-entry';
  const title = document.createElement('h3');
  title.textContent = contactTitle(contact);
  entry.appendChild(title);
  const meta = document.createElement('p');
  meta.className = 'compose-target';
  meta.textContent = contact.id + ' · ' + contactStateLabel(contact.state);
  entry.appendChild(meta);
  if (contact.state !== 'refused') appendNicknameForm(entry, contact);
  appendContactAction(entry, contact);
  return entry;
}

function appendContactAction(entry, contact) {
  if (contact.state === 'refused') {
    entry.appendChild(makeActionButton('unrefuse',
      t('contacts.unrefuse', 'Cancel refusal'), contact.id));
    return;
  }
  appendIncomingAction(entry, contact);
}

function appendIncomingAction(entry, contact) {
  if (contact.state !== 'incoming') {
    return;
  }
  entry.appendChild(makeActionButton('accept', t('chat.accept_contact', 'Accept'), contact.id));
  entry.appendChild(makeActionButton('refuse', t('chat.refuse_contact', 'Refuse'), contact.id));
  const box = document.createElement('div');
  entry.appendChild(box);
  loadDemandes(contact, box);
}
function renderContacts(contacts) {
  const list = document.getElementById('contacts-list');
  if (!list) return;
  list.replaceChildren();
  if (!contacts || contacts.length === 0) {
    const empty = document.createElement('p');
    empty.textContent = t('contacts.empty', 'No contacts yet.');
    list.appendChild(empty);
    return;
  }
  const refused = contacts.filter((contact) => contact.state === 'refused');
  for (const contact of contacts) {
    if (contact.state !== 'refused') list.appendChild(renderContact(contact));
  }
  appendRefusedContacts(list, refused);
}

function appendRefusedContacts(list, refused) {
  if (refused.length === 0) return;
  const heading = document.createElement('h3');
  heading.className = 'contacts-refused-title';
  heading.textContent = t('contacts.refused_title', 'Refused contacts');
  list.appendChild(heading);
  for (const contact of refused) list.appendChild(renderContact(contact));
}

async function loadContacts() {
  try {
    const response = await fetch('/api/v1/contacts');
    if (!response.ok) throw new Error(await response.text());
    renderContacts(await response.json());
    setStatus('', '');
  } catch (err) {
    setStatus(t('contacts.load_failed', 'Failed to load requests: {error}', { error: String(err.message || err) }), 'error');
  }
}

(function initContacts() {
  if (!document.getElementById('contacts-list')) return;
  loadContacts();
})();
