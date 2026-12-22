## Context

Follows `portal-page-patterns`.

## Decisions

### Models, from 1100 px

```
Models
Models you can call through the gateway, and what they cost.
[Search models....] [All 22|Favourites 3]                               [cols]
    Model                                  Can do      Price per 1M tokens   API
<3  Claude Sonnet 4.6            [copy]    chat        $3.00 in  $15.00 out   openai, anthropic
    bedrock/claude-sonnet-4-5-20250929
```

- First line: display name when the model has one that differs from the id (14/500), else the id in mono. Second line: id in mono 13 subtle. The vendor goes to the filter and an optional column.
- Copy button: appears on row hover and focus, always visible on touch.
- Price column 13rem: two right-aligned tabular numbers with "in" and "out" subtle. Format: 2 decimals from $0.10; below that up to 4 significant decimals, trailing zeros cut to 2. "By image", "By second" for other units when known, else "Not by tokens". Unknown: "Unknown" subtle, without the warning icon.
- "Override" reads "Set by admin" as a neutral badge.
- "Can do" and "API" are plain comma-separated text, not badges.
- Availability column leaves; an unavailable model gets a red-dot "Unavailable" after its name and subtle text. The availability filter moves to the quick filter: All, Favourites, Unavailable (only when there are any).
- A row click opens the dialog; the "..." button goes.

### Model dialog

Title: name; under it the id with copy. Facts: Status, Provider, Price (in, out, cache read, cache write, other units), Capabilities, Input, Output, API formats. No capitals, no "Click any identity row" line. Primary action: none. Secondary: "Set up a tool" to Setup.

### Catalog

- Header badge "Platform admin" stays. Under the description: ". Prices synced 1 October, 19 of 22 models have a price". Failed: red dot, "Price sync failed. Prices are from 1 October."
- Tabs: Virtual models 4, Provider models 22, Providers 3 (counts as text).
- Header primary action: "New virtual model", on the first tab only.
- Virtual models columns: Model (name, public id), Routes to (the provider models in order, first two and "+n"), Strategy, Price, Status as words only when Disabled. "Routes" dots go: a dot per route has no legend.
- Policy scopes count goes from the page: it has no action here. The editor names the scope it registers.
- Provider models: Model, Provider, Family, Price, Enabled switch.
- Editor panel: section titles in sentence case, footer with Save and Cancel fixed at the bottom; delete stays in its own last section.

### Phones

`RecordCard` rows: name with copy at the right; id truncated in the middle is not used, it truncates at the end; third line price and capability. Favorite is a 44 px button at the right.

### States

- Empty: "No models yet" / "An admin adds providers and models in the catalog." with "Open catalog" when the person may.
- Filtered: "No models match" / Clear filters.
- Error: "Models did not load" / message / Try again.

### Spelling

"Favorites" is written "Favourites" elsewhere in the console; keep "Favourites".

The model dialog story does not open below 1024 px, because its play function looks for a table control. Make it work at every width. Add catalog stories: read-only, sync failed, new virtual model.
