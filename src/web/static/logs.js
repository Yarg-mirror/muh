// Logs page
function formatTime(value) {
  const date = new Date(value);
  return isNaN(date)
    ? value
    : date.toLocaleString(document.documentElement.lang || undefined);
}

function formatAttr(value) {
  return typeof value === 'string' ? value : JSON.stringify(value);
}

function selectedSeconds() {
  const select = document.getElementById('refresh');
  return select ? Number(select.value) : 5;
}

function setStatus(text, className) {
  const statusElement = document.getElementById('status');
  if (!statusElement) return;
  statusElement.textContent = text;
  statusElement.className = 'status ' + className;
}

function createLogsState() {
  return {
    entries: [],
    paused: false,
    renderTimer: 0,
    lastRender: 0,
    fallbackTimer: 0,
    openedOnce: false,
  };
}

function appendEmptyLog(list) {
  const item = document.createElement('li');
  item.className = 'empty';
  item.textContent = t('logs.empty', 'No log events yet.');
  list.appendChild(item);
}

function createLogTime(entry) {
  const time = document.createElement('time');
  time.className = 'log-time';
  time.textContent = formatTime(entry.time || '');
  if (entry.time) time.dateTime = entry.time;
  return time;
}

function createLogLevel(entry) {
  const level = document.createElement('span');
  level.className = 'log-level ' + String(entry.level || '').toLowerCase();
  level.textContent = entry.level || '';
  return level;
}

function appendLogMessage(main, entry) {
  const messageText = document.createElement('span');
  messageText.className = 'log-msg';
  messageText.textContent = entry.msg || '';
  main.appendChild(messageText);
}

function appendLogAttrs(main, entry) {
  const attrs = Object.entries(entry)
    .filter(([key]) => key !== 'time' && key !== 'level' && key !== 'msg')
    .map(([key, value]) => key + '=' + formatAttr(value));
  if (attrs.length) {
    const code = document.createElement('code');
    code.className = 'log-attrs';
    code.textContent = attrs.join(' ');
    main.appendChild(code);
  }
}

function createLogItem(entry) {
  const item = document.createElement('li');
  item.className = 'log-entry';
  const main = document.createElement('div');
  main.className = 'log-main';
  item.append(createLogTime(entry), createLogLevel(entry), main);
  appendLogMessage(main, entry);
  appendLogAttrs(main, entry);
  return item;
}

function renderLogs(state) {
  const list = document.getElementById('logs');
  const counter = document.getElementById('count');
  const stickToBottom =
    list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
  const scrollTop = list.scrollTop;
  counter.textContent = t('logs.count', '{count} / {max} events', {
    count: state.entries.length,
    max: MAX_EVENTS,
  });
  list.textContent = '';
  if (!state.entries.length) {
    appendEmptyLog(list);
    return;
  }
  for (const entry of state.entries.slice(-MAX_EVENTS)) {
    list.appendChild(createLogItem(entry));
  }
  list.scrollTop = stickToBottom ? list.scrollHeight : scrollTop;
}

// scheduleRender coalesces bursty log events and respects the visual cadence.
function scheduleRender(state) {
  if (state.paused || state.renderTimer) return;
  const cadence = selectedSeconds() * 1000;
  const wait = Math.max(COALESCE_MS, cadence - (Date.now() - state.lastRender));
  state.renderTimer = setTimeout(function () {
    state.renderTimer = 0;
    state.lastRender = Date.now();
    renderLogs(state);
  }, wait);
}

function addLogEntry(state, entry) {
  state.entries.push(entry);
  if (state.entries.length > MAX_EVENTS) {
    state.entries = state.entries.slice(-MAX_EVENTS);
  }
  scheduleRender(state);
}

async function loadLogs(state) {
  try {
    const response = await fetch('/api/v1/logs');
    if (!response.ok) throw new Error('HTTP ' + response.status);
    state.entries = (await response.json()).slice(-MAX_EVENTS);
    setStatus('', '');
    if (!state.paused) {
      state.lastRender = Date.now();
      renderLogs(state);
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

function startFallback(state) {
  if (!state.fallbackTimer) {
    state.fallbackTimer = setInterval(function () {
      loadLogs(state);
    }, FALLBACK_REFRESH_MS);
  }
}

function stopFallback(state) {
  if (state.fallbackTimer) {
    clearInterval(state.fallbackTimer);
    state.fallbackTimer = 0;
  }
}

function bindRefreshChange(state) {
  document.getElementById('refresh').addEventListener('change', function () {
    state.paused = selectedSeconds() === 0;
    if (state.renderTimer) {
      clearTimeout(state.renderTimer);
      state.renderTimer = 0;
    }
    if (!state.paused) {
      state.lastRender = Date.now();
      renderLogs(state);
    }
    loadLogs(state);
  });
}

function onLogsUnsupported(state) {
  setStatus(
    t('logs.stream_unsupported', 'Live updates are not supported by this browser.'),
    'error'
  );
  startFallback(state);
}

function onLogsOpen(state) {
  stopFallback(state);
  setStatus(t('logs.live', 'Live updates connected.'), 'ok');
  if (state.openedOnce) {
    loadLogs(state);
  }
  state.openedOnce = true;
}

function onLogsError(state) {
  setStatus(t('logs.stream_lost', 'Live updates unavailable; reconnecting…'), 'error');
  startFallback(state);
}

function connectLogsEvents(state) {
  connectEvents({
    onUnsupported: function () {
      onLogsUnsupported(state);
    },
    onOpen: function () {
      onLogsOpen(state);
    },
    onError: function () {
      onLogsError(state);
    },
    handlers: {
      log: function (entry) {
        addLogEntry(state, entry);
      },
    },
  });
}

(function initLogs() {
  if (!document.getElementById('logs')) return;
  const state = createLogsState();
  bindRefreshChange(state);
  connectLogsEvents(state);
  loadLogs(state);
})();
