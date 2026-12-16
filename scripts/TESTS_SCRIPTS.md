# Correspondance tests → scripts

Chaque ligne de `TESTS.md` est couverte par un script de `scripts/tests/`.
Le tableau ci-dessous associe les plages de tests (section) à un script.

| Tests | Section | Script |
|---|---|---|
| 1–14, 43–45, 151–155, 160, 166–169 | A/H (modes, config) | `scripts/tests/test_A_modes_config.py` |
| 15–29 | B (déverrouillage) | `scripts/tests/test_A_unlock_identity.py` |
| 28, 30, 253–255 | B-crypto (SQLite, clés, passphrase) | `scripts/tests/test_B_sqlite_crypto.py` |
| 31–42 | C (portail verrouillé) | `scripts/tests/test_C_locked_portal.py` |
| 46–57, 69–70 | D (mesh, découverte) | `scripts/tests/test_D_mesh_discovery.py` |
| 71–92 | E (bindings) | `scripts/tests/test_E_bindings.py` |
| E-same (identité partagée, mono-session) | E-same | `scripts/tests/test_E_same_identity.py` |
| 93–115 | F (contacts) | `scripts/tests/test_F_contacts.py` |
| 116–148 | G (messages) | `scripts/tests/test_G_messages.py` |
| 151–172 | H (matrice des modes) | `scripts/tests/test_H_modes_matrix.py` |
| 173–190 | I (config/validation) | `scripts/tests/test_I_config_validation.py` |
| 191–205 | J (HTTP/sécurité) | `scripts/tests/test_J_http_security.py` |
| 206–220 | K (SSE) | `scripts/tests/test_K_sse.py` |
| 221–240 | L (limites/concurrence) | `scripts/tests/test_L_limits_concurrency.py` |
| 241–255 | M (persistance) | `scripts/tests/test_M_persistence.py` |
| 256–262 | N (UPnP/LAN) | `scripts/tests/test_N_upnp_lan.py` |
| 263–275 | O (transverses/sécurité) | `scripts/tests/test_O_transverse_security.py` |

| P (protocole forgé : HELLO signé, TOFU, GOODBYE, ACK) | P | `scripts/tests/test_P_forged_protocol.py` |
| Q (rotation par USER_BINDING + vecteurs crypto) | Q | `scripts/tests/test_Q_rotation_crypto.py` |
| R (contacts — cas limites) | R | `scripts/tests/test_R_contacts_edge.py` |
| S (messages — machines d'état limbo/pagination/refus) | S | `scripts/tests/test_S_messages_states.py` |
| T (-identity-file end-to-end + modes croisés) | T | `scripts/tests/test_T_identity_file_modes.py` |
| U (web/API/SSE exhaustif) | U | `scripts/tests/test_U_web_api_exhaustive.py` |
| V (persistance et cycle de vie étendus) | V | `scripts/tests/test_V_lifecycle_extended.py` |
| W (robustesse / fuzz léger) | W | `scripts/tests/test_W_robustness_fuzz.py` |

## Design commun des scripts

- Tout script nettoie `/tmp/uchat`, crée `nodes + 3` dossiers
  `/tmp/uchat/node_NN`, y copie le binaire (`bin/uchat-linux-amd64` ou
  `$UCHAT_BIN`), exécute le scénario et affiche :
  `[OK] - <intitulé>` ou `[FAIL] - <intitulé>`.
- Parties communes dans `scripts/tests/sub/` :
  - `common.py` : `Node`, `TestCase`, `http()`, `wait_for()`, `setup_dirs()`,
    `udp_send()` ;
  - `contact.py` : `contact_state()`, `wait_incoming()`, `wait_accepted()`,
    `accept_pair()`, `refuse_contact()`, `unblock_contact()` ;
  - `message.py` : `send_and_wait()`, `wait_messages()`, `wait_status()` ;
  - `nodes.py` : fabriques `start_web_pair()`, `start_web_trio()`,
    `unlock_all()` ;
  - `envelope.py` : encodage d'enveloppes binaires pour paquets UDP forgés.
- Dépendances : Python 3 stdlib + `cryptography` (déjà dans le venv) pour
  `test_B_sqlite_crypto.py`.
- Lancer tous les scripts via le lanceur (source automatiquement `.venv`
  ou `$HOME/venv` s'il existe) :
  ```sh
  scripts/run_tests.sh                 # toute la série
  scripts/run_tests.sh test_F          # filtre sur le nom
  scripts/run_tests.sh -v test_G       # avec stderr détaillé
  ```
  Ou individuellement :
  ```sh
  for f in scripts/tests/test_*.py; do python3 "$f"; done
  ```
