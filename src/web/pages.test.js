'use strict';
// Behavioural tests for page scripts chat/logs/peers/contacts.
// Loads uchat.js + one page script per fake-DOM env (DOM/fetch/timers/
// EventSource stubbed). Shared helpers: see stream_action.test.js.
const assert = require('assert');
const fs = require('fs');
const path = require('path');
const staticDir = path.join(__dirname, 'static');
const realSetTimeout = setTimeout;
const CHAT_MAX_BYTES = 1252;
const BINARY_HEADER_SIZE = 102;
function readStatic(name) {
  return fs.readFileSync(path.join(staticDir, name), 'utf8');
}
const uchatSource = readStatic('uchat.js');
const sharedSource = uchatSource.slice(uchatSource.indexOf('const PAGE_SIZE'));
function fakeT(key, fallback, vars) {
  let text = fallback || key;
  if (vars) {
    text = text.replace(/\{(\w+)\}/g, (match, name) =>
      Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : match);
  }
  return text;
}
async function flush() {
  for (let round = 0; round < 8; round++) {
    await Promise.resolve();
    await new Promise((resolve) => realSetTimeout(resolve, 0));
  }
}
function descendantsOf(root, includeSelf) {
  const found = includeSelf ? [root] : [];
  for (const child of root.children) {
    found.push(child, ...descendantsOf(child, true));
  }
  return found;
}
function matchesPart(element, part) {
  if (part.startsWith('#')) return element.id === part.slice(1);
  if (part.startsWith('.')) return element.classes.has(part.slice(1));
  if (part.startsWith('[')) {
    const inner = part.slice(1, -1);
    const eqAt = inner.indexOf('=');
    if (eqAt < 0) return element.getAttribute(inner) !== null;
    const want = inner.slice(eqAt + 1).replace(/^"|"$/g, '');
    return element.getAttribute(inner.slice(0, eqAt)) === want;
  }
  return element.tagName === part.toUpperCase();
}
function findAll(root, selector, includeSelf) {
  const parts = selector.trim().split(/\s+/);
  let current = descendantsOf(root, includeSelf)
    .filter((element) => matchesPart(element, parts[0]));
  for (const part of parts.slice(1)) {
    const next = [];
    for (const element of current) {
      for (const candidate of descendantsOf(element, false)) {
        if (matchesPart(candidate, part)) next.push(candidate);
      }
    }
    current = next;
  }
  return current;
}
class FakeElement {
  constructor(tagName) {
    this.tagName = String(tagName).toUpperCase();
    this.children = [];
    this.parentNode = null;
    this.nodeType = 1;
    this.ownText = '';
    this.classes = new Set();
    this.attributes = {};
    this.listeners = {};
    this.style = {};
    this.value = '';
    this.disabled = false;
    this.hidden = false;
    this.title = '';
    this.id = '';
    this.files = [];
    this.rows = [];
    this.cells = [];
    this.scrollTop = 0;
    this.scrollHeight = 0;
    this.clientHeight = 0;
    const element = this;
    this.classList = {
      add: (...names) => names.forEach((name) => element.classes.add(name)),
      remove: (...names) => names.forEach((name) => element.classes.delete(name)),
      toggle: (name, force) => {
        const active = force === undefined ? !element.classes.has(name) : Boolean(force);
        if (active) { element.classes.add(name); } else { element.classes.delete(name); }
        return active;
      },
      contains: (name) => element.classes.has(name),
    };
  }
  get className() { return Array.from(this.classes).join(' '); }
  set className(value) {
    this.classes = new Set(String(value).split(/\s+/).filter(Boolean));
  }
  get textContent() {
    let text = this.ownText;
    for (const child of this.children) text += child.textContent || '';
    return text;
  }
  set textContent(value) {
    this.ownText = value === null || value === undefined ? '' : String(value);
    this.children = [];
    this.rows = [];
    this.cells = [];
  }
  appendChild(child) {
    child.parentNode = this;
    this.children.push(child);
    return child;
  }
  append(...nodes) {
    for (const node of nodes) this.appendChild(node);
  }
  replaceChildren(...nodes) {
    this.children = [];
    this.rows = [];
    this.cells = [];
    this.ownText = '';
    for (const node of nodes) this.appendChild(node);
  }
  before(node) {
    const parent = this.parentNode;
    if (!parent) return;
    const index = parent.children.indexOf(this);
    node.parentNode = parent;
    parent.children.splice(index, 0, node);
  }
  remove() {
    const parent = this.parentNode;
    if (!parent) return;
    const index = parent.children.indexOf(this);
    if (index >= 0) parent.children.splice(index, 1);
    this.parentNode = null;
  }
  setAttribute(name, value) {
    this.attributes[name] = String(value);
    if (name === 'id') this.id = String(value);
  }
  getAttribute(name) {
    return Object.prototype.hasOwnProperty.call(this.attributes, name) ? this.attributes[name] : null;
  }
  addEventListener(kind, callback) {
    if (!this.listeners[kind]) this.listeners[kind] = [];
    this.listeners[kind].push(callback);
  }
  async dispatch(kind, event) {
    const evt = event || {};
    if (!evt.target) evt.target = this;
    if (!evt.preventDefault) evt.preventDefault = function () {};
    const callbacks = this.listeners[kind] || [];
    for (const callback of callbacks) await callback(evt);
    return evt;
  }
  click() { return this.dispatch('click'); }
  focus() { this.focused = true; }
  requestSubmit() { return this.dispatch('submit'); }
  insertRow() {
    const row = new FakeElement('tr');
    this.rows.push(row);
    this.appendChild(row);
    return row;
  }
  insertCell() {
    const cell = new FakeElement('td');
    this.cells.push(cell);
    this.appendChild(cell);
    return cell;
  }
  querySelector(selector) { return findAll(this, selector, false)[0] || null; }
  querySelectorAll(selector) { return findAll(this, selector, false); }
}
class FakeDocument {
  constructor() {
    this.body = new FakeElement('body');
    this.documentElement = new FakeElement('html');
    this.documentElement.lang = 'en';
    this.hidden = false;
    this.listeners = {};
  }
  createElement(tagName) { return new FakeElement(tagName); }
  createTextNode(text) {
    const node = new FakeElement('#text');
    node.nodeType = 3;
    node.ownText = String(text);
    return node;
  }
  getElementById(id) {
    return findAll(this.body, '#' + id, true)[0] || null;
  }
  querySelector(selector) {
    return findAll(this.body, selector, true)[0] || null;
  }
  querySelectorAll(selector) { return findAll(this.body, selector, true); }
  addEventListener(kind, callback) {
    if (!this.listeners[kind]) this.listeners[kind] = [];
    this.listeners[kind].push(callback);
  }
  fire(kind, event) {
    for (const callback of this.listeners[kind] || []) callback(event || {});
  }
}
function fakeResponse(route) {
  const status = route.status || 200;
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => {
      if (route.jsonError) throw new Error('invalid json');
      return route.body === undefined ? {} : route.body;
    },
    text: async () => (route.text !== undefined ? route.text : JSON.stringify(route.body || '')),
  };
}
function makeEnv(options) {
  const opts = options || {};
  const env = {
    document: new FakeDocument(),
    fetchCalls: [],
    routes: new Map(),
    timeouts: [],
    intervals: [],
    eventSources: [],
    notifications: [],
    notificationRequests: 0,
    consoleErrors: [],
    windowFocused: false,
    windowListeners: {},
  };
  let timerCounter = 0;
  env.setTimeoutFake = (callback, delay) => {
    const record = { id: ++timerCounter, callback, delay, cleared: false, fired: false };
    env.timeouts.push(record);
    return record.id;
  };
  env.clearTimeoutFake = (id) => {
    const record = env.timeouts.find((entry) => entry.id === id);
    if (record) record.cleared = true;
  };
  env.setIntervalFake = (callback, delay) => {
    const record = { id: ++timerCounter, callback, delay, cleared: false };
    env.intervals.push(record);
    return record.id;
  };
  env.clearIntervalFake = (id) => {
    for (const record of env.intervals) if (record.id === id) record.cleared = true;
  };
  env.runTimeouts = () => {
    const due = env.timeouts.filter((record) => !record.cleared && !record.fired);
    for (const record of due) {
      record.fired = true;
      record.callback();
    }
  };
  env.runIntervals = () => {
    for (const record of env.intervals) if (!record.cleared) record.callback();
  };
  env.route = (url, route) => env.routes.set(url, route);
  env.fetch = async (url, fetchOptions) => {
    env.fetchCalls.push({ url: String(url), options: fetchOptions || {} });
    const route = env.routes.get(String(url));
    if (!route) return fakeResponse({ status: 404, text: 'no route: ' + url });
    if (route.handler) return route.handler(url, fetchOptions);
    if (route.reject) throw route.reject;
    return fakeResponse(route);
  };
  env.callsTo = (url) => env.fetchCalls.filter((call) => call.url === url);
  if (opts.eventSource === false) {
    env.eventSourceClass = undefined;
  } else {
    env.eventSourceClass = class FakeEventSource {
      constructor(url) {
        this.url = url;
        this.readyState = 0;
        this.listeners = {};
        this.closed = false;
        env.eventSources.push(this);
      }
      addEventListener(kind, callback) {
        if (!this.listeners[kind]) this.listeners[kind] = [];
        this.listeners[kind].push(callback);
      }
      removeEventListener(kind, callback) {
        const list = this.listeners[kind] || [];
        const index = list.indexOf(callback);
        if (index >= 0) list.splice(index, 1);
      }
      emit(kind, payload) {
        const event = { data: typeof payload === 'string' ? payload : JSON.stringify(payload) };
        for (const callback of this.listeners[kind] || []) callback(event);
      }
      open() {
        this.readyState = 1;
        if (this.onopen) this.onopen({});
      }
      fail() {
        this.readyState = 0;
        if (this.onerror) this.onerror({});
      }
      close() {
        this.closed = true;
        this.readyState = 2;
      }
    };
  }
  env.window = {
    addEventListener: (kind, callback) => {
      if (!env.windowListeners[kind]) env.windowListeners[kind] = [];
      env.windowListeners[kind].push(callback);
    },
    focus: () => { env.windowFocused = true; },
  };
  env.fireWindow = (kind) => {
    for (const callback of env.windowListeners[kind] || []) callback({});
  };
  env.consoleFake = {
    error: (...args) => env.consoleErrors.push(args),
    log: () => {},
    warn: () => {},
  };
  env.add = (id, tagName, parent) => {
    const element = new FakeElement(tagName || 'div');
    element.id = id;
    element.setAttribute('id', id);
    (parent || env.document.body).appendChild(element);
    return element;
  };
  env.addClass = (tagName, className, parent) => {
    const element = new FakeElement(tagName);
    element.className = className;
    (parent || env.document.body).appendChild(element);
    return element;
  };
  if (opts.notification === 'none') {
    env.notificationClass = undefined;
  } else {
    env.notificationClass = class FakeNotification {
      constructor(title, notifyOptions) {
        this.title = title;
        this.body = notifyOptions && notifyOptions.body;
        this.closed = false;
        env.notifications.push(this);
      }
      close() { this.closed = true; }
      static requestPermission() {
        env.notificationRequests += 1;
        return Promise.resolve();
      }
    };
    env.notificationClass.permission = opts.notification || 'default';
  }
  return env;
}
function loadPage(env, fileName, exportNames) {
  let source = readStatic(fileName);
  if (fileName === 'chat.js') {
    source = source.replace(/\{\{(\w+)\}\}/g, (match, name) => {
      if (name === 'MAX_MESSAGE_SIZE') return String(CHAT_MAX_BYTES);
      if (name === 'BINARY_HEADER_SIZE') return String(BINARY_HEADER_SIZE);
      return '0';
    });
  }
  const combined = sharedSource + '\n' + source;
  const factory = new Function(
    'document', 'window', 'fetch', 'EventSource', 'setTimeout', 'clearTimeout',
    'setInterval', 'clearInterval', 'Notification', 'console', 't',
    combined + '\nreturn {' + exportNames.join(',') + '};'
  );
  return factory(
    env.document, env.window, env.fetch, env.eventSourceClass,
    env.setTimeoutFake, env.clearTimeoutFake, env.setIntervalFake,
    env.clearIntervalFake, env.notificationClass, env.consoleFake, fakeT
  );
}
async function testChatHelpers() {
  const env = makeEnv();
  const api = loadPage(env, 'chat.js', [
    'byteLength', 'loadJSON', 'peerPort', 'deliveryText', 'atBottom',
    'envelopeBytes', 'updateCounter', 'setDelivery', 'notifyDesktop', 'formatTimestamp',
  ]);
  assert.strictEqual(api.byteLength(''), 0);
  assert.strictEqual(api.byteLength('abc'), 3);
  assert.strictEqual(api.byteLength('é'), 2);
  assert.strictEqual(api.byteLength('→'), 3);
  assert.strictEqual(api.peerPort({ address: '127.0.0.1:3456' }), 3456);
  assert.strictEqual(api.peerPort({ address: '[::1]:8080' }), 8080);
  assert.strictEqual(api.peerPort({ address: 'noport' }), 0);
  assert.strictEqual(api.deliveryText('delivered'), 'delivered');
  assert.strictEqual(api.deliveryText('failed'), 'retry abandoned');
  assert.strictEqual(api.deliveryText('retrying'), 'retry in progress');
  assert.strictEqual(api.deliveryText(undefined), 'retry in progress');
  assert.strictEqual(api.atBottom({ scrollTop: 90, clientHeight: 10, scrollHeight: 100 }), true);
  assert.strictEqual(api.atBottom({ scrollTop: 88, clientHeight: 10, scrollHeight: 100 }), false);
  assert.strictEqual(api.envelopeBytes(''), BINARY_HEADER_SIZE);
  assert.strictEqual(api.envelopeBytes('abc'), BINARY_HEADER_SIZE + 3);
  const counter = new FakeElement('span');
  const smallInput = { value: 'abc' };
  assert.strictEqual(api.updateCounter(smallInput, counter), true);
  assert.strictEqual(counter.textContent, (BINARY_HEADER_SIZE + 3) + ' / ' + CHAT_MAX_BYTES + ' envelope bytes');
  assert.strictEqual(counter.classList.contains('over'), false);
  const bigText = 'x'.repeat(CHAT_MAX_BYTES - BINARY_HEADER_SIZE + 1);
  assert.strictEqual(api.updateCounter({ value: bigText }, counter), false);
  assert.strictEqual(counter.textContent, (CHAT_MAX_BYTES + 1) + ' / ' + CHAT_MAX_BYTES + ' envelope bytes');
  assert.strictEqual(counter.classList.contains('over'), true);
  assert.strictEqual(api.formatTimestamp(''), '');
  assert.strictEqual(api.formatTimestamp('garbage'), '');
  assert.ok(api.formatTimestamp('2026-01-02T03:04:05').length > 0);
  assert.doesNotThrow(() => api.setDelivery(null, 'delivered', 'sum', ''));
  const delivery = new FakeElement('span');
  api.setDelivery(delivery, 'failed', 'abc123', '2026-01-02T03:04:05');
  assert.strictEqual(delivery.className, 'delivery failed');
  assert.strictEqual(delivery.getAttribute('aria-label'), 'retry abandoned');
  assert.ok(delivery.title.includes('checksum: abc123'));
  assert.ok(delivery.title.includes('received:'));
  env.route('/ok', { body: { answer: 1 } });
  assert.deepStrictEqual(await api.loadJSON('/ok'), { answer: 1 });
  env.route('/missing', { status: 404, text: 'nope' });
  await assert.rejects(api.loadJSON('/missing'), /HTTP 404/);
  api.notifyDesktop('Title', 'Body');
  assert.strictEqual(env.notifications.length, 0);
  const grantedEnv = makeEnv({ notification: 'granted' });
  const grantedApi = loadPage(grantedEnv, 'chat.js', ['notifyDesktop']);
  grantedApi.notifyDesktop('Hello', 'World');
  assert.strictEqual(grantedEnv.notifications.length, 1);
  assert.strictEqual(grantedEnv.notifications[0].title, 'Hello');
  assert.strictEqual(grantedEnv.notifications[0].body, 'World');
  grantedEnv.notifications[0].onclick();
  assert.strictEqual(grantedEnv.windowFocused, true);
  assert.strictEqual(grantedEnv.notifications[0].closed, true);
  const noneEnv = makeEnv({ notification: 'none' });
  const noneApi = loadPage(noneEnv, 'chat.js', ['notifyDesktop']);
  assert.doesNotThrow(() => noneApi.notifyDesktop('Title', 'Body'));
}
function testLogsHelpers() {
  const env = makeEnv();
  const statusEl = env.add('status', 'span');
  const refreshEl = env.add('refresh', 'select');
  refreshEl.value = '10';
  const api = loadPage(env, 'logs.js', ['formatTime', 'formatAttr', 'selectedSeconds', 'setStatus']);
  assert.strictEqual(api.formatTime(''), '');
  assert.strictEqual(api.formatTime('garbage'), 'garbage');
  const formatted = api.formatTime('2026-01-02T03:04:05');
  assert.ok(formatted.length > 0 && formatted !== '2026-01-02T03:04:05');
  assert.strictEqual(api.formatAttr('plain'), 'plain');
  assert.strictEqual(api.formatAttr(5), '5');
  assert.strictEqual(api.formatAttr(null), 'null');
  assert.strictEqual(api.formatAttr({ a: 1 }), '{"a":1}');
  assert.strictEqual(api.selectedSeconds(), 10);
  api.setStatus('hello', 'error');
  assert.strictEqual(statusEl.textContent, 'hello');
  assert.strictEqual(statusEl.className, 'status error');
  const bareEnv = makeEnv();
  const bareApi = loadPage(bareEnv, 'logs.js', ['selectedSeconds', 'setStatus']);
  assert.strictEqual(bareApi.selectedSeconds(), 5);
  assert.doesNotThrow(() => bareApi.setStatus('x', 'ok'));
}
function testPeersHelpers() {
  const env = makeEnv();
  const statusEl = env.add('status', 'span');
  const api = loadPage(env, 'peers.js', ['formatMode', 'setStatus', 'addRow', 'setStreamDot']);
  assert.strictEqual(api.formatMode(null), '-');
  assert.strictEqual(api.formatMode(''), '-');
  assert.strictEqual(api.formatMode('headless'), 'server');
  assert.strictEqual(api.formatMode('person'), 'person');
  assert.strictEqual(api.formatMode('node'), 'person');
  api.setStatus('peers down', 'error');
  assert.strictEqual(statusEl.textContent, 'peers down');
  assert.strictEqual(statusEl.className, 'status error');
  const table = new FakeElement('tbody');
  api.addRow(table, { address: '1.2.3.4:5', name: 'bob', mode: 'headless', peer_count: 3, latency: '2 ms' });
  assert.strictEqual(table.rows.length, 1);
  assert.deepStrictEqual(table.rows[0].cells.map((cell) => cell.textContent), ['1.2.3.4:5', 'bob', 'server', '3', '2 ms']);
  api.addRow(table, { address: 'a:1' });
  assert.deepStrictEqual(table.rows[1].cells.map((cell) => cell.textContent), ['a:1', '', '-', '-', '-']);
  assert.doesNotThrow(() => api.setStreamDot(true));
  const dot = env.add('stream-dot', 'span');
  api.setStreamDot(true);
  assert.strictEqual(dot.className, 'status-dot ok');
  assert.strictEqual(dot.title, 'Live updates connected.');
  assert.strictEqual(dot.getAttribute('aria-label'), 'Live updates connected.');
  api.setStreamDot(false);
  assert.strictEqual(dot.className, 'status-dot error');
}
async function testContactsHelpers() {
  const env = makeEnv();
  const statusEl = env.add('status', 'span');
  const api = loadPage(env, 'contacts.js', [
    'contactStateLabel', 'contactTitle', 'makeActionButton', 'runContactAction',
    'renderDemande', 'loadDemandes', 'renderContacts',
  ]);
  assert.strictEqual(api.contactStateLabel('candidate'), 'to propose');
  assert.strictEqual(api.contactStateLabel('outgoing'), 'offer sent');
  assert.strictEqual(api.contactStateLabel('incoming'), 'request received');
  assert.strictEqual(api.contactStateLabel('accepted'), 'accepted');
  assert.strictEqual(api.contactStateLabel(''), '');
  assert.strictEqual(api.contactTitle({ nickname: 'Bobby', name: 'bob', id: 'fp1' }), 'Bobby');
  assert.strictEqual(api.contactTitle({ name: 'bob', id: 'fp1' }), 'bob');
  assert.strictEqual(api.contactTitle({ id: 'fp1' }), 'fp1');
  const demande = api.renderDemande({ seq: 7, message: 'hello' });
  assert.strictEqual(demande.className, '');
  assert.strictEqual(demande.children[0].className, 'demande-seq');
  assert.strictEqual(demande.children[0].textContent, '#7');
  assert.strictEqual(demande.textContent, '#7 hello');
  assert.strictEqual(api.renderDemande({ message: 'x' }).children[0].textContent, '#0');
  env.route('/api/v1/contact/fp-bob/accept', { body: {} });
  env.route('/api/v1/contacts', { body: [] });
  const button = api.makeActionButton('accept', 'Accept', 'fp-bob');
  assert.strictEqual(button.type, 'button');
  assert.strictEqual(button.className, 'contact-action-button');
  assert.strictEqual(button.textContent, 'Accept');
  await button.click();
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/contact/fp-bob/accept').length, 1);
  assert.strictEqual(env.callsTo('/api/v1/contact/fp-bob/accept')[0].options.method, 'POST');
  assert.strictEqual(env.callsTo('/api/v1/contacts').length, 1);
  env.route('/api/v1/contact/fp-bob/refuse', { status: 400, text: 'bad key' });
  await api.runContactAction('refuse', 'fp-bob');
  assert.strictEqual(statusEl.textContent, 'Action failed: bad key');
  assert.strictEqual(statusEl.className, 'status error');
  const box = new FakeElement('div');
  env.route('/api/v1/contact/fp-bob/limbo-messages', { body: [{ seq: 2, message: 'second' }, { seq: 1, message: 'first' }] });
  await api.loadDemandes({ id: 'fp-bob' }, box);
  assert.strictEqual(box.children[0].textContent, 'Requests');
  assert.strictEqual(box.children[1].className, 'demandes');
  assert.strictEqual(box.children[1].children.length, 2);
  assert.strictEqual(box.children[1].children[0].textContent, '#2 second');
  const emptyBox = new FakeElement('div');
  env.route('/api/v1/contact/fp-bob/limbo-messages', { body: [] });
  await api.loadDemandes({ id: 'fp-bob' }, emptyBox);
  assert.strictEqual(emptyBox.children[1].children[0].textContent, 'No withheld messages.');
  const listEl = env.add('contacts-list', 'div');
  api.renderContacts([]);
  assert.strictEqual(listEl.children[0].textContent, 'No contacts yet.');
  api.renderContacts([{ id: 'fp-bob', name: 'bob', state: 'accepted' }]);
  assert.strictEqual(listEl.children[0].className, 'contact-entry');
  assert.strictEqual(listEl.children[0].children[0].textContent, 'bob');
  assert.strictEqual(listEl.children[0].children[1].textContent, 'fp-bob · accepted');
}
async function testPeersPage() {
  const env = makeEnv();
  const table = env.add('peers-table', 'table');
  const tbody = new FakeElement('tbody');
  table.appendChild(tbody);
  const statusEl = env.add('status', 'span');
  const dot = env.add('stream-dot', 'span');
  env.route('/api/v1/peers', { body: [
    { address: '127.0.0.1:3456', name: 'bob', mode: 'person', peer_count: 2, latency: '3 ms' },
    { address: '127.0.0.1:3457', name: 'hub', mode: 'headless', peer_count: 5, latency: '9 ms' },
  ] });
  loadPage(env, 'peers.js', []);
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/peers').length, 1);
  assert.strictEqual(tbody.rows.length, 2);
  assert.deepStrictEqual(tbody.rows[0].cells.map((cell) => cell.textContent), ['127.0.0.1:3456', 'bob', 'person', '2', '3 ms']);
  assert.strictEqual(tbody.rows[1].cells[2].textContent, 'server');
  assert.strictEqual(env.eventSources.length, 1);
  const source = env.eventSources[0];
  assert.strictEqual(source.url, '/api/v1/events');
  source.open();
  assert.strictEqual(dot.className, 'status-dot ok');
  source.emit('peer', { address: '127.0.0.1:3456', name: 'bob2', mode: 'person', peer_count: 7, latency: '4 ms' });
  assert.strictEqual(tbody.rows.length, 2);
  assert.strictEqual(tbody.rows[0].cells[1].textContent, 'bob2');
  assert.strictEqual(tbody.rows[0].cells[3].textContent, '7');
  source.emit('peer', { address: '127.0.0.1:9999', name: 'new', mode: 'person', peer_count: 0, latency: '' });
  assert.strictEqual(tbody.rows.length, 3);
  assert.strictEqual(tbody.rows[2].cells[4].textContent, '-');
  source.emit('peers', [{ address: '127.0.0.1:1111', name: 'solo', mode: 'person', peer_count: 1, latency: '1 ms' }]);
  assert.strictEqual(tbody.rows.length, 1);
  assert.strictEqual(tbody.rows[0].cells[1].textContent, 'solo');
  source.fail();
  assert.strictEqual(dot.className, 'status-dot error');
  assert.ok(statusEl.textContent === '' || statusEl.className === '');
}
async function testPeersPageErrors() {
  const env = makeEnv();
  env.add('peers-table', 'table');
  const statusEl = env.add('status', 'span');
  env.route('/api/v1/peers', { reject: new Error('network down') });
  loadPage(env, 'peers.js', []);
  await flush();
  assert.strictEqual(env.consoleErrors.length, 1);
  assert.ok(statusEl.textContent.includes('Failed to load peers: network down'));
  assert.strictEqual(statusEl.className, 'status error');
  const guardEnv = makeEnv();
  loadPage(guardEnv, 'peers.js', []);
  await flush();
  assert.strictEqual(guardEnv.fetchCalls.length, 0);
  assert.strictEqual(guardEnv.eventSources.length, 0);
}
async function testContactsPage() {
  const env = makeEnv();
  const listEl = env.add('contacts-list', 'div');
  env.add('status', 'span');
  env.route('/api/v1/contacts', { body: [
    { id: 'fp-bob', name: 'bob', state: 'accepted' },
    { id: 'fp-carol', name: 'carol', state: 'incoming' },
  ] });
  env.route('/api/v1/contact/fp-carol/limbo-messages', { body: [{ seq: 1, message: 'hi carol' }] });
  env.route('/api/v1/contact/fp-carol/accept', { body: {} });
  loadPage(env, 'contacts.js', []);
  await flush();
  assert.strictEqual(listEl.children.length, 2);
  assert.strictEqual(listEl.children[0].children[0].textContent, 'bob');
  const carolEntry = listEl.children[1];
  assert.strictEqual(carolEntry.children.length, 6);
  assert.strictEqual(carolEntry.children[3].textContent, 'Accept');
  assert.strictEqual(carolEntry.children[4].textContent, 'Refuse');
  const demandesBox = carolEntry.children[5];
  assert.strictEqual(demandesBox.children[0].textContent, 'Requests');
  assert.strictEqual(demandesBox.children[1].children[0].textContent, '#1 hi carol');
  env.route('/api/v1/contact/fp-bob/nickname', { body: { status: 'nickname-set' } });
  const bobEntry = listEl.children[0];
  const nicknameForm = bobEntry.children[2];
  const nicknameInput = nicknameForm.children[0];
  nicknameInput.value = 'bobby';
  await nicknameForm.dispatch('submit');
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/contact/fp-bob/nickname').length, 1);
  assert.deepStrictEqual(
    JSON.parse(env.callsTo('/api/v1/contact/fp-bob/nickname')[0].options.body),
    { nickname: 'bobby' });
  await carolEntry.children[3].click();
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/contact/fp-carol/accept').length, 1);
  assert.strictEqual(env.callsTo('/api/v1/contacts').length, 3);
  const guardEnv = makeEnv();
  loadPage(guardEnv, 'contacts.js', []);
  await flush();
  assert.strictEqual(guardEnv.fetchCalls.length, 0);
  const errEnv = makeEnv();
  errEnv.add('contacts-list', 'div');
  const errStatus = errEnv.add('status', 'span');
  errEnv.route('/api/v1/contacts', { status: 500, text: 'boom' });
  loadPage(errEnv, 'contacts.js', []);
  await flush();
  assert.ok(errStatus.textContent.includes('Failed to load requests: boom'));
  assert.strictEqual(errStatus.className, 'status error');
}
async function testLogsPage() {
  const env = makeEnv();
  const listEl = env.add('logs', 'ul');
  const counterEl = env.add('count', 'span');
  const statusEl = env.add('status', 'span');
  const refreshEl = env.add('refresh', 'select');
  refreshEl.value = '5';
  env.route('/api/v1/logs', { body: [
    { time: '2026-01-02T03:04:05', level: 'INFO', msg: 'hello', extra: 1 },
  ] });
  loadPage(env, 'logs.js', []);
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/logs').length, 1);
  assert.strictEqual(counterEl.textContent, '1 / 80 events');
  assert.strictEqual(listEl.children.length, 1);
  const firstItem = listEl.children[0];
  assert.strictEqual(firstItem.className, 'log-entry');
  assert.strictEqual(firstItem.children[0].className, 'log-time');
  assert.strictEqual(firstItem.children[0].dateTime, '2026-01-02T03:04:05');
  assert.ok(firstItem.children[0].textContent.length > 0);
  assert.strictEqual(firstItem.children[1].className, 'log-level info');
  assert.strictEqual(firstItem.children[1].textContent, 'INFO');
  assert.strictEqual(firstItem.children[2].children[0].textContent, 'hello');
  assert.strictEqual(firstItem.children[2].children[1].className, 'log-attrs');
  assert.strictEqual(firstItem.children[2].children[1].textContent, 'extra=1');
  const source = env.eventSources[0];
  source.open();
  assert.strictEqual(statusEl.textContent, 'Live updates connected.');
  assert.strictEqual(statusEl.className, 'status ok');
  source.emit('log', { time: '', level: 'WARN', msg: 'second' });
  assert.strictEqual(listEl.children.length, 1);
  const pending = env.timeouts.filter((record) => !record.cleared && !record.fired);
  assert.strictEqual(pending.length, 1);
  assert.ok(pending[0].delay > 4900 && pending[0].delay <= 5000);
  env.runTimeouts();
  assert.strictEqual(listEl.children.length, 2);
  assert.strictEqual(counterEl.textContent, '2 / 80 events');
  source.open();
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/logs').length, 2);
  for (let index = 0; index !== 85; index++) {
    source.emit('log', { time: '', level: 'INFO', msg: 'm' + index });
  }
  env.runTimeouts();
  assert.strictEqual(listEl.children.length, 80);
  assert.strictEqual(counterEl.textContent, '80 / 80 events');
  const lastItem = listEl.children[listEl.children.length - 1];
  assert.strictEqual(lastItem.children[2].children[0].textContent, 'm84');
  env.route('/api/v1/logs', { body: [{ time: '', level: 'INFO', msg: 'after pause' }] });
  refreshEl.value = '0';
  await refreshEl.dispatch('change');
  await flush();
  assert.strictEqual(listEl.children.length, 80);
  refreshEl.value = '5';
  await refreshEl.dispatch('change');
  await flush();
  assert.strictEqual(listEl.children.length, 1);
  assert.strictEqual(listEl.children[0].children[2].children[0].textContent, 'after pause');
}
async function testLogsPageErrors() {
  const emptyEnv = makeEnv();
  const emptyList = emptyEnv.add('logs', 'ul');
  const emptyCounter = emptyEnv.add('count', 'span');
  emptyEnv.add('refresh', 'select');
  emptyEnv.route('/api/v1/logs', { body: [] });
  loadPage(emptyEnv, 'logs.js', []);
  await flush();
  assert.strictEqual(emptyList.children[0].className, 'empty');
  assert.strictEqual(emptyList.children[0].textContent, 'No log events yet.');
  assert.strictEqual(emptyCounter.textContent, '0 / 80 events');
  const errEnv = makeEnv();
  errEnv.add('logs', 'ul');
  errEnv.add('count', 'span');
  errEnv.add('refresh', 'select');
  const errStatus = errEnv.add('status', 'span');
  errEnv.route('/api/v1/logs', { status: 503, text: 'down' });
  loadPage(errEnv, 'logs.js', []);
  await flush();
  assert.strictEqual(errStatus.textContent, 'Failed to load logs: HTTP 503');
  assert.strictEqual(errStatus.className, 'status error');
  const guardEnv = makeEnv();
  loadPage(guardEnv, 'logs.js', []);
  await flush();
  assert.strictEqual(guardEnv.fetchCalls.length, 0);
  assert.strictEqual(guardEnv.eventSources.length, 0);
}
async function testLogsPageUnsupported() {
  const env = makeEnv({ eventSource: false });
  const listEl = env.add('logs', 'ul');
  env.add('count', 'span');
  env.add('refresh', 'select');
  const statusEl = env.add('status', 'span');
  env.route('/api/v1/logs', { body: [{ time: '', level: 'INFO', msg: 'polled' }] });
  loadPage(env, 'logs.js', []);
  await flush();
  assert.strictEqual(statusEl.textContent, '');
  assert.strictEqual(statusEl.className, 'status');
  assert.strictEqual(env.eventSources.length, 0);
  assert.strictEqual(env.intervals.length, 1);
  assert.strictEqual(env.intervals[0].delay, 60000);
  assert.strictEqual(env.callsTo('/api/v1/logs').length, 1);
  env.runIntervals();
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/logs').length, 2);
  assert.strictEqual(listEl.children[0].children[2].children[0].textContent, 'polled');
}
function buildChatEnv() {
  const env = makeEnv();
  const doc = env.document;
  const els = {};
  els.sendForm = env.add('send-form', 'form');
  env.add('peer-form', 'form');
  els.peerAddress = env.add('peer-address', 'input');
  els.peerStatus = env.add('peer-status', 'span');
  env.add('contact-form', 'form');
  env.add('contact-pubkey', 'input');
  env.add('contact-pubkey-file', 'input');
  els.contactStatus = env.add('contact-status', 'span');
  els.status = env.add('status', 'span');
  els.messageInput = env.add('message', 'textarea');
  els.counter = env.add('counter', 'span');
  els.composeTarget = env.add('compose-target', 'p');
  els.chatTitle = env.add('chat-title', 'h2');
  env.add('chat-subtitle', 'p');
  els.refreshButton = env.add('refresh', 'button');
  els.sendButton = env.add('send-button', 'button');
  els.peerList = env.add('peer-list', 'div');
  els.peerCount = env.add('peer-count', 'span');
  els.messages = env.add('messages', 'ul');
  els.streamStatus = env.add('stream-status', 'span');
  const nodeName = env.add('node-name-value', 'span');
  nodeName.textContent = 'alice';
  els.nodeName = nodeName;
  els.renameForm = env.add('rename-form', 'form');
  els.renameInput = env.add('rename-input', 'input');
  els.renameStatus = env.add('rename-status', 'span');
  env.addClass('div', 'chat-feed');
  env.route('/api/v1/peers', { body: [
    { id: 'fp-bob', address: '127.0.0.1:3456', name: 'bob', mode: 'person', peer_count: 1, latency: '3 ms' },
    { id: 'fp-carol', address: '127.0.0.1:3457', name: 'carol', mode: 'person', peer_count: 0, latency: '' },
  ] });
  env.route('/api/v1/contacts', { body: [
    { id: 'fp-bob', name: 'bob', nickname: '', state: 'accepted' },
    { id: 'fp-carol', name: 'carol', nickname: '', state: 'incoming' },
  ] });
  env.route('/api/v1/messages?limit=200&offset=0', { body: [
    { id: 1, sender: 'alice', recipient: 'bob', message: 'yo bob', checksum: 'sum-out', status: 'delivered', received_at: '2026-01-02T03:04:06', sent_at: '2026-01-02T03:04:05', sender_id: 'fp-alice', recipient_id: 'fp-bob', seq: 1 },
    { id: 2, sender: 'bob', recipient: 'alice', message: 'hi alice', checksum: 'sum-in', status: 'pending', received_at: '2026-01-02T03:04:07', sent_at: '2026-01-02T03:04:06', sender_id: 'fp-bob', recipient_id: 'fp-alice', seq: 1 },
  ] });
  els.doc = doc;
  return { env, els };
}
function peerButton(els, fingerprint) {
  return els.peerList.children.find((child) => child.title === fingerprint) || null;
}
async function testChatPage() {
  const built = buildChatEnv();
  const env = built.env;
  const els = built.els;
  loadPage(env, 'chat.js', []);
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/messages?limit=200&offset=0').length, 1);
  assert.strictEqual(env.callsTo('/api/v1/peers').length, 1);
  assert.strictEqual(env.callsTo('/api/v1/contacts').length, 1);
  assert.strictEqual(els.peerCount.textContent, '2');
  assert.strictEqual(els.peerList.children.length, 3);
  assert.strictEqual(els.messages.children.length, 2);
  const outgoingItem = els.messages.children[0];
  assert.strictEqual(outgoingItem.className, 'msg outgoing');
  assert.strictEqual(outgoingItem.children[2].textContent, 'yo bob');
  const deliverySpan = outgoingItem.children[0].children[1].children[0];
  assert.strictEqual(deliverySpan.className, 'delivery delivered');
  const incomingItem = els.messages.children[1];
  assert.strictEqual(incomingItem.className, 'msg');
  assert.strictEqual(incomingItem.children[2].textContent, 'hi alice');
  assert.strictEqual(incomingItem.children[0].children[0].textContent, 'bob');
  const bobButton = peerButton(els, 'fp-bob');
  assert.ok(bobButton);
  await bobButton.click();
  assert.strictEqual(els.messageInput.focused, true);
  assert.strictEqual(els.composeTarget.textContent, 'Message to bob');
  assert.strictEqual(els.chatTitle.textContent, 'bob');
  assert.strictEqual(els.sendButton.disabled, true);
  els.messageInput.value = 'hello';
  await els.messageInput.dispatch('input');
  assert.strictEqual(els.counter.textContent, '107 / 1252 envelope bytes');
  assert.strictEqual(els.sendButton.disabled, false);
  env.route('/api/v1/message', { body: {} });
  await els.sendForm.dispatch('submit');
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/message').length, 1);
  const sendCall = env.callsTo('/api/v1/message')[0];
  assert.strictEqual(sendCall.options.method, 'POST');
  assert.deepStrictEqual(JSON.parse(sendCall.options.body), { address: '127.0.0.1:3456', message: 'hello' });
  assert.strictEqual(els.messageInput.value, '');
  assert.strictEqual(els.status.textContent, 'Message sent to bob.');
  assert.strictEqual(els.status.className, 'status ok');
  const hugeText = 'x'.repeat(1151);
  els.messageInput.value = hugeText;
  await els.messageInput.dispatch('input');
  assert.strictEqual(els.sendButton.disabled, true);
  await els.sendForm.dispatch('submit');
  assert.ok(els.status.textContent.includes('Envelope too large: 1253 bytes (max 1252).'));
  assert.strictEqual(els.status.className, 'status error');
  assert.strictEqual(env.callsTo('/api/v1/message').length, 1);
  els.messageInput.value = '';
  const source = env.eventSources[0];
  assert.ok(source);
  source.open();
  assert.strictEqual(els.streamStatus.className, 'status-dot ok');
  assert.strictEqual(els.streamStatus.title, 'Live updates connected.');
  assert.strictEqual(env.notificationRequests, 1);
  source.emit('message_failed', { checksum: 'sum-out' });
  assert.strictEqual(deliverySpan.className, 'delivery delivered');
  source.emit('message', { id: 3, sender: 'bob', recipient: 'alice', message: 'live one', checksum: 'sum-live', sender_id: 'fp-bob', recipient_id: 'fp-alice', seq: 2, received_at: '2026-01-02T03:05:00', sent_at: '2026-01-02T03:04:59' });
  assert.strictEqual(els.messages.children.length, 3);
  assert.strictEqual(els.messages.children[2].children[2].textContent, 'live one');
  assert.strictEqual(env.notifications.length, 0);
  env.notificationClass.permission = 'granted';
  env.document.hidden = true;
  source.emit('message', { id: 4, sender: 'bob', recipient: 'alice', message: 'hidden one', checksum: 'sum-hidden', sender_id: 'fp-bob', recipient_id: 'fp-alice', seq: 3, received_at: '2026-01-02T03:06:00', sent_at: '2026-01-02T03:05:59' });
  assert.strictEqual(env.notifications.length, 1);
  assert.strictEqual(env.notifications[0].title, 'bob');
  assert.strictEqual(env.notifications[0].body, 'hidden one');
  env.document.hidden = false;
  const carolButton = peerButton(els, 'fp-carol');
  assert.ok(carolButton);
  await carolButton.click();
  const actionsEl = els.doc.getElementById('contact-actions');
  assert.ok(actionsEl);
  assert.strictEqual(actionsEl.hidden, false);
  const actionTexts = actionsEl.children.map((child) => child.textContent);
  assert.ok(actionTexts.includes('Accept'));
  assert.ok(actionTexts.includes('Refuse'));
  env.route('/api/v1/contacts', { body: [
    { id: 'fp-bob', name: 'bob', nickname: '', state: 'accepted' },
    { id: 'fp-carol', name: 'carol', nickname: '', state: 'accepted' },
  ] });
  env.route('/api/v1/contact/fp-carol/accept', { body: {} });
  const acceptButton = actionsEl.children.find((child) => child.textContent === 'Accept');
  await acceptButton.click();
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/contact/fp-carol/accept').length, 1);
  assert.strictEqual(actionsEl.hidden, true);
  source.fail();
  assert.strictEqual(els.streamStatus.className, 'status-dot error');
  assert.strictEqual(els.streamStatus.title, 'Live updates unavailable; reconnecting…');
  assert.strictEqual(els.refreshButton.hidden, false);
  assert.ok(env.intervals.length >= 1);
  assert.ok(env.intervals.some((record) => record.delay === 60000));
}
async function testChatOfflineQueuedSend() {
  const built = buildChatEnv();
  const env = built.env;
  const els = built.els;
  env.route('/api/v1/peers', { body: [
    { id: 'fp-carol', address: '127.0.0.1:3457', name: 'carol', mode: 'person', peer_count: 0, latency: '' },
  ] });
  loadPage(env, 'chat.js', []);
  await flush();
  const bobButton = peerButton(els, 'fp-bob');
  assert.ok(bobButton);
  await bobButton.click();
  els.messageInput.value = 'hello offline';
  await els.messageInput.dispatch('input');
  assert.strictEqual(els.sendButton.disabled, false);
  env.route('/api/v1/message', { body: { status: 'queued' } });
  await els.sendForm.dispatch('submit');
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/message').length, 1);
  assert.deepStrictEqual(
    JSON.parse(env.callsTo('/api/v1/message')[0].options.body),
    { address: 'fp-bob', message: 'hello offline' });
  assert.strictEqual(els.status.textContent,
    'Message queued for bob — will be sent when they reconnect.');
  assert.strictEqual(els.messageInput.value, '');
}
async function testChatUsageReport() {
  const built = buildChatEnv();
  const env = built.env;
  const els = built.els;
  env.route('/api/v1/peers', { body: [
    { id: 'fp-carol', address: '127.0.0.1:3457', name: 'carol', mode: 'person', peer_count: 0, latency: '' },
  ] });
  env.route('/api/v1/contacts', { body: [
    { id: 'fp-bob', name: '', nickname: '', state: 'accepted' },
    { id: 'fp-carol', name: 'carol', nickname: '', state: 'incoming' },
  ] });
  env.route('/api/v1/messages?limit=200&offset=0', { body: [
    { id: 10, sender: 'bob', recipient: 'alice', message: 'bob early', checksum: 'sum-a', status: 'delivered', received_at: '2026-01-02T03:00:00', sent_at: '2026-01-02T02:59:00', sender_id: 'fp-bob', recipient_id: 'fp-alice', seq: 5 },
    { id: 11, sender: 'alice', recipient: 'bob', message: 'alice reply', checksum: 'sum-b', status: 'delivered', received_at: '2026-01-02T03:01:00', sent_at: '2026-01-02T03:00:30', sender_id: 'fp-alice', recipient_id: 'fp-bob', seq: 1 },
    { id: 12, sender: 'bob', recipient: 'alice', message: 'bob later', checksum: 'sum-c', status: 'delivered', received_at: '2026-01-02T03:02:00', sent_at: '2026-01-02T03:01:30', sender_id: 'fp-bob', recipient_id: 'fp-alice', seq: 6 },
    { id: 13, sender: 'alice', recipient: 'carol', message: 'alice carol', checksum: 'sum-d', status: 'delivered', received_at: '2026-01-02T03:03:00', sent_at: '2026-01-02T03:02:30', sender_id: 'fp-alice', recipient_id: 'fp-carol', seq: 2 },
  ] });
  loadPage(env, 'chat.js', []);
  await flush();
  const bodies = () => els.messages.children.map(
    (child) => child.children[2].textContent);
  assert.deepStrictEqual(bodies(),
    ['bob early', 'alice reply', 'bob later', 'alice carol'],
    'all-messages view sorted by received_at');
  const bobButton = peerButton(els, 'fp-bob');
  assert.ok(bobButton);
  await bobButton.click();
  assert.deepStrictEqual(bodies(),
    ['alice reply', 'bob early', 'bob later'],
    'absent peer history matched by fingerprint, seq order kept');
  els.messageInput.value = 'via enter';
  await els.messageInput.dispatch('input');
  env.route('/api/v1/message', { body: { status: 'queued' } });
  await els.messageInput.dispatch('keydown', { key: 'Enter' });
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/message').length, 1);
  assert.deepStrictEqual(
    JSON.parse(env.callsTo('/api/v1/message')[0].options.body),
    { address: 'fp-bob', message: 'via enter' });
  els.messageInput.value = 'draft';
  await els.messageInput.dispatch('input');
  await els.messageInput.dispatch('keydown', { key: 'Enter', shiftKey: true });
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/message').length, 1,
    'Shift+Enter keeps the newline, no send');
}
async function testChatRename() {
  const built = buildChatEnv();
  const env = built.env;
  const els = built.els;
  env.route('/api/v1/name', { body: { status: 'renamed', name: 'alice2' } });
  loadPage(env, 'chat.js', []);
  await flush();
  els.renameInput.value = 'alice2';
  await els.renameForm.dispatch('submit');
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/name').length, 1);
  assert.deepStrictEqual(
    JSON.parse(env.callsTo('/api/v1/name')[0].options.body),
    { name: 'alice2' });
  assert.strictEqual(els.nodeName.textContent, 'alice2');
}
async function testContactsRefusedSection() {
  const env = makeEnv();
  const listEl = env.add('contacts-list', 'div');
  env.add('status', 'span');
  env.route('/api/v1/contacts', { body: [
    { id: 'fp-bob', name: 'bob', state: 'accepted' },
    { id: 'fp-eve', name: 'eve', state: 'refused' },
  ] });
  loadPage(env, 'contacts.js', []);
  await flush();
  assert.strictEqual(listEl.children.length, 3);
  assert.strictEqual(listEl.children[1].textContent, 'Refused contacts');
  const eveEntry = listEl.children[2];
  assert.strictEqual(eveEntry.children[0].textContent, 'eve');
  const unrefuseButton = eveEntry.children.find(
    (child) => child.textContent === 'Cancel refusal');
  assert.ok(unrefuseButton);
  env.route('/api/v1/contact/fp-eve/unrefuse', { body: {} });
  await unrefuseButton.click();
  await flush();
  assert.strictEqual(env.callsTo('/api/v1/contact/fp-eve/unrefuse').length, 1);
}
async function testChatPageGuard() {
  const env = makeEnv();
  loadPage(env, 'chat.js', []);
  await flush();
  assert.strictEqual(env.fetchCalls.length, 0);
  assert.strictEqual(env.eventSources.length, 0);
}
(async function runAll() {
  await testChatHelpers();
  testLogsHelpers();
  testPeersHelpers();
  await testContactsHelpers();
  await testPeersPage();
  await testPeersPageErrors();
  await testContactsPage();
  await testContactsRefusedSection();
  await testLogsPage();
  await testLogsPageErrors();
  await testLogsPageUnsupported();
  await testChatPage();
  await testChatOfflineQueuedSend();
  await testChatUsageReport();
  await testChatRename();
  await testChatPageGuard();
  console.log('pages.test.js: all page suites (0a+0b+0c+0d) passed');
})();
