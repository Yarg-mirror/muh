// unlock.js: formulaire de déverrouillage/création d'identité.
(function () {
  "use strict";

  const form = document.getElementById("unlock-form");
  const passphrase = document.getElementById("passphrase");
  const noPassphrase = document.getElementById("no-passphrase");
  const help = document.getElementById("unlock-help");
  const title = document.getElementById("unlock-title");
  const passphraseLabel = document.getElementById("unlock-passphrase-label");
  const submitButton = document.getElementById("unlock-submit");

  function applyLabels() {
    if (title) {
      title.textContent = t("chat.unlock_title", "Déverrouiller votre identité");
    }
    if (passphraseLabel) {
      passphraseLabel.textContent = t("chat.unlock_passphrase", "Passphrase");
    }
    if (submitButton) {
      submitButton.textContent = t("chat.unlock_button", "Déverrouiller");
    }
    if (noPassphrase) {
      noPassphrase.textContent = t("chat.unlock_no_passphrase", "Continuer sans mot de passe");
    }
  }

  async function refreshStatus() {
    try {
      const resp = await fetch("/api/v1/unlock");
      if (!resp.ok) {
        return;
      }
      const status = await resp.json();
      if (!status.has_identity) {
        if (title) title.textContent = t("chat.unlock_create_title", "Créer votre identité");
        if (noPassphrase) noPassphrase.hidden = false;
        if (passphrase) passphrase.required = true;
      }
    } catch (_) {
      // ignore status errors
    }
  }

  async function postUnlock(body) {
    help.textContent = "";
    try {
      const resp = await fetch("/api/v1/unlock", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (resp.ok) {
        window.location.reload();
        return;
      }
      help.textContent = t("chat.unlock_failed", "Échec du déverrouillage");
    } catch (_) {
      help.textContent = t("chat.unlock_failed", "Échec du déverrouillage");
    }
  }

  if (form) {
    form.addEventListener("submit", function (event) {
      event.preventDefault();
      postUnlock({ passphrase: passphrase ? passphrase.value : "" });
    });
  }
  if (noPassphrase) {
    noPassphrase.addEventListener("click", function () {
      postUnlock({ no_passphrase: true });
    });
  }
  applyLabels();
  refreshStatus();
})();
