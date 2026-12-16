// English lives in the HTML and in the t() fallbacks. Other languages only
// need an entry here; add one object per language code.
const I18N = {
  fr: {
    "common.logs": "Journaux",
    "common.contacts": "Contacts",
    "common.peers": "Pairs",
    "common.docs": "Documentation",
    "common.back_to_chat": "← Retour au chat",

    "chat.page_title": "uchat — discussion décentralisée",
    "chat.you_are": "Vous êtes",
    "chat.all_messages": "Tous les messages",
    "chat.all_peers": "tous les pairs · historique",
    "chat.select_peer": "Sélectionnez un pair pour écrire…",
    "chat.no_contacts": "Aucun contact pour le moment.",
    "chat.no_messages_peer": "Aucun message avec ce pair pour le moment.",
    "chat.message_to": "Message à {peer}",
    "chat.placeholder": "Écrivez quelque chose…",
    "chat.send": "Envoyer",
    "chat.peer_address": "Adresse du pair",
    "chat.add_peer": "Ajouter",
    "chat.node_name": "Nom du nœud",
    "chat.rename_node": "Renommer",
    "chat.renamed": "Renommé en {name}.",
    "chat.rename_failed": "Échec du renommage : {error}",
    "chat.peer_added": "Handshake envoyé à {peer}.",
    "chat.peer_add_failed": "Échec de l'ajout : {error}",
    "chat.contact_pubkey": "Clé publique du contact (base64)",
    "chat.add_contact": "Ajouter le contact",
    "chat.contact_added": "Contact ajouté : {id}.",
    "chat.contact_add_failed": "Échec de l'ajout du contact : {error}",
    "chat.contact_offer_received": "{name} veut vous ajouter comme contact.",
    "chat.accept_contact": "Accepter",
    "chat.refuse_contact": "Refuser",
    "chat.contact_candidate": "à proposer",
    "chat.contact_outgoing": "offre envoyée",
    "chat.contact_incoming": "demande reçue",
    "chat.contact_refused": "refusé",
    "chat.contact_candidate_hint": "Ce contact n'a pas encore reçu votre offre.",
    "chat.contact_outgoing_hint": "Offre envoyée, en attente de l'acceptation de {name}.",
    "chat.contact_action_failed": "Échec de l'action : {error}",
    "chat.upload_pubkey_file": "Importer un fichier .pub",
    "chat.no_messages": "Aucun message pour le moment.",
    "chat.envelope_bytes": "enveloppe : {bytes} / {max} octets",
    "chat.too_large": "Enveloppe trop volumineuse : {bytes} octets (max {max}).",
    "chat.sent_to": "Message envoyé à {peer}.",
    "chat.queued_to": "Message mis en file pour {peer} — envoyé à la reconnexion.",
    "chat.send_failed": "Échec de l'envoi : {error}",
    "chat.refresh": "Rafraîchir",
    "chat.live": "Mises à jour en direct connectées.",
    "chat.stream_lost": "Mises à jour en direct indisponibles ; reconnexion…",
    "chat.stream_unsupported": "Ce navigateur ne prend pas en charge les mises à jour en direct.",
    "chat.new_messages_count": "{count} nouveaux messages",
    "chat.delivered": "livré",
    "chat.retrying": "nouvel essai en cours",
    "chat.retry_failed": "retry abandonné",
    "chat.checksum": "somme de contrôle : {checksum}",
    "chat.sent_unknown": "envoyé : inconnu",
    "chat.received_at": "reçu : {time}",
    "contacts.page_title": "uchat — contacts",
    "contacts.tagline": "Contacts et demandes",
    "contacts.title": "Contacts",
    "contacts.demandes": "Demandes",
    "contacts.refused_title": "Contacts refusés",
    "contacts.unblock": "Débloquer",
    "contacts.set_nickname": "Enregistrer",
    "contacts.nickname_placeholder": "Surnom (vide = retirer)",
    "contacts.nickname_saved": "Surnom enregistré.",
    "contacts.nickname_failed": "Échec du surnom : {error}",
    "contacts.no_demandes": "Aucun message en quarantaine.",
    "contacts.empty": "Aucun contact pour le moment.",
    "contacts.load_failed": "Échec du chargement des demandes : {error}",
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
    "unlock.page_title": "uchat — déverrouillage",
    "unlock.tagline": "Déverrouillage de l'identité",
    "unlock.title": "Déverrouiller votre identité",
    "unlock.passphrase": "Passphrase",
    "unlock.no_passphrase": "Créer sans passphrase (opt-in explicite)",
    "unlock.submit": "Déverrouiller",
    "unlock.failed": "Échec du déverrouillage",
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

const TRANSLATED_ATTRIBUTES = [
  ['placeholder', 'data-i18n-placeholder'],
  ['title', 'data-i18n-title'],
  ['aria-label', 'data-i18n-aria-label'],
];

function translateTextElements() {
  for (const element of document.querySelectorAll('[data-i18n]')) {
    const value = dict[element.getAttribute('data-i18n')];
    if (value !== undefined) {
      element.textContent = value;
    }
  }
}

function translateAttributes() {
  for (const [attribute, dataAttribute] of TRANSLATED_ATTRIBUTES) {
    for (const element of document.querySelectorAll(`[${dataAttribute}]`)) {
      const value = dict[element.getAttribute(dataAttribute)];
      if (value !== undefined) {
        element.setAttribute(attribute, value);
      }
    }
  }
}

function applyTranslations() {
  translateTextElements();
  translateAttributes();
  document.documentElement.lang = activeLanguage;
}

applyTranslations();
