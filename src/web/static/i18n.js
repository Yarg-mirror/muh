// English lives in the HTML and in the t() fallbacks. Other languages only
// need an entry here; add one object per language code.
const I18N = {
  fr: {
    "common.logs": "Journaux",
    "common.peers": "Pairs",
    "common.docs": "Documentation",
    "common.back_to_chat": "← Retour au chat",

    "chat.page_title": "uchat — discussion décentralisée",
    "chat.tagline": "Discussion pair-à-pair décentralisée sur UDP",
    "chat.you_are": "Vous êtes",
    "chat.send_title": "Envoyer un message",
    "chat.peer": "Pair",
    "chat.choose_peer": "Choisir un pair…",
    "chat.message": "Message",
    "chat.placeholder": "Écrivez quelque chose…",
    "chat.send": "Envoyer",
    "chat.add_peer_title": "Ajouter un pair",
    "chat.peer_address": "Adresse du pair",
    "chat.add_peer": "Ajouter",
    "chat.peer_added": "Handshake envoyé à {peer}.",
    "chat.peer_add_failed": "Échec de l'ajout : {error}",
    "chat.recent": "Messages récents",
    "chat.no_messages": "Aucun message pour le moment.",
    "chat.no_peers": "Aucun pair connu pour le moment.",
    "chat.envelope_bytes": "enveloppe : {bytes} / {max} octets",
    "chat.too_large": "Enveloppe trop volumineuse : {bytes} octets (max {max}).",
    "chat.sent_to": "Message envoyé à {peer}.",
    "chat.send_failed": "Échec de l'envoi : {error}",
    "chat.load_failed": "Échec du chargement : {error}",
    "chat.refresh": "Rafraîchir",
    "chat.live": "Mises à jour en direct connectées.",
    "chat.stream_lost": "Mises à jour en direct indisponibles ; reconnexion…",
    "chat.stream_unsupported": "Ce navigateur ne prend pas en charge les mises à jour en direct.",
    "chat.delivered": "livré",
    "chat.pending_ack": "en attente de MSG_ACK",
    "chat.checksum": "somme de contrôle : {checksum}",
    "chat.sent_at": "envoyé : {time}",
    "chat.sent_unknown": "envoyé : inconnu",
    "chat.received_at": "reçu : {time}",
    "peers.page_title": "uchat — pairs",
    "peers.tagline": "Pairs connus",
    "peers.title": "Pairs",
    "peers.address": "Adresse",
    "peers.name": "Nom",
    "peers.type": "Type",
    "peers.count": "Pairs",
    "peers.latency": "Latence",
    "peers.mode_server": "serveur",
    "peers.mode_person": "personne",
    "peers.live": "Mises à jour en direct connectées.",
    "peers.stream_lost": "Mises à jour en direct indisponibles ; reconnexion…",
    "peers.load_failed": "Échec du chargement des pairs : {error}",

    "logs.page_title": "uchat — journaux",
    "logs.tagline": "Derniers événements journalisés",
    "logs.refresh": "Rafraîchir",
    "logs.interval_1": "1 seconde",
    "logs.interval_5": "5 secondes",
    "logs.interval_10": "10 secondes",
    "logs.interval_25": "25 secondes",
    "logs.interval_60": "60 secondes",
    "logs.paused": "En pause",
    "logs.count": "{count} / {max} événements",
    "logs.loading": "Chargement…",
    "logs.empty": "Aucun événement pour le moment.",
    "logs.load_failed": "Échec du chargement des journaux : {error}",
    "logs.live": "Mises à jour en direct connectées.",
    "logs.stream_lost": "Mises à jour en direct indisponibles ; reconnexion…",
    "logs.stream_unsupported": "Ce navigateur ne prend pas en charge les mises à jour en direct.",
  },
};

const browserLanguages =
  navigator.languages && navigator.languages.length
    ? navigator.languages
    : [navigator.language || 'en'];

const activeLanguage =
  browserLanguages
    .map((code) => code.toLowerCase().split('-')[0])
    .find((code) => code === 'en' || I18N[code]) || 'en';

const dict = I18N[activeLanguage] || {};

// t returns the active translation, then the English fallback. Values in
// vars replace {name} placeholders.
function t(key, fallback, vars) {
  let text = dict[key] || fallback || key;
  if (vars) {
    text = text.replace(/\{(\w+)\}/g, (match, name) =>
      Object.prototype.hasOwnProperty.call(vars, name)
        ? String(vars[name])
        : match
    );
  }
  return text;
}

function applyTranslations() {
  for (const element of document.querySelectorAll('[data-i18n]')) {
    const value = dict[element.getAttribute('data-i18n')];
    if (value !== undefined) {
      element.textContent = value;
    }
  }

  const attributes = [
    ['placeholder', 'data-i18n-placeholder'],
    ['title', 'data-i18n-title'],
    ['aria-label', 'data-i18n-aria-label'],
  ];
  for (const [attribute, dataAttribute] of attributes) {
    for (const element of document.querySelectorAll(`[${dataAttribute}]`)) {
      const value = dict[element.getAttribute(dataAttribute)];
      if (value !== undefined) {
        element.setAttribute(attribute, value);
      }
    }
  }

  document.documentElement.lang = activeLanguage;
}

applyTranslations();
