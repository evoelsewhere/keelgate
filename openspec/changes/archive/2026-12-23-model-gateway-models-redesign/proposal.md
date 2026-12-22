## Why

People open Models to find a model they may call, compare prices and copy its id. Admins open Catalog to route a public name to provider models and set prices. Seen on 2026-12-22:

- Models prices read `$0.2500/1M` over `out: $2.0000/1M`: four decimals, a repeated unit and a different format per line. They cannot be compared down the column.
- The vendor stands in capitals over the id, and availability is lower case text on every row although 20 of 22 are available.
- Copying the id takes three steps: the "..." button opens a dialog, and the dialog says "Click any identity row to copy".
- Catalog shows four tiles, a sync line with a badge and tabs with counts before the table. The tab counts repeat three of the four tiles.
- "New Virtual Model" sits in the table's toolbar, beside search.
- On a phone each model is a card of about 200 px, so 22 models take 4,500 px.

It touches "How does it connect?": the ids are what agents call. No route or access rule changes.

## What Changes

- Prices show as "$0.25 in, $2.00 out" with the unit once in the column header. Decimals follow the size of the price.
- The model id has a copy button on the row. Only unavailable models show a status.
- Catalog drops the tiles. The sync state is one line under the header. "New virtual model" is the page's primary action on its tab.
- Phones get divided rows of about 76 px.
- The detail dialog uses facts with a copy control instead of clickable rows.

## Capabilities

### New Capabilities

- `model-gateway-models`: the Models page, the model dialog and the Catalog.

### Modified Capabilities

None.

## Impact

- Code: `model-gateway/models`, `model-gateway/catalog`, `_components/{models-tab,model-detail-modal,price-summary}`. No API change.

## Out of scope

- Which models a person sees, and how prices are synced.
- The Providers tab (`providers-section.tsx`), which is built with adding a provider in the console. The header leaves its primary action to that tab.
