// Behavioural tests for the SSE lifecycle in uchat.js (streamAction,
// parseStreamEvent, connectEvents). Run with Node or Bun (not shipped to
// browsers, no runtime dependency):
//
//   node src/web/stream_action.test.js
//
// uchat.js holds only the shared helpers (page IIFEs live in chat.js,
// logs.js, peers.js); it is evaluated from the shared constants on,
// with DOM/EventSource/timer stubs. Its raw form has no {{...}}
// placeholders (only chat.js does, injected by the Go server).
'use strict';

const fs = require('fs');
const path = require('path');
const assert = require('assert');

const source = fs.readFileSync(path.join(__dirname, 'static', 'uchat.js'), 'utf8');
const start = source.indexOf('const PAGE_SIZE');
assert.ok(start >= 0, 'could not slice stream helpers from uchat.js');
const slice = source.slice(start);

// --- stubs ---------------------------------------------------------------

let fakeNow = 1_700_000_000_000;
const realDateNow = Date.now;
Date.now = () => fakeNow;

const instances = [];
class FakeEventSource {
  constructor(url) {
    this.url = url;
    this.readyState = 0; // CONNECTING
    this.listeners = {};
    this.closed = false;
    instances.push(this);
  }
  addEventListener(name, fn) {
    (this.listeners[name] = this.listeners[name] || []).push(fn);
  }
  emit(name, data) {
    for (const fn of this.listeners[name] || []) fn({ data });
  }
  close() {
    this.closed = true;
    this.readyState = 2;
  }
}
FakeEventSource.CONNECTING = 0;
FakeEventSource.OPEN = 1;
FakeEventSource.CLOSED = 2;

const docListeners = {};
const fakeDocument = {
  hidden: false,
  addEventListener: (name, fn) => { docListeners[name] = fn; },
  getElementById: () => null,
};
const winListeners = {};
const fakeWindow = { addEventListener: (name, fn) => { winListeners[name] = fn; } };

const timers = [];
const fakeSetTimeout = (cb, delay) => { timers.push({ cb, delay }); return timers.length; };
const fakeClearTimeout = () => {};

const factory = new Function(
  'document', 'window', 'EventSource', 'setTimeout', 'clearTimeout',
  slice + '\nreturn { streamAction, parseStreamEvent, connectEvents, missedIncomingMessages, messageKey, compareMessages, sortChatMessages, sortMessagesByReceipt, messageMatchesPeer, deliveryState, contactViews, displayContactName, STALE_HEARTBEAT_MS, STREAM_OPEN, STREAM_CLOSED };'
);
const { streamAction, parseStreamEvent, connectEvents, missedIncomingMessages, messageKey, compareMessages, sortChatMessages, sortMessagesByReceipt, messageMatchesPeer, deliveryState, contactViews, displayContactName } =
  factory(fakeDocument, fakeWindow, FakeEventSource, fakeSetTimeout, fakeClearTimeout);

// --- streamAction decision table ------------------------------------------

assert.strictEqual(streamAction(2, fakeNow, fakeNow), 'recreate', 'CLOSED recreates');
assert.strictEqual(streamAction(0, 0, fakeNow), 'wait', 'CONNECTING waits (native retry)');
assert.strictEqual(streamAction(1, 0, fakeNow), 'wait', 'OPEN without heartbeat yet waits');
assert.strictEqual(streamAction(1, fakeNow - 1000, fakeNow), 'wait', 'OPEN fresh waits');
assert.strictEqual(streamAction(1, fakeNow - 46000, fakeNow), 'recreate', 'OPEN stale heartbeats recreate');
assert.strictEqual(streamAction(0, fakeNow - 46000, fakeNow), 'wait', 'CONNECTING never recreates');

// --- parseStreamEvent ------------------------------------------------------

assert.deepStrictEqual(parseStreamEvent({ data: '{"x":1}' }), { x: 1 });
assert.strictEqual(parseStreamEvent({ data: 'not json' }), null);
assert.strictEqual(parseStreamEvent({ data: '' }), null);

// --- connectEvents lifecycle ------------------------------------------------

const received = [];
let openCalls = 0;
let errorCalls = 0;
const stream = connectEvents({
  onOpen: () => { openCalls++; },
  onError: () => { errorCalls++; },
  handlers: { message: (data) => received.push(data) },
});

