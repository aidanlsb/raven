---
type: doc
title: Harbor collections runbook
project: "[[project/harbor]]"
kind: runbook
---

# Harbor collections runbook

Settlement files land each weekday morning. Failed captures retry twice, then the account is marked past due.

New captures go to Adyen. Do not start a Stripe charge for a new invoice.

@todo Keep this runbook aligned with [[decision/harbor-processor-adyen]]
