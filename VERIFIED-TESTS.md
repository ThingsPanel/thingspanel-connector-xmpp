# Verification 2026-12-27 UTC

Go 1.25.5 Linux amd64, SDK 1.1.0. 3 tests: authorized chat sender and payload mapping, SDK health/forms, managed reconciliation — PASS. Build (-buildvcs=false) — PASS. Native binary running /health and /api/v1/form/config PASS. Only synthetic XMPP Chat fixtures, no external XMPP TLS session/real account or device and no real ThingsPanel deployment.

```text
=== RUN   TestXMPPAuthorizedBareJID
--- PASS: TestXMPPAuthorizedBareJID (0.18s)
=== RUN   TestSDKHealthAndForm
--- PASS: TestSDKHealthAndForm (0.05s)
=== RUN   TestBindingLifecycle
--- PASS: TestBindingLifecycle (0.01s)
PASS
ok  	github.com/ThingsPanel/thingspanel-connector-kit/connectors/xmpp	0.460s
BUILD-PASS
```
