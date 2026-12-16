# REMED-006 — Worker Compatibility

The API and worker are built from the same Go Docker build stage and source tree. DEV worker was recreated with API and reported zero restarts at inspection. Scoped tests passed in the isolated test DB for `TestProcessDispatchesLaravelRegistrationMailable`, `TestProcessLogsLaravelFailedJobsAfterOneAttempt`, and `TestClaimNextReclaimsOnlyLaravelExpiredReservations`.

Limit: these checks do not replay every pending queue, scheduler, commission, inventory, or external integration path. Do not claim exhaustive worker compatibility.
