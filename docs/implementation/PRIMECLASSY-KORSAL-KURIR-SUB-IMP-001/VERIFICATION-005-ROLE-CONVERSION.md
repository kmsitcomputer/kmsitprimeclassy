# VERIFICATION-005 — Role Conversion

Result: backend persistence scenario PASS; full conversion acceptance PARTIAL.

Real database test ran inside the existing API container against `primeclassy_testing`. It verified Agen and Korsal fixture creation, conversion, preserved target ID and parent/Agent scope, exactly one active owned Sub location, exactly one internal courier, zero Sub stock rows, and one actor/subject audit event. Cleanup removed synthetic rows. No production account was converted.

Not covered by this test: populated CRM/history/commission/reservation/shipment fixtures, request replay, failure injection rollback, session refresh, or authenticated browser result.
