# Design

## Decisions

### One helper reads the body

`readJsonObject<T>(req)` in `route-helpers.ts` returns the body. It throws an `ApiError` with status 400, code `bad_request` and the message `Invalid JSON body` when the body does not parse or is not an object. `withAuth` already turns an `ApiError` into its answer. A route without `withAuth` that reads a body itself keeps its own answer and uses the same check.

An array is not an object here. No route takes one.

Checking the fields stays where it is: some routes check them, and the services check all of them.

A route whose body is optional, such as a manual fire, keeps treating an empty body as no input.
