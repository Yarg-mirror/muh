// unlock.js: soumet la passphrase à /api/v1/unlock et redirige vers /.
(function () {
  "use strict";

  const form = document.getElementById("unlock-form");
  const passphrase = document.getElementById("passphrase");
  const noPassphrase = document.getElementById("no-passphrase");
  const help = document.getElementById("unlock-help");

  async function checkStatus() {
    try {
      const resp = await fetch("/api/v1/unlock");
      if (!resp.ok) {
        return;
      }
      const status = await resp.json();
      if (!status.locked) {
        window.location.href = "/";
      }
    } catch (_) {
      // ignore status errors
    }
  }

  async function submit(event) {
    event.preventDefault();
    help.textContent = "";
    const body = JSON.stringify({
      passphrase: passphrase.value,
      no_passphrase: noPassphrase.checked,
    });
    try {
      const resp = await fetch("/api/v1/unlock", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body,
      });
      if (resp.ok) {
        window.location.href = "/";
        return;
      }
      help.textContent = await resp.text();
    } catch (_) {
      help.textContent = "Erreur réseau";
    }
  }

  if (form) {
    form.addEventListener("submit", submit);
  }
  checkStatus();
})();
