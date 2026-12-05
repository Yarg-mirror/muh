document.addEventListener('DOMContentLoaded', function() {
    // Initial fetch of peers
    fetch('/api/v1/peers')
        .then(response => response.json())
        .then(peers => renderPeers(peers))
        .catch(err => console.error('Failed to fetch peers:', err));

    // Live updates: the server sends named SSE events, not default ones.
    const source = new EventSource('/api/v1/events');
    source.addEventListener('peers', function(event) {
        renderPeers(JSON.parse(event.data));
    });
    source.addEventListener('peer', function(event) {
        updatePeer(JSON.parse(event.data));
    });
});

function formatMode(mode) {
    return mode === 'headless' ? 'server' : 'personne';
}

function addRow(table, peer) {
    const row = table.insertRow();
    const values = [peer.address, peer.name, formatMode(peer.mode),
                    peer.status, peer.latency || '-'];
    values.forEach((text, index) => {
        const cell = row.insertCell();
        cell.textContent = text;
        if (index === 3) {
            cell.className = 'peer-status ' + peer.status;
        }
    });
}

function renderPeers(peers) {
    const table = document.getElementById('peers-table').getElementsByTagName('tbody')[0];
    table.innerHTML = ''; // clear existing rows
    peers.forEach(peer => addRow(table, peer));
}

function updatePeer(peerInfo) {
    const table = document.getElementById('peers-table').getElementsByTagName('tbody')[0];
    const rows = table.getElementsByTagName('tr');
    for (const row of rows) {
        const addrCell = row.cells[0];
        if (addrCell && addrCell.textContent === peerInfo.address) {
            row.cells[1].textContent = peerInfo.name;
            row.cells[2].textContent = formatMode(peerInfo.mode);
            row.cells[3].textContent = peerInfo.status;
            row.cells[3].className = 'peer-status ' + peerInfo.status;
            row.cells[4].textContent = peerInfo.latency || '-';
            return;
        }
    }
    addRow(table, peerInfo);
}
