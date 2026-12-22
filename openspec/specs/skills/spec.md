# skills Specification

## Purpose

How a person finds a skill, decides whether to use it, and knows which agents a skill bundle reaches.

## Requirements

### Requirement: Scan the catalog

The catalog SHALL show at least eight skills at 1280 x 900 in its default view, each with its name, description and source.

#### Scenario: Search

- **WHEN** a person searches for a word in a description
- **THEN** the matching skills are listed with their count

#### Scenario: A marketplace is unavailable

- **WHEN** one marketplace cannot be read
- **THEN** the page names it, says that its skills are missing, and lists the others

### Requirement: Decide on a skill

A skill's page SHALL show its full description, its source with version, the tools it asks for, and the bundles that contain it.

#### Scenario: Skill in no bundle

- **WHEN** no bundle contains the skill
- **THEN** the page says that no agent gets it yet and offers "Add to bundle" to people who may

### Requirement: Know a bundle's reach

A bundle's page SHALL list its skills in order and the agents that get them.

#### Scenario: Unassigned

- **WHEN** no agent uses the bundle
- **THEN** the page says so and says where to assign it

#### Scenario: Delete a bundle in use

- **WHEN** a person deletes a bundle that agents use
- **THEN** the confirmation names how many agents lose its skills
