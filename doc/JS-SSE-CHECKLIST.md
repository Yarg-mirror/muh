# JS/SSE manual checklist

Automated layer: `node src/web/stream_action.test.js` (or `make test-js`)
covers the pure `streamAction` decision table, malformed-frame skipping,
heartbeat staleness recreation, `CLOSED` reconnect timing, and the
unsupported-browser path, using stubbed DOM/EventSource/timers.

Run this checklist in a real browser after any change to
`src/web/static/uchat.js` stream lifecycle (`connectEvents`), and note
the browser + date when you do.

## Scenarios

| # | Scenario | Expected |
|---|---|---|
| 1 | Short tab switch (hide < 45s, back) | Stream still `OPEN`, no duplicate messages, status stays connected |
| 2 | Long hide (> 45s, heartbeats missed) | On return the frozen stream is recreated: status flips error→ok, peers/messages refresh |
| 3 | Tab discarded by Firefox, then restored | `pageshow` recreates the closed stream; lists reload |
| 4 | bfcache restore (back/forward) | `pageshow` resumes or recreates; no console errors |
| 5 | Server stopped mid-session, then restarted | Current page falls back to polling (chat/logs), status shows lost; on restart the stream reconnects |
| 6 | Open a 5th tab (server cap is 4 streams) | Clean `503` handling: status shows unavailable, polling fallback on chat/logs, no crash loop |
| 7 | Browser without `EventSource` (devtools override) | Unsupported message shown; chat/logs poll; peers page shows disconnected dot |
| 8 | Notification permission denied | No crash, no prompt loop; messages still arrive live |
| 9 | Notification permission granted, tab hidden, message arrives | One desktop notification; click focuses tab |
| 10 | Malformed SSE frame injected (devtools/`curl` proxy) | Frame skipped silently; subsequent valid frames still processed |

## Pages

Run at least scenarios 1–3 on each of chat, logs, and peers pages —
`connectEvents` is shared, but status widgets and fallbacks are per-page
(peers has no polling fallback by design).
