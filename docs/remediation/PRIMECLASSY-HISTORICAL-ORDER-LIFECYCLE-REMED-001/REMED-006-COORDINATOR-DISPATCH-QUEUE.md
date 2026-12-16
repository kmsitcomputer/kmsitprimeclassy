# REMED-006 — Coordinator Dispatch queue

Coordinator `diproses` shipments now live in Dispatch. The Dispatch query includes assigned standard/pending shipments for `diproses` orders when requested by `koordinator-kurir`; other roles retain the unassigned-only queue. Dispatch shows the current courier and offers the existing audited reassignment action. The Koordinator's `Pengiriman Saya` view filters to `dikirim`, so its active list no longer duplicates the processing queue.

The Order Detail eligible-courier endpoint now treats a missing `orders.konsumen_id` as nullable historical data. Branch couriers remain available; customer/referral-only Sales-Kurir-Sub candidates are included only where a customer identity exists. No historical identity mapping or order data was changed.
