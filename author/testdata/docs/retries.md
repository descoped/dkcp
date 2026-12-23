# Retries and backoff

parcel-api calls the carrier services over HTTP. This page describes how a failed call is retried.

## What is retried

- A `429` answer is retried after the delay in its `Retry-After` header.
- A `502`, `503` or `504` answer is retried with exponential backoff: 0.5 s, 1 s, 2 s, 4 s, with jitter.
- A connection that fails before the request was sent is retried once.

A `4xx` answer other than `429` is never retried. A `POST` that creates a shipment is retried only when it carries
an `Idempotency-Key` header, because the carrier may already have created the shipment.

## Limits

A call is retried at most four times and for at most 30 seconds in total. After that the error is returned to the
caller as `carrier_unavailable`. The limits are set in `config/retry.yaml`.

## Circuit breaker

When more than half of the calls to one carrier fail within a minute, calls to that carrier fail at once for the
next 20 seconds. The breaker state is exported as the metric `carrier_breaker_open`.
