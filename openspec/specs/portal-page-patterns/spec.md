# portal-page-patterns Specification

## Purpose

Defines the parts that every portal page shares, such as its header, figures, filters, lists, empty states and wizards, so that the same job looks and works the same on every page and the content comes first.

## Requirements

### Requirement: Page header

Every dashboard page SHALL open with one page header that holds the page title as the only level-one heading, and at most one primary action. A description SHALL be one sentence. A longer explanation SHALL be behind an "About" button beside the title.

#### Scenario: List page on a wide screen

- **WHEN** a person opens a list page at 1280 px
- **THEN** the title and description are on the left and the actions are on the right of the same row
- **AND** the primary action is the only button with the accent fill in the header

#### Scenario: Header on a phone

- **WHEN** the page is 375 px wide
- **THEN** the actions share one row under the description, and the primary action takes the space that is left
- **AND** the page does not scroll sideways

#### Scenario: Detail page

- **WHEN** a person opens the page of one record
- **THEN** the header shows the record's mark, name and status, and its identifying facts on the line below
- **AND** a fact that can be copied has a copy button with an accessible name

#### Scenario: Longer explanation

- **WHEN** a person activates the "About" button with the pointer or the keyboard
- **THEN** the explanation opens in a popover, and Escape closes it and returns focus to the button

### Requirement: Figures in one strip

A page SHALL show its summary figures in one strip of at most six figures, each with a label and a value. The strip SHALL use two columns on a phone and one row on a wide screen.

#### Scenario: Figure that filters

- **WHEN** a figure can filter the list below and a person activates it
- **THEN** the list shows only the matching rows and the figure reports itself as pressed
- **AND** activating it again removes the filter

#### Scenario: Figures still loading

- **WHEN** the figures have not arrived
- **THEN** the labels are shown and each value is a placeholder of the same height, so nothing moves when the values arrive

### Requirement: Selection is neutral

A selected filter, view or segment SHALL be told apart by an outline, text weight and `aria-pressed`, not by the accent fill. The accent fill SHALL mark only the primary action of a view, a switch that is on and a checked box.

#### Scenario: Selected segment

- **WHEN** a segmented control has a selected option
- **THEN** that option has `aria-pressed="true"` and no accent background
- **AND** its outline has a contrast of at least 3:1 with the surface of the selected option in the light and the dark theme

### Requirement: List toolbar

A list or table SHALL have one toolbar, in the order search, filters, columns, view. An action that creates a record SHALL be in the page header and not in the toolbar.

#### Scenario: Toolbar on a phone

- **WHEN** the list is 375 px wide
- **THEN** the search field takes the full width on its own row, and filters that do not fit scroll inside their own row

#### Scenario: No row matches

- **WHEN** a search or a filter leaves no rows
- **THEN** the list says that nothing matches and offers "Clear filters", which restores every row

### Requirement: Column titles

A table SHALL show column titles in sentence case. A column that can be sorted SHALL be reachable and operable with the keyboard and SHALL report its direction.

#### Scenario: Sort direction

- **WHEN** a person sorts by a column
- **THEN** its header has `aria-sort` set to `ascending` or `descending`, and no other header has a direction

### Requirement: Rows on narrow screens

Where the columns of a table no longer fit, the page SHALL show the same records as rows in one card, each with its name, its status or most important figure, and at most three further facts.

#### Scenario: Opening a row

- **WHEN** a row opens a record and a person taps it, or presses Enter or Space on it
- **THEN** the record opens, exactly as it does from the table row

### Requirement: Empty, loading and error states

A page SHALL keep its header and toolbar in every state. An empty state SHALL say what the page will hold and offer the action that fills it. An error state SHALL say what did not load and offer "Try again".

#### Scenario: Nothing yet

- **WHEN** no record exists and the person may create one
- **THEN** the empty state offers the create action, and the figure strip and filters are not shown

#### Scenario: Load failure

- **WHEN** the list does not load
- **THEN** the message is announced to assistive technology, "Try again" repeats the request, and the filters keep their values

### Requirement: Read-only states

A page SHALL say why a person cannot change something. An action that a missing permission blocks SHALL stay visible and disabled with the reason, and a record managed in git SHALL name its repository.

#### Scenario: Missing permission

- **WHEN** a person without the write permission opens a list page
- **THEN** the primary action is disabled, can be reached with the keyboard and states the missing permission

### Requirement: Wizards on narrow screens

A wizard SHALL show the current step's number, the number of steps and the step's name. On a narrow screen it SHALL show them on one line.

#### Scenario: Step line

- **WHEN** a person is on the second of four steps at 375 px
- **THEN** the wizard shows "Step 2 of 4" with the step's name on one line above the form

### Requirement: Sidebar unchanged

The sidebar and the account menu SHALL look and behave as they did before this change, in both themes and at every width.

#### Scenario: Pixel comparison

- **WHEN** the sidebar and account menu stories are compared with images taken before the change
- **THEN** no image differs
