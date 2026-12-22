## 1. Behavior

- [ ] 1.1 Failing tests: attention filter and its address, default order, one state per row, delivery status words, result text
- [ ] 1.2 `needsAttention` also covers a missing source

## 2. Page

- [ ] 2.1 Header, period row, strip; delete `trigger-stats-kpis`
- [ ] 2.2 Trigger list: table, narrow rows, toolbar
- [ ] 2.3 Deliveries list and detail
- [ ] 2.4 Trigger dialog overview
- [ ] 2.5 Wizard: disabled reason, review line, source icons
- [ ] 2.6 Empty, filtered, error, loading states; `loading.tsx`
- [ ] 2.7 Stories: attention filter, paused, all history, read-only, phone and tablet

## 3. Checks

- [ ] 3.1 Look at 375, 768 and 1280 in both themes and with the keyboard, and at the agent page's Triggers tab
- [ ] 3.2 Unit and integration tests of `triggers` and `agents/[slug]`, lint and type-check
