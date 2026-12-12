// Peers page
function formatMode(mode) {
  if (!mode) return '-';
  if (mode === 'headless') return t('peers.mode_server', 'server');
  return t('peers.mode_person', 'person');
}

(function initPeers() {
  if (!document.getElementById('peers-table')) return;

  const statusElement = document.getElementById('status');

  function setStatus(text, className) {
    if (!statusElement) return;
    statusElement.textContent = text;
    statusElement.className = 'status ' + className;
  }

  function addRow(table, peer) {
    const row = table.insertRow();
    const values = [peer.address, peer.name, formatMode(peer.mode),
                    peer.peer_count ?? '-', peer.latency || '-'];
    for (const value of values) {
      const cell = row.insertCell();
      cell.textContent = value;
    }
  }

  function renderPeers(peers) {
    const table = document.querySelector('#peers-table tbody');
    table.replaceChildren();
    for (const peer of peers) {
      addRow(table, peer);
    }
  }

  function updatePeer(peerInfo) {
    const table = document.querySelector('#peers-table tbody');
    for (const row of table.rows) {
      if (row.cells[0].textContent === peerInfo.address) {
        row.cells[1].textContent = peerInfo.name;
        row.cells[2].textContent = formatMode(peerInfo.mode);
        row.cells[3].textContent = peerInfo.peer_count ?? '-';
        row.cells[4].textContent = peerInfo.latency || '-';
        return;
      }
    }
    addRow(table, peerInfo);
  }

  fetch('/api/v1/peers')
    .then(response => response.json())
    .then(peers => renderPeers(peers))
    .catch(err => {
      console.error('Failed to fetch peers:', err);
      setStatus(
        t('peers.load_failed', 'Failed to load peers: {error}', {
          error: err.message,
        }),
        'error'
      );
    });

  // Live updates: the server sends named SSE events, not default ones.

  function setStreamDot(connected) {
    const dot = document.getElementById('stream-dot');
    if (!dot) return;
    dot.className = 'status-dot ' + (connected ? 'ok' : 'error');
    const text = connected
      ? t('peers.live', 'Live updates connected.')
      : t('peers.stream_lost', 'Live updates unavailable; reconnecting…');
    dot.title = text;
    dot.setAttribute('aria-label', text);
  }

  connectEvents({
    onUnsupported: () => setStreamDot(false),
    onOpen: () => setStreamDot(true),
    onError: () => setStreamDot(false),
    handlers: {
      peers: (peers) => renderPeers(peers),
      peer: (peer) => updatePeer(peer),
    },
  });
})();
