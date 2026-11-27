# Google Sheets Source Reader — Final F-05 Contract

**Status: DESIGN RESOLVED — IMPLEMENTATION VERIFICATION REQUIRED.** Google Sheets remains an approved source adapter. No live sheet, credential, scope, or runtime was accessed or changed.

## Existing integration boundary

Targeted Go inspection: `googleSheetsToken` in `backend/internal/api/google_sheets_client.go` loads the configured service-account JSON from private storage/configured path and mints a JWT with broad `https://www.googleapis.com/auth/spreadsheets` scope. Existing metadata helper reads spreadsheet metadata; `handlers_google_sheets.go` manages `sheets_destinations`/configs and writes export/synchronization values. It is not an import reader. Existing setting roles/export destination permissions do not authorize import or order creation. No user OAuth source flow is introduced.

## Reader isolation and least privilege

- Add an import-only client interface whose only operation is `CaptureSpreadsheet`; it has no write methods and targets fixed `https://sheets.googleapis.com`.
- Reuse credential file management only as a source of service-account identity/private key; mint a separate token with `spreadsheets.readonly`. Do not reuse/cache the broad token. Credential equality does not imply operation isolation; code-level client interface, fixed GET-only transport, separate token scope, and server-side endpoint/range allowlist prevent Import Engine from calling export writes.
- Never alter the existing export/sync client or scope. No fallback from read-only token to existing broad token. If the service account has write ACL on a sheet, OAuth read-only still limits this import token; a separate process/client using the broad credential remains outside this reader. Prefer a distinct service account/credential only if policy requires hard credential separation; this design does not assume it exists.
- Source selection uses the active namespace’s server-configured `google_source_grant`, which binds spreadsheet ID + four numeric worksheet IDs plus their current titles to semantic roles and the actor’s Agent/account scope. A saved export destination is not implicitly a source. Do not accept arbitrary URL/host/range or client-provided access token.
- Import permission remains canonical order-create permission; Google file ACL is a second independent gate. The 44 template fields and four approved worksheet contract remain unchanged.

## Why `spreadsheets.get` is selected

`spreadsheets.values.batchGet` supports multiple value ranges, but its response is values-oriented and does not return per-cell formula/type/format metadata needed to distinguish literal references, formula cells, native date serial formats and display values. `spreadsheets.get` with bounded `ranges` and a field mask can request workbook locale/timezone, sheet properties and `GridData` cell fields in the same response. This is still not a revision/atomic snapshot guarantee. The larger response makes strict row/cell/byte caps mandatory.

## Repeated bounded capture plan

Use a bounded `spreadsheets.get` GET for a set of four explicitly authorized worksheet ranges, with repeated `ranges` and a restrictive `fields` mask that explicitly includes selected grid fields (when a fields mask is present, it selects grid data and `includeGridData` is ignored). Request spreadsheet `properties(locale,timeZone,title,defaultFormat.numberFormat)`, each selected `sheetId/title/gridProperties`, and cell `userEnteredValue`, `effectiveValue`, `formattedValue`, `userEnteredFormat.numberFormat`, and `effectiveFormat.numberFormat`. Do not use write endpoints. Map the response into the same typed cell/source model used for XLSX. Require exactly the four approved semantic roles (guidance, order header, order lines, payment events) and expected header/range shape; response sheetId and title must match the configured grant. Titles are A1 request selectors and provenance only, never identity. If a title changed, reject until the grant is refreshed through authorized settings, incrementing namespace config version.

Cells preserve:
- formula vs literal (`userEnteredValue.formulaValue` vs number/string/bool), effective/raw value and formatted display;
- numeric values and date serials decoded without binary-float round trips (preserve JSON number tokens/decimal semantics);
- text identifiers exactly, including leading zeroes; transaction/invoice reference cells must be literal text, and numeric reference cells are rejected because prior leading zeroes cannot be recovered safely;
- number format, spreadsheet locale/timezone, sheet ID/title, row/column coordinates;
- empty cells/rows within requested bounds when represented by grid data; trailing omitted cells are normalized as empty only inside the declared bounded range, preserving formatted empty rows as coordinates when returned.

Reject formulas in transaction input cells; never evaluate formula results. A string that looks numeric remains text. Honor the approved date contract: date-only values remain calendar dates; datetime values are interpreted as Asia/Jakarta (WIB, +07:00). For Google workbooks with date/datetime input, require an approved Indonesian locale (`id_ID` or Google's current API locale code `in_ID`) and `Asia/Jakarta` spreadsheet time zone; otherwise fail closed for date-bearing inputs. These codes are accepted as equivalent Indonesian locale identifiers; `in_ID` was observed in the live Google Sheets API response for a spreadsheet whose UI locale is Indonesia. Parse native serials by cell type/number format, not machine locale. Locale-formatted ambiguous date text fails closed. Formula metadata is captured from the same response as values.

## Limits and failures

Make two complete GET observations with the same server-derived ranges and field mask; reject if structure, locale/timezone or semantic fingerprint differs. This is mutation detection only and cannot prove atomic cross-sheet state. Configure hard request range/row/cell and decoded response-byte caps before sending. If Google does not allow a query to meet the response cap, reject before preview. Bound context timeout. Retry only transient 429/5xx/network failures with capped `Retry-After`/backoff before confirmation; never retry permission errors or partial responses as success. Any absent range, omitted required metadata, parse error, formula, excess size, mismatched worksheet, inconsistent required shape or checksum failure discards the entire response. No partial import.

## Credentials and security

The service account key remains in existing private credential storage; never serialize it into source snapshots/events/logs. Access tokens remain memory-only, short-lived and redacted from errors. 401/403/access revocation stops capture; 404 is non-enumerating; 429/5xx is bounded retryable. The response, normalized snapshot and previews are scoped to the submitting actor/Agent, stored in the existing private/access-controlled storage boundary, and never made public. No new at-rest encryption property is assumed; implementation preflight must follow the repository/storage security configuration and avoid claiming encryption without evidence.

The `spreadsheets.readonly` OAuth scope is not itself a proof of user/file authorization, atomic reads, or isolation from another process using broader credentials. Those are separate controls and verification gates.

Official API behavior references: [spreadsheets.get](https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets/get), [cell data fields](https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets/cells), and [value rendering](https://developers.google.com/workspace/sheets/api/guides/values).
