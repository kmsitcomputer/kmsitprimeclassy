# RECON-003 — Normal versus historical matrix

| Dimension | Canonical normal `diproses` | Current historical cohort | Finding |
|---|---|---|---|
| Order/item status | `diproses` | `diproses` | Match |
| Item active quantity | initialized to order quantity | 0 versus original 1,309 | Admission gap; tracking shows 0/N and operational handlers treat zero as no active item |
| Stock request | canonical pending demand | 1,018 pending lines; requested/remaining 1,309 | Match; no physical receipt |
| Historical inventory | ordinary reservations/movements | ODL-36 marker per item | Preserve; prevents second deduction |
| Shipment | pending until dispatch | 580 pending, courier assigned | No dispatch/delivery proof; preserve |
| Finance | order-level totals and payment ledger | invoice Rp75,680,000; paid Rp29,369,000; outstanding Rp46,611,000 | Preserve |

Line `subtotal_snapshot` equals rounded unit-price × original quantity on all 1,018 rows. Current order subtotal and total controls match their line/fee components. The remediation may change only the active item quantity; it must not write stock receipt or financial ledgers.
