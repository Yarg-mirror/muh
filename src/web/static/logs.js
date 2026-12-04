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

let loading = false;

async function load() {
  if (loading) return;
  loading = true;
  const status = document.getElementById('status');
  try {
    const res = await fetch('/api/v1/logs');
    if (!res.ok) throw new Error('HTTP ' + res.status);
    render(await res.json());
    status.textContent = '';
    status.className = 'status';
  } catch (err) {
    status.textContent = t('logs.load_failed', 'Failed to load logs: {error}', {
      error: err.message,
    });
    status.className = 'status error';
  } finally {
    loading = false;
  }
}

let timer = 0;

function schedule() {
  clearInterval(timer);
  const seconds = Number(document.getElementById('refresh').value);
  if (seconds > 0) {
    timer = setInterval(load, seconds * 1000);
  }
}

document.getElementById('refresh').addEventListener('change', function () {
  schedule();
  load();
});

load();
schedule();
