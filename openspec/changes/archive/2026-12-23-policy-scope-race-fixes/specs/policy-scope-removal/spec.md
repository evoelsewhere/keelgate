# Spec Delta

## ADDED Requirements

### Requirement: A write during a removal does not keep the scope

The policy service SHALL NOT leave a removed scope in a grant or a role that was written while the scope was removed. The write MUST either be refused as one with an unknown scope, or lose the scope with all others.

#### Scenario: The removal comes first
- **WHEN** a grant is created with a scope whose removal has started
- **THEN** the creation waits for the removal and is refused, since the scope is unknown

#### Scenario: The grant comes first
- **WHEN** a scope is removed while a grant with it is being written
- **THEN** the removal waits for the write, and the grant does not hold the scope afterwards