assert.strictEqual(instances.length, 1, 'one stream created');
assert.strictEqual(stream.isOpen(), false, 'CONNECTING is not open');
instances[0].readyState = 1;
instances[0].onopen();
assert.strictEqual(openCalls, 1);
assert.strictEqual(stream.isOpen(), true, 'OPEN isOpen');

instances[0].emit('message', '{"n":1}');
instances[0].emit('message', 'garbage');
instances[0].emit('message', '{"n":2}');
assert.deepStrictEqual(received, [{ n: 1 }, { n: 2 }], 'malformed frames skipped, valid in order');

// Fresh heartbeat + visibilitychange: no recreation.
instances[0].emit('heartbeat');
fakeNow += 1000;
docListeners['visibilitychange']();
assert.strictEqual(instances.length, 1, 'fresh stream survives visibility return');

// Stale heartbeat + visibilitychange: recreated, old closed.
fakeNow += 46000;
docListeners['visibilitychange']();
assert.strictEqual(instances.length, 2, 'stale stream recreated on visibility return');
assert.strictEqual(instances[0].closed, true, 'stale stream closed');

// CONNECTING left alone by pageshow.
winListeners['pageshow']();
assert.strictEqual(instances.length, 2, 'CONNECTING left alone on pageshow');

// CLOSED on error schedules one reconnect after the retry delay.
instances[1].onerror(); // readyState CONNECTING: no reconnect scheduled
assert.strictEqual(timers.length, 0, 'no reconnect while CONNECTING');
instances[1].readyState = 2;
instances[1].onerror();
assert.strictEqual(errorCalls, 2);
assert.strictEqual(timers.length, 1, 'reconnect scheduled');
assert.strictEqual(timers[0].delay, 3000, 'reconnect delay is RECONNECT_MS');
timers[0].cb();
assert.strictEqual(instances.length, 3, 'reconnect timer recreates stream');

// Unsupported browser: onUnsupported called, no throw, isOpen false.
let unsupportedCalls = 0;
const noES = new Function(
  'document', 'window', 'EventSource', 'setTimeout', 'clearTimeout',
  slice + '\nreturn { connectEvents };'
)({ addEventListener: () => {} }, { addEventListener: () => {} }, undefined, fakeSetTimeout, fakeClearTimeout);
const deadStream = noES.connectEvents({ onUnsupported: () => { unsupportedCalls++; }, handlers: {} });
assert.strictEqual(unsupportedCalls, 1, 'onUnsupported called without EventSource');
assert.strictEqual(deadStream.isOpen(), false);

Date.now = realDateNow;
console.log('stream_action.test.js: all assertions passed');

// --- missedIncomingMessages -------------------------------------------------

assert.strictEqual(messageKey({ checksum: 'abc', id: 3 }), 'abc', 'checksum wins as key');
assert.strictEqual(messageKey({ id: 3 }), 'id:3', 'id fallback key');
const loaded = [
  { checksum: 'seen', sender: 'bob', message: 'old' },
  { checksum: 'new1', sender: 'bob', message: 'missed one' },
  { checksum: 'own', sender: 'me', message: 'mine' },
  { checksum: 'new2', sender: 'carol', message: 'missed two' },
];
const missed = missedIncomingMessages(loaded, new Set(['seen']), 'me');
assert.deepStrictEqual(missed.map(m => m.checksum), ['new1', 'new2'],
  'only unknown incoming messages, order preserved');
assert.deepStrictEqual(missedIncomingMessages(loaded, new Set(['seen', 'new1', 'new2', 'own']), 'me'), [],
  'nothing missed when all known');

// --- hoisted pure chat helpers ----------------------------------------------

assert.strictEqual(deliveryState({ status: 'delivered' }), 'delivered');
assert.strictEqual(deliveryState({ status: 'failed' }), 'failed');
assert.strictEqual(deliveryState({ status: 'pending' }), 'retrying');
assert.strictEqual(deliveryState({ status: 'quarantined' }), 'retrying');
assert.strictEqual(deliveryState({}), 'retrying');

assert.ok(compareMessages({ received_at: '2026-01-01', id: 2 }, { received_at: '2026-01-02', id: 1 }) < 0, 'earlier received_at first');
assert.ok(compareMessages({ received_at: '2026-01-01', id: 3 }, { received_at: '2026-01-01', id: 1 }) > 0, 'same time falls back to id');
assert.strictEqual(compareMessages({ received_at: 'x', id: 1 }, { received_at: 'x', id: 1 }), 0);

