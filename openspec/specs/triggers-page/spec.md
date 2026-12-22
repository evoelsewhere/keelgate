# triggers-page Specification

## Purpose

What the Triggers page, its deliveries and the trigger dialog show, so a person can see which triggers need attention and what each delivery led to.

## Requirements

### Requirement: Find what needs attention

The Triggers page SHALL show how many triggers need attention, and activating that figure SHALL limit the list to them. A trigger needs attention when it is on and its latest deliveries failed, when its source is gone, or when the platform paused it. One failure followed by a success does not need attention.

#### Scenario: Open failing triggers

- **WHEN** three triggers need attention and the person activates the figure
- **THEN** the list holds those three, and the figure is pressed

#### Scenario: Nothing failing

- **WHEN** no trigger needs attention
- **THEN** the figure reads 0 with "nothing failing" and cannot be pressed

### Requirement: Trigger rows

Each trigger SHALL show its name, how it starts, its source, its agent, its state in words, when it last fired, its activity in the period, and its on or off switch.

#### Scenario: Default order

- **WHEN** a person opens the list
- **THEN** triggers that need attention come first, then the others by name

#### Scenario: Not allowed to switch

- **WHEN** the person may not change a trigger
- **THEN** its switch is disabled and says why

### Requirement: Create from the header

The page SHALL offer "New trigger" once in the header, and in the empty state instead when there are no triggers.

#### Scenario: Tenant managed in git

- **WHEN** the tenant's triggers are authored in a repository
- **THEN** the action is absent and the page says where to make changes

### Requirement: Deliveries

The Deliveries tab SHALL show each delivery's status, trigger, sender, event, result and time, and open its payload and outcome.

#### Scenario: Failed delivery

- **WHEN** a delivery failed to start a run
- **THEN** its row shows "Failed" and the reason, with the full reason on the delivery

### Requirement: Trigger dialog

A trigger's dialog SHALL lead with its state and last failure, then its figures, endpoint, agent and deliveries.

#### Scenario: Paused by the platform

- **WHEN** the platform paused a trigger after repeated failures
- **THEN** the dialog says so first, with the reason and how to turn it on again
