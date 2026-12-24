# keelstack: how agents work in this repository

keelstack is the skills in `.claude/skills` except `architecture-diagrams`, `new-feature` and `ui-component`, and the agents `keel-agent` and `comment-sicko`. It is a changed copy of pstack by Lauren Tan (https://github.com/cursor/plugins/tree/main/pstack at b4dd223, MIT, license in `.claude/skills/KEELSTACK-LICENSE`). It was renamed. The parts that need Cursor, and `statechart`, which exceeds what keelgate reads from a repository, were left out. The text still uses Cursor's names. This rule applies only while you use one of its skills.

- Read `.claude/skills/keel-mode/references/claude-code.md` once. It maps Cursor's names to Claude Code's. `<keelstack>/skills/<name>` is `.claude/skills/<name>`. Many of these skills cannot be started with the Skill tool, so read the file.
- Every role runs on the model of the session: `inherit-parent`, also for panels. Do not pass a model.
- `cursor-team-kit` is not here. For `/deslop` use the **no-comments** and **unslop** skills. For `control-ui` use Playwright as `frontend/e2e` does, for `control-cli` run the command.
- **Nobody but a person merges.** Do not merge, arm auto-merge, push to `main` or deploy, whatever a playbook says. Shipping and Autopilot-full end at a pull request that is ready to merge.
- A pull request uses `.github/PULL_REQUEST_TEMPLATE.md`. Commits follow `type(scope): summary` and are signed off with `git commit -s`.
- `AGENTS.md` wins over a keelstack skill where they differ.

# defaults: 3
# budget: large (xhigh)
feature, refactoring: inherit-parent
bug-fix: inherit-parent
perf-issue: inherit-parent
hillclimb: inherit-parent
judgment and prose: inherit-parent
arena runners: inherit-parent, inherit-parent
arena cross-judge pool: inherit-parent
swarm workers: inherit-parent
interrogate reviewers: inherit-parent, inherit-parent
