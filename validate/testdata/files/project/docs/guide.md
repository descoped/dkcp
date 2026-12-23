# Operations guide

Start the service with `parcel serve`. It listens on port 8443.

## Health

`GET /healthz` answers `200` when the database can be reached.

## Rotating the signing key

Follow the skill in `skills/rotate-key.md`. Do not rotate by hand.