function chatMsg(id, receivedAt, senderID, seq) {
  return { id, received_at: receivedAt, sender_id: senderID, seq };
}
const shuffled = [
  chatMsg(3, '2026-01-03', 'bbb', 1),
  chatMsg(1, '2026-01-02', 'aaa', 2),
  chatMsg(2, '2026-01-01', 'aaa', 1),
  chatMsg(4, '2026-01-04', 'aaa', 3),
];
const sorted = sortChatMessages(shuffled);
assert.deepStrictEqual(sorted.map(m => m.id), [2, 1, 4, 3],
  'chat order: sender_id groups, seq order inside each sender');
assert.deepStrictEqual(shuffled.map(m => m.id), [3, 1, 2, 4],
  'sortChatMessages does not mutate its input');
assert.deepStrictEqual(sortMessagesByReceipt(shuffled).map(m => m.id), [2, 1, 3, 4],
  'all-messages order: received_at interleaves senders');

const afterReset = sortChatMessages([
  chatMsg(1, '2026-01-01', 'aaa', 1),
  chatMsg(2, '2026-01-02', 'aaa', 2),
  chatMsg(3, '2026-01-03', 'aaa', 1),
  chatMsg(4, '2026-01-04', 'aaa', 2),
]);
assert.deepStrictEqual(afterReset.map(m => m.id), [1, 3, 2, 4],
  'plain seq order inside a sender, arrival breaks ties (no epoch)');

const legacy = sortChatMessages([
  chatMsg(2, '2026-01-02', '', 0),
  chatMsg(1, '2026-01-01', '', 0),
]);
assert.deepStrictEqual(legacy.map(m => m.id), [1, 2],
  'seq-less legacy rows keep received_at order');

const bob = { name: 'bob', address: '1.2.3.4:5' };
assert.strictEqual(messageMatchesPeer({ sender: 'anyone' }, null), true, 'null peer matches all');
assert.strictEqual(messageMatchesPeer({ sender: 'bob' }, bob), true, 'sender name matches');
assert.strictEqual(messageMatchesPeer({ recipient: '1.2.3.4:5' }, bob), true, 'recipient address matches');
assert.strictEqual(messageMatchesPeer({ sender: 'carol', recipient: 'dave' }, bob), false, 'unrelated message filtered out');
const bobByID = { id: 'fp-bob', name: '', address: '' };
assert.strictEqual(messageMatchesPeer({ sender: 'robert', sender_id: 'fp-bob' }, bobByID), true, 'absent peer matches by sender fingerprint');
assert.strictEqual(messageMatchesPeer({ recipient: 'robert', recipient_id: 'fp-bob' }, bobByID), true, 'absent peer matches by recipient fingerprint');
assert.strictEqual(messageMatchesPeer({ sender: 'carol', sender_id: 'fp-carol' }, bobByID), false, 'other fingerprint filtered out');

// --- contactViews -----------------------------------------------------------

const views = contactViews(
  [
    { id: 'bb', name: 'bob', nickname: '', pubkey: 'p2', lastseen: '' },
    { id: 'aa', name: 'alice', nickname: 'ally', pubkey: 'p1', lastseen: '' },
    { id: 'cc', name: '', nickname: '', pubkey: 'p3', lastseen: '' },
  ],
  [{ id: 'bb', name: 'bob', address: '127.0.0.1:35022', latency: '2 ms' }]
);
assert.strictEqual(views.length, 3, 'one view per contact');
assert.strictEqual(views[0].id, 'aa', 'sorted by display name: ally first');
assert.strictEqual(displayContactName(views[0]), 'ally', 'nickname wins over name');
assert.strictEqual(views[0].present, false, 'no connected peer means absent');
assert.strictEqual(views[1].id, 'bb');
assert.strictEqual(displayContactName(views[1]), 'bob', 'name when no nickname');
assert.strictEqual(views[1].present, true, 'connected peer marks presence');
assert.strictEqual(views[1].address, '127.0.0.1:35022', 'presence carries peer address');
assert.strictEqual(views[1].latency, '2 ms', 'presence carries peer latency');
assert.strictEqual(displayContactName(views[2]), 'cc', 'fingerprint fallback without names');
assert.deepStrictEqual(contactViews(null, null), [], 'null inputs give no views');
