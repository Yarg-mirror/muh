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
