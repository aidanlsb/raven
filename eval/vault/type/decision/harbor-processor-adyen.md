---
type: decision
title: Move Harbor captures to Adyen
status: accepted
date: 2026-02-14
project: "[[project/harbor]]"
supersedes: "[[decision/harbor-processor-stripe]]"
decided_by: "[[person/samir-patel]]"
---

# Move Harbor captures to Adyen

Card capture and settlement move to Adyen. Stripe remains only for historical refunds. New invoices must not start a Stripe charge.
