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

A bundle's page SHALL list its skills and plugins in order and the agents that get them. For each agent it SHALL say what the agent's harness leaves out.

#### Scenario: Unassigned

- **WHEN** no agent uses the bundle
- **THEN** the page says so and says where to assign it

#### Scenario: Delete a bundle in use

- **WHEN** a person deletes a bundle that agents use
- **THEN** the confirmation names how many agents lose its skills and plugins

#### Scenario: A part that a harness does not use

- **WHEN** a bundle holds a plugin with hooks and a person chooses it for an OpenCode agent
- **THEN** the console says that OpenCode does not run the hooks, before the change is saved

### Requirement: See the whole skill

A skill's page SHALL show every file of the skill in its folders with its size, and mark the files an agent can run.

#### Scenario: Open a file in a folder

- **WHEN** a person selects `scripts/fill_form.py`
- **THEN** the page shows its text with line numbers, and the address names the file

#### Scenario: An image

- **WHEN** a person selects a PNG file of the skill
- **THEN** the page shows the picture

#### Scenario: A file that cannot be shown

- **WHEN** a person selects a font, or a text over 1 MiB
- **THEN** the page says what it is and how large, and shows no content

#### Scenario: A broken reference

- **WHEN** `SKILL.md` links to `references/api.md` and the skill has no such file
- **THEN** the page lists the reference as missing, with its line

### Requirement: Keep every file of a skill

An import, an upload and a run SHALL keep each file of a skill with its path, its bytes and its executable bit, whatever its type.

#### Scenario: A font

- **WHEN** a skill with a font in `canvas-fonts/` is imported and a run starts with it
- **THEN** the file in the run is equal to the file in the repository

#### Scenario: A script in an uploaded folder

- **WHEN** a browser uploads a folder with a file that starts with `#!`
- **THEN** the file is executable in a run

#### Scenario: A file over the limit

- **WHEN** a file is larger than the limit of a file
- **THEN** the preview and the skill's page name it with the reason

### Requirement: Find catalogs by their name

The console SHALL call the area "Catalogs", with Skills, Plugins, Bundles and Sources inside it, and lead every old address to the new one.

#### Scenario: An old link

- **WHEN** a person opens `/skills/bundles/review?tab=usage`
- **THEN** the console shows `/catalogs/bundles/review?tab=usage`

#### Scenario: The other catalog

- **WHEN** a person looks for the prices of models in the sidebar
- **THEN** the page is called "Model catalog" and is under Model Gateway
