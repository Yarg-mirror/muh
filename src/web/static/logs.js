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

(function initLogs() {
  if (!document.getElementById('logs')) return;

  function render(entries) {
    const list = document.getElementById('logs');
    const counter = document.getElementById('count');
    const stickToBottom =
      list.scrollTop + list.clientHeight >= list.scrollHeight - 1;
    const scrollTop = list.scrollTop;
    counter.textContent = t('logs.count', '{count} / {max} events', {
      count: entries.length,
      max: MAX_EVENTS,
    });
    list.textContent = '';

    if (!entries.length) {
      const item = document.createElement('li');
      item.className = 'empty';
      item.textContent = t('logs.empty', 'No log events yet.');
      list.appendChild(item);
      return;
    }

    for (const entry of entries.slice(-MAX_EVENTS)) {
      const item = document.createElement('li');
      item.className = 'log-entry';

      const time = document.createElement('time');
      time.className = 'log-time';
      time.textContent = formatTime(entry.time || '');
      if (entry.time) time.dateTime = entry.time;

      const level = document.createElement('span');
      level.className = 'log-level ' + String(entry.level || '').toLowerCase();
      level.textContent = entry.level || '';

      const main = document.createElement('div');
      main.className = 'log-main';

      const messageText = document.createElement('span');
      messageText.className = 'log-msg';
      messageText.textContent = entry.msg || '';
      main.appendChild(messageText);

      const attrs = Object.entries(entry)
        .filter(([key]) => key !== 'time' && key !== 'level' && key !== 'msg')
        .map(([key, value]) => key + '=' + formatAttr(value));
      if (attrs.length) {
        const code = document.createElement('code');
        code.className = 'log-attrs';
        code.textContent = attrs.join(' ');
        main.appendChild(code);
      }

      item.append(time, level, main);
      list.appendChild(item);
    }

    list.scrollTop = stickToBottom ? list.scrollHeight : scrollTop;
  }

  let entries = [];
  let paused = false;
  let renderTimer = 0;
  let lastRender = 0;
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
    const wait = Math.max(COALESCE_MS, cadence - (Date.now() - lastRender));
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

  function setStatus(text, className) {
    const statusElement = document.getElementById('status');
    if (!statusElement) return;
    statusElement.textContent = text;
    statusElement.className = 'status ' + className;
  }

  async function load() {
    try {
      const response = await fetch('/api/v1/logs');
      if (!response.ok) throw new Error('HTTP ' + response.status);
      entries = (await response.json()).slice(-MAX_EVENTS);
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
      fallbackTimer = setInterval(load, FALLBACK_REFRESH_MS);
    }
  }

  function stopFallback() {
    if (fallbackTimer) {
      clearInterval(fallbackTimer);
      fallbackTimer = 0;
    }
  }

  connectEvents({
    onUnsupported: function () {
      setStatus(
        t('logs.stream_unsupported', 'Live updates are not supported by this browser.'),
        'error'
      );
      startFallback();
    },
    onOpen: function () {
      stopFallback();
      setStatus(t('logs.live', 'Live updates connected.'), 'ok');
      if (openedOnce) {
        load();
      }
      openedOnce = true;
    },
    onError: function () {
      setStatus(t('logs.stream_lost', 'Live updates unavailable; reconnecting…'), 'error');
      startFallback();
    },
    handlers: {
      log: function (entry) {
        addEntry(entry);
      },
    },
  });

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
})();
