# model-gateway-usage Specification

## Purpose

Say what the Model Gateway usage screens tell their reader: how much was used, by whom, what it cost and what failed, over a period that each figure and chart names.

## Requirements

### Requirement: One question per chart

Each usage chart SHALL answer one question and use one value axis.

#### Scenario: Requests and errors

- **WHEN** the Overview shows 16,000 requests and 240 errors in a day
- **THEN** requests and errors are drawn in two charts, each with its own axis and title

### Requirement: Figures of the period

The Overview, Analytics, principal and My usage pages SHALL show their headline figures in one strip that names the period they cover.

#### Scenario: Compare with the period before

- **WHEN** the period before has data
- **THEN** the Overview's figures say how much they changed and whether that is up or down in words or sign, not by color alone

#### Scenario: Quiet period

- **WHEN** the period holds no request
- **THEN** the page shows one empty state that offers a longer period, and no zero figures

### Requirement: Only real figures

The console SHALL NOT show example figures as the tenant's usage.

#### Scenario: Old usage address

- **WHEN** a person opens `/model-gateway/usage`
- **THEN** the Analytics page opens

### Requirement: My budget first

My usage SHALL show every budget limit that applies to the person before the usage figures, with what is spent, the limit, when it resets, and whether requests are blocked.

#### Scenario: Limit reached

- **WHEN** a limit is reached
- **THEN** the page says first that requests are blocked, by which limit, and until when

#### Scenario: No budget

- **WHEN** no limit applies
- **THEN** the page shows no budget section
